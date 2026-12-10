//go:build integration

package account_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-jimu/components/event"
	"github.com/go-jimu/components/event/outbox"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	_ "github.com/go-sql-driver/mysql"
	"github.com/lestrrat-go/jwx/v3/jwk"
	"github.com/lestrrat-go/jwx/v3/jwt"
	"github.com/stretchr/testify/require"
	"xorm.io/xorm"

	"github.com/talgent-work/workbench/internal/business/account"
	"github.com/talgent-work/workbench/internal/business/account/application"
	"github.com/talgent-work/workbench/internal/business/account/domain"
	"github.com/talgent-work/workbench/internal/business/account/infrastructure"
	"github.com/talgent-work/workbench/internal/business/account/infrastructure/publication"
	accounthttp "github.com/talgent-work/workbench/internal/business/account/transport/http"
	"github.com/talgent-work/workbench/internal/testsupport/mysqltest"
	"github.com/talgent-work/workbench/internal/testsupport/relaytest"
)

const (
	issuer   = "https://workspace.test/auth"
	audience = "talgent"
)

const (
	agentTokenLifetime       = 7 * 24 * time.Hour
	applicationTokenLifetime = 15 * time.Minute
	secretOverlap            = 24 * time.Hour
)

var lifetimes = domain.SessionLifetimes{Access: 15 * time.Minute, Sliding: 30 * 24 * time.Hour, Absolute: 90 * 24 * time.Hour, Replay: 30 * time.Second}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time          { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *clock) Advance(d time.Duration) { c.mu.Lock(); c.now = c.now.Add(d); c.mu.Unlock() }

type githubUser struct {
	ID     int64
	Login  string
	Name   string
	Emails []map[string]any
}

// fakeGitHub answers the three GitHub endpoints sign-in uses. A code names
// the user it signs in; "stale" is a code GitHub no longer accepts.
type fakeGitHub struct {
	mu        sync.Mutex
	users     map[string]githubUser
	verifiers map[string]string
}

func (g *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/login/oauth/access_token":
		_ = r.ParseForm()
		code := r.PostForm.Get("code")
		if _, ok := g.users[code]; !ok || r.PostForm.Get("client_secret") != "secret" {
			fmt.Fprint(w, `{"error":"bad_verification_code"}`)
			return
		}
		g.verifiers[code] = r.PostForm.Get("code_verifier")
		fmt.Fprintf(w, `{"access_token":"token-%s","token_type":"bearer"}`, code)
	case "/user", "/user/emails":
		user, ok := g.users[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer token-")]
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/user" {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": user.ID, "login": user.Login, "name": user.Name, "avatar_url": fmt.Sprintf("https://avatars.githubusercontent.com/u/%d", user.ID)})
			return
		}
		_ = json.NewEncoder(w).Encode(user.Emails)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (g *fakeGitHub) set(code string, user githubUser) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.users[code] = user
}

func verifiedEmail(address string) []map[string]any {
	return []map[string]any{{"email": "old@example.com", "primary": false, "verified": true}, {"email": address, "primary": true, "verified": true}}
}

type harness struct {
	t      *testing.T
	clock  *clock
	engine *xorm.Engine
	github *fakeGitHub
	app    *application.Application
	keys   *infrastructure.SigningKeys
	server *httptest.Server
	// published are the messages Account's Relay published.
	published *relaytest.Published
	// events is Account's Outbox, whose dispatch a test can make fail.
	events *interruptibleEvents
	// signer signs with keys unless a test makes signing fail.
	signer *switchableSigner
}

// switchableSigner signs with the harness's keys, or fails while failing is
// set, standing in for a key that cannot be loaded or sealed.
type switchableSigner struct {
	*infrastructure.SigningKeys
	failing atomic.Bool
}

func (s *switchableSigner) Sign(ctx context.Context, claims domain.IdentityClaims) (string, error) {
	if s.failing.Load() {
		return "", errors.New("signing key unavailable")
	}
	return s.SigningKeys.Sign(ctx, claims)
}

// interruptibleEvents is Account's Outbox, unless a test makes the
// dispatch fail after it ran, as an Outbox that cannot record the events
// does, to see the change roll back with them.
type interruptibleEvents struct {
	*outbox.Outbox
	failing atomic.Bool
}

