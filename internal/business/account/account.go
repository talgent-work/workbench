// Package account composes the Account context: GitHub sign-in, Login
// Sessions, Agent Accounts, Applications, Identity Token keys and the User
// Directory.
package account

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	integrationmessage "github.com/go-jimu/components/message"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	"go.uber.org/fx"

	"github.com/talgent-work/contracts/gen/go/account/private/v1/accountprivatev1connect"
	"github.com/talgent-work/contracts/gen/go/account/public/v1/accountpublicv1connect"
	"github.com/talgent-work/workbench/internal/business/account/application"
	"github.com/talgent-work/workbench/internal/business/account/domain"
	"github.com/talgent-work/workbench/internal/business/account/infrastructure"
	accountconnect "github.com/talgent-work/workbench/internal/business/account/transport/connectrpc"
	accounthttp "github.com/talgent-work/workbench/internal/business/account/transport/http"
	"github.com/talgent-work/workbench/internal/pkg/authn"
	"github.com/talgent-work/workbench/internal/pkg/connectrpc"
	"github.com/talgent-work/workbench/internal/pkg/database"
	"github.com/talgent-work/workbench/internal/pkg/eventbus"
	"github.com/talgent-work/workbench/internal/pkg/idempotency"
	pkgtaskqueue "github.com/talgent-work/workbench/internal/pkg/taskqueue"
)

// Database is the name of Account's own MySQL connection (talgent_account).
const Database = "account"

// Context names Account's records in its database: its Outbox and
// idempotency records live in account_outbox_records and
// account_idempotency_records.
const Context = "account"

// Config is Account's platform policy and the login OAuth App.
type Config struct {
	// Issuer is the iss claim, the public /auth base URL.
	Issuer string `json:"issuer" yaml:"issuer" toml:"issuer"`
	// Audience is the aud claim the gateway expects.
	Audience string `json:"audience" yaml:"audience" toml:"audience"`
	// CookieDomain is empty for host-only cookies; the parent domain of every
	// entry lets one sign-in serve them all.
	CookieDomain string `json:"cookie-domain" yaml:"cookie-domain" toml:"cookie-domain"`
	// ReturnOrigins are the base addresses of the other entries a sign-in may
	// return to, such as https://app.example.com beside the Workbench
	// that receives GitHub's callback.
	ReturnOrigins       []string `json:"return-origins" yaml:"return-origins" toml:"return-origins"`
	AccessTokenLifetime string   `json:"access-token-lifetime" yaml:"access-token-lifetime" toml:"access-token-lifetime"`
	// AgentTokenLifetime bounds an agent's Identity Token, which is never
	// refreshed and outlives any run.
	AgentTokenLifetime string `json:"agent-token-lifetime" yaml:"agent-token-lifetime" toml:"agent-token-lifetime"`
	// ApplicationTokenLifetime bounds an Application's Identity Token, which
	// is short and never refreshed: at most AccessTokenLifetime.
	ApplicationTokenLifetime string `json:"application-token-lifetime" yaml:"application-token-lifetime" toml:"application-token-lifetime"`
	// ApplicationSecretOverlap is how long a replaced Client Secret keeps
	// matching after its Application Owner rotates it.
	ApplicationSecretOverlap string `json:"application-secret-overlap" yaml:"application-secret-overlap" toml:"application-secret-overlap"`
	SessionSlidingLifetime   string `json:"session-sliding-lifetime" yaml:"session-sliding-lifetime" toml:"session-sliding-lifetime"`
	SessionAbsoluteLifetime  string `json:"session-absolute-lifetime" yaml:"session-absolute-lifetime" toml:"session-absolute-lifetime"`
	// SessionRefreshReplay is the bounded replay window: how long the refresh
	// secret a Login Session last replaced still gives back its successor, so
	// entries sharing the refresh cookie may refresh at once. At most
	// AccessTokenLifetime.
	SessionRefreshReplay string `json:"session-refresh-replay" yaml:"session-refresh-replay" toml:"session-refresh-replay"`
	KeyRotationInterval  string `json:"key-rotation-interval" yaml:"key-rotation-interval" toml:"key-rotation-interval"`
	// KeyOverlap is how long a new key is published before it signs.
	KeyOverlap string `json:"key-overlap" yaml:"key-overlap" toml:"key-overlap"`
	// MasterKeyPath is a file holding 32 base64-encoded bytes that seal
	// signing keys and refresh replays at rest and sign in-progress sign-ins.
	MasterKeyPath string       `json:"master-key-path" yaml:"master-key-path" toml:"master-key-path"`
	GitHub        GitHubConfig `json:"github" yaml:"github" toml:"github"`
}

// GitHubConfig is the login OAuth App, distinct from the Marketplace Provider App.
type GitHubConfig struct {
	ClientID     string `json:"client-id" yaml:"client-id" toml:"client-id"`
	ClientSecret string `json:"client-secret" yaml:"client-secret" toml:"client-secret"`
	RedirectURL  string `json:"redirect-url" yaml:"redirect-url" toml:"redirect-url"`
	WebBaseURL   string `json:"web-base-url" yaml:"web-base-url" toml:"web-base-url"`
	APIBaseURL   string `json:"api-base-url" yaml:"api-base-url" toml:"api-base-url"`
}