func (e *interruptibleEvents) DispatchAll(ctx context.Context, events []event.Event) error {
	if err := e.Outbox.DispatchAll(ctx, events); err != nil {
		return err
	}
	if e.failing.Load() {
		return errors.New("events not recorded")
	}
	return nil
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dsn := mysqltest.Database(t)
	engine, err := xorm.NewEngine("mysql", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = engine.Close() })
	db, err := jimuxorm.New(engine)
	require.NoError(t, err)
	c := &clock{now: time.Now().UTC().Truncate(time.Millisecond)}
	gh := &fakeGitHub{users: map[string]githubUser{}, verifiers: map[string]string{}}
	ghServer := httptest.NewServer(gh)
	t.Cleanup(ghServer.Close)

	keys, err := infrastructure.NewSigningKeys(db, infrastructure.SigningKeyConfig{
		Issuer: issuer, Audience: audience, MasterKey: make([]byte, 32),
		Overlap: 10 * time.Minute, RotationInterval: 30 * 24 * time.Hour,
		LongestTokenLifetime: agentTokenLifetime, VerificationRetention: lifetimes.Absolute, Now: c.Now,
	})
	require.NoError(t, err)
	github, err := infrastructure.NewGitHubIdentity(infrastructure.GitHubOAuthConfig{
		ClientID: "client", ClientSecret: "secret", RedirectURL: "https://workspace.test/auth/github/callback",
		WebBaseURL: ghServer.URL, APIBaseURL: ghServer.URL,
	}, ghServer.Client())
	require.NoError(t, err)
	sessions, err := infrastructure.NewLoginSessionRepository(db, make([]byte, 32))
	require.NoError(t, err)
	ob, published := relaytest.Start(t, db, account.Context, publication.Bind)
	events := &interruptibleEvents{Outbox: ob}
	signer := &switchableSigner{SigningKeys: keys}
	app := application.NewApplication(application.Dependencies{
		Accounts: infrastructure.NewAccountRepository(db), Sessions: sessions, GitHub: github,
		Tokens: signer, Directory: infrastructure.NewUserDirectoryQueries(db),
		Lifetimes: lifetimes, Now: c.Now,
		AgentAccounts: infrastructure.NewAgentAccountRepository(db), AgentTokenLifetime: agentTokenLifetime,
		Applications: infrastructure.NewApplicationRepository(db), ApplicationQueries: infrastructure.NewApplicationQueries(db), SecretUses: infrastructure.NewClientSecretUses(db),
		ApplicationTokenLifetime: applicationTokenLifetime, SecretOverlap: secretOverlap,
		Transactor: db.Manager(), Events: events, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	require.NoError(t, app.RotateSigningKeys(context.Background()))
	handler, err := accounthttp.NewHandler(app, accounthttp.Config{
		LoginAttemptKey: []byte(strings.Repeat("k", 32)), LoginAttemptTTL: 10 * time.Minute, Now: c.Now,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	require.NoError(t, err)
	mux := http.NewServeMux()
	mux.Handle(accounthttp.PathPrefix, handler)
	server := httptest.NewTLSServer(mux)
	t.Cleanup(server.Close)
	return &harness{t: t, clock: c, engine: engine, github: gh, app: app, keys: keys, signer: signer, server: server, published: published, events: events}
}

// device is one browser: its own cookie jar, never following redirects.
type device struct {
	h      *harness
	client *http.Client
}

func (h *harness) device() *device {
	jar, err := cookiejar.New(nil)
	require.NoError(h.t, err)
	client := &http.Client{
		Transport:     h.server.Client().Transport,
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &device{h: h, client: client}
}

func (d *device) get(path string) *http.Response {
	d.h.t.Helper()
	resp, err := d.client.Get(d.h.server.URL + path)
	require.NoError(d.h.t, err)
	_ = resp.Body.Close()
	return resp
}

func (d *device) post(path, contentType string) *http.Response {
	d.h.t.Helper()
	req, err := http.NewRequest(http.MethodPost, d.h.server.URL+path, strings.NewReader("{}"))
	require.NoError(d.h.t, err)
	req.Header.Set("Content-Type", contentType)
	resp, err := d.client.Do(req)
	require.NoError(d.h.t, err)
	_ = resp.Body.Close()
	return resp
}

func (d *device) cookie(name, path string) string {
	u, _ := url.Parse(d.h.server.URL + path)
	for _, cookie := range d.client.Jar.Cookies(u) {
		if cookie.Name == name {
			return cookie.Value
		}
	}
	return ""
}

// start begins a sign-in and returns the state GitHub would echo.
func (d *device) start(next string) string {
	d.h.t.Helper()
	resp := d.get("/auth/github/login?next=" + url.QueryEscape(next))
	require.Equal(d.h.t, http.StatusFound, resp.StatusCode)
	authorize, err := url.Parse(resp.Header.Get("Location"))
	require.NoError(d.h.t, err)
	require.Equal(d.h.t, "/login/oauth/authorize", authorize.Path)
	require.Equal(d.h.t, "read:user user:email", authorize.Query().Get("scope"))
	require.Equal(d.h.t, "S256", authorize.Query().Get("code_challenge_method"))
	return authorize.Query().Get("state")
}

func (d *device) callback(query string) *http.Response {
	return d.get("/auth/github/callback?" + query)
}

func (d *device) signIn(code string) *http.Response {
	state := d.start("/projects/alpha?tab=works")
	return d.callback(url.Values{"code": {code}, "state": {state}}.Encode())
}

func (h *harness) accounts() []map[string]string {
	rows, err := h.engine.QueryString("SELECT id, github_user_id, username, email, display_name FROM account ORDER BY created_at")
	require.NoError(h.t, err)
	return rows
}

func (h *harness) verify(token string) jwt.Token {
	h.t.Helper()
	body, err := h.app.PublishedKeys(context.Background())
	require.NoError(h.t, err)
	set, err := jwk.Parse(body)
	require.NoError(h.t, err)
	parsed, err := jwt.Parse([]byte(token), jwt.WithKeySet(set), jwt.WithValidate(true),
		jwt.WithIssuer(issuer), jwt.WithAudience(audience), jwt.WithClock(jwt.ClockFunc(h.clock.Now)))
	require.NoError(h.t, err)
	return parsed
}

func mustURL(raw string) *url.URL {
	u, err := url.Parse(raw)
	if err != nil {
		panic(err)
	}
	return u
}