type policy struct {
	lifetimes        domain.SessionLifetimes
	agentToken       time.Duration
	applicationToken time.Duration
	secretOverlap    time.Duration
	rotationInterval time.Duration
	overlap          time.Duration
}

func (c Config) policy() (policy, error) {
	var p policy
	for _, field := range []struct {
		name   string
		raw    string
		target *time.Duration
	}{
		{"access-token-lifetime", c.AccessTokenLifetime, &p.lifetimes.Access},
		{"agent-token-lifetime", c.AgentTokenLifetime, &p.agentToken},
		{"application-token-lifetime", c.ApplicationTokenLifetime, &p.applicationToken},
		{"application-secret-overlap", c.ApplicationSecretOverlap, &p.secretOverlap},
		{"session-sliding-lifetime", c.SessionSlidingLifetime, &p.lifetimes.Sliding},
		{"session-absolute-lifetime", c.SessionAbsoluteLifetime, &p.lifetimes.Absolute},
		{"session-refresh-replay", c.SessionRefreshReplay, &p.lifetimes.Replay},
		{"key-rotation-interval", c.KeyRotationInterval, &p.rotationInterval},
		{"key-overlap", c.KeyOverlap, &p.overlap},
	} {
		parsed, err := time.ParseDuration(strings.TrimSpace(field.raw))
		if err != nil || parsed <= 0 {
			return policy{}, fmt.Errorf("account config: %s must be a positive duration", field.name)
		}
		*field.target = parsed
	}
	if p.lifetimes.Access > p.lifetimes.Sliding || p.lifetimes.Sliding > p.lifetimes.Absolute {
		return policy{}, errors.New("account config: lifetimes must satisfy access <= sliding <= absolute")
	}
	if p.lifetimes.Replay > p.lifetimes.Access {
		return policy{}, errors.New("account config: session-refresh-replay must not be longer than access-token-lifetime")
	}
	if p.agentToken < p.lifetimes.Access {
		return policy{}, errors.New("account config: agent-token-lifetime must not be shorter than access-token-lifetime")
	}
	// An Application's token is short like a person's: the entry verifies it
	// without calling Account, so its lifetime bounds how long a revoked
	// Client Secret or a removed Application keeps passing.
	if p.applicationToken > p.lifetimes.Access {
		return policy{}, errors.New("account config: application-token-lifetime must not be longer than access-token-lifetime")
	}
	return p, nil
}

// Validate checks the configuration without reading the master key file.
func (c Config) Validate() error {
	if _, err := c.policy(); err != nil {
		return err
	}
	if strings.TrimSpace(c.MasterKeyPath) == "" {
		return errors.New("account config: master-key-path is required")
	}
	return nil
}

func readMasterKey(path string) ([]byte, error) {
	raw, err := os.ReadFile(strings.TrimSpace(path))
	if err != nil {
		return nil, fmt.Errorf("account master key: %w", err)
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(key) != 32 {
		return nil, errors.New("account master key must be 32 base64-encoded bytes")
	}
	return key, nil
}

// deriveKey separates the master key's uses.
func deriveKey(master []byte, purpose string) []byte {
	mac := hmac.New(sha256.New, master)
	mac.Write([]byte("talgent-account/" + purpose))
	return mac.Sum(nil)
}

// sessionSealKey seals the replacing secret of each Login Session's refresh
// replay at rest.
type sessionSealKey []byte

type runtime struct {
	fx.Out
	Policy         policy
	SessionSealKey sessionSealKey
	SigningKey     infrastructure.SigningKeyConfig
	HTTP           accounthttp.Config
	GitHub         infrastructure.GitHubOAuthConfig
}

func newRuntime(cfg Config) (runtime, error) {
	p, err := cfg.policy()
	if err != nil {
		return runtime{}, err
	}
	master, err := readMasterKey(cfg.MasterKeyPath)
	if err != nil {
		return runtime{}, err
	}
	return runtime{
		Policy:         p,
		SessionSealKey: deriveKey(master, "refresh-replay-seal"),
		SigningKey: infrastructure.SigningKeyConfig{
			Issuer:                cfg.Issuer,
			Audience:              cfg.Audience,
			MasterKey:             deriveKey(master, "signing-key-seal"),
			Overlap:               p.overlap,
			RotationInterval:      p.rotationInterval,
			LongestTokenLifetime:  max(p.lifetimes.Access, p.agentToken, p.applicationToken),
			VerificationRetention: p.lifetimes.Absolute,
		},
		HTTP: accounthttp.Config{
			CookieDomain:    strings.TrimSpace(cfg.CookieDomain),
			LoginAttemptKey: deriveKey(master, "login-attempt"),
			LoginAttemptTTL: 10 * time.Minute,
			CallbackURL:     cfg.GitHub.RedirectURL,
			ReturnOrigins:   cfg.ReturnOrigins,
		},
		GitHub: infrastructure.GitHubOAuthConfig{
			ClientID:     cfg.GitHub.ClientID,
			ClientSecret: cfg.GitHub.ClientSecret,
			RedirectURL:  cfg.GitHub.RedirectURL,
			WebBaseURL:   cfg.GitHub.WebBaseURL,
			APIBaseURL:   cfg.GitHub.APIBaseURL,
		},
	}, nil
}

type applicationDependencies struct {
	fx.In
	DB             *jimuxorm.DB
	Policy         policy
	SessionSealKey sessionSealKey
	Keys           *infrastructure.SigningKeys
	GitHub         *infrastructure.GitHubIdentity
	// Bus publishes Application Removed; without it Agent never learns of a
	// removal, and the removed Application's Works stop at their idle
	// timeout.
	Bus    integrationmessage.Publisher `optional:"true"`
	Logger *slog.Logger
}

func newApplication(deps applicationDependencies) (*application.Application, error) {
	db, p, keys, github := deps.DB, deps.Policy, deps.Keys, deps.GitHub
	var publisher application.AccountPublisherPort
	if deps.Bus != nil {
		publisher = infrastructure.NewAccountPublisher(deps.Bus)
	}
	sessions, err := infrastructure.NewLoginSessionRepository(db, deps.SessionSealKey)
	if err != nil {
		return nil, err
	}
	return application.NewApplication(application.Dependencies{
		Accounts:           infrastructure.NewAccountRepository(db),
		Sessions:           sessions,
		GitHub:             github,
		Tokens:             keys,
		Directory:          infrastructure.NewUserDirectoryQueries(db),
		Lifetimes:          p.lifetimes,
		AgentAccounts:      infrastructure.NewAgentAccountRepository(db),
		AgentTokenLifetime: p.agentToken,

		Applications:             infrastructure.NewApplicationRepository(db),
		ApplicationQueries:       infrastructure.NewApplicationQueries(db),
		SecretUses:               infrastructure.NewClientSecretUses(db),
		ApplicationTokenLifetime: p.applicationToken,
		SecretOverlap:            p.secretOverlap,
		Publisher:                publisher,
		Logger:                   deps.Logger,
	}), nil
}

func newGitHubIdentity(cfg infrastructure.GitHubOAuthConfig) (*infrastructure.GitHubIdentity, error) {
	return infrastructure.NewGitHubIdentity(cfg, &http.Client{Timeout: 10 * time.Second})
}

type registration struct {
	fx.In
	App     *application.Application
	Server  connectrpc.Server
	Handler *accounthttp.Handler
}

// newHTTPHandler hands the endpoints the use cases they need as their own
// narrow interface.
func newHTTPHandler(app *application.Application, cfg accounthttp.Config, logger *slog.Logger) (*accounthttp.Handler, error) {
	return accounthttp.NewHandler(app, cfg, logger)
}

func register(r registration) {
	r.Server.Handle(accounthttp.PathPrefix, r.Handler)
	r.Server.Register(func(private *connect.Server) {
		accountprivatev1connect.RegisterUserDirectoryServiceHandler(private, accountconnect.NewUserDirectory(r.App))
		accountprivatev1connect.RegisterAgentAccountServiceHandler(private, accountconnect.NewAgentAccounts(r.App))
		accountprivatev1connect.RegisterApplicationOwnershipServiceHandler(private, accountconnect.NewApplicationOwnership(r.App))
	})
	// The browser reads who is signed in, and a person registers and reads
	// their Applications, under the identity the entry verified.
	r.Server.Register(func(public *connect.Server) {
		accountpublicv1connect.RegisterSessionServiceHandler(public, accountconnect.Session{})
		accountpublicv1connect.RegisterApplicationServiceHandler(public, accountconnect.NewApplications(r.App))
	}, connectrpc.WithInterceptors(authn.NewPrincipalInterceptor()))
}

// Module wires Account into the controlplane process. The named MySQL
// connection "account" must be supplied by process composition.
var Module = fx.Module("domain.account",
	database.Bind(Database),
	eventbus.Outbox(Context),
	idempotency.Guard(Context),
	fx.Provide(newRuntime, fx.Private),
	fx.Provide(infrastructure.NewSigningKeys, fx.Private),
	fx.Provide(newGitHubIdentity, fx.Private),
	fx.Provide(newApplication, fx.Private),
	fx.Provide(newHTTPHandler, fx.Private),
	fx.Provide(
		fx.Annotate(newMaintenanceProcessors, fx.ResultTags(pkgtaskqueue.ProcessorsTag(MaintenanceQueue))),
		fx.Annotate(newMaintenanceTasks, fx.ResultTags(pkgtaskqueue.PeriodicTasksTag(MaintenanceQueue))),
	),
	fx.Invoke(register),
	fx.Invoke(provisionSigningKey),
)
