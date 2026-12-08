//go:build integration

package account_test

import (
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/go-jimu/components/message"
	"github.com/stretchr/testify/require"

	accountintegrationv1 "github.com/talgent-work/contracts/gen/go/account/integration/v1"
	accountpublicv1 "github.com/talgent-work/contracts/gen/go/account/public/v1"
	"github.com/talgent-work/workbench/internal/business/account"
	"github.com/talgent-work/workbench/internal/pkg/eventbus"
)

func TestRemovalRevokesEverySecretAtOnceAndPublishesIt(t *testing.T) {
	h := newHarness(t)
	service := h.applicationService()
	owner := newPerson()
	registered, err := service.RegisterApplication(as("user", owner), &accountpublicv1.RegisterApplicationRequest{Name: "Support Desk"})
	require.NoError(t, err)
	id := registered.GetApplication().GetId()
	rotated, err := service.RotateClientSecret(as("user", owner), &accountpublicv1.RotateClientSecretRequest{ApplicationId: id})
	require.NoError(t, err)
	status, body := h.grant(id, rotated.GetClientSecret())
	require.Equal(t, http.StatusOK, status)
	issued := h.verify(body["access_token"].(string))

	_, err = service.RemoveApplication(as("user", owner), &accountpublicv1.RemoveApplicationRequest{ApplicationId: id})
	require.NoError(t, err)

	for _, secret := range []string{registered.GetClientSecret(), rotated.GetClientSecret()} {
		status, body := h.grant(id, secret)
		require.Equal(t, http.StatusUnauthorized, status, "the grant refuses the current and the overlapping secret at once")
		require.Equal(t, "invalid_client", body["error"])
	}
	expires, ok := issued.Expiration()
	require.True(t, ok)
	require.WithinDuration(t, h.clock.Now().Add(applicationTokenLifetime), expires, time.Second,
		"a token already issued is not recalled: it stops at its short expiry")

	// Its owner still reads it, marked removed and holding no secret; nobody
	// else learns of it.
	read, err := service.GetApplication(as("user", owner), &accountpublicv1.GetApplicationRequest{ApplicationId: id})
	require.NoError(t, err)
	require.True(t, read.GetApplication().GetRemoved())
	require.Empty(t, read.GetApplication().GetClientSecrets())
	listed, err := service.ListOwnedApplications(as("user", owner), &accountpublicv1.ListOwnedApplicationsRequest{})
	require.NoError(t, err)
	require.Len(t, listed.GetApplications(), 1)
	require.Equal(t, id, listed.GetApplications()[0].GetId())
	require.True(t, listed.GetApplications()[0].GetRemoved())
	require.Empty(t, listed.GetApplications()[0].GetClientSecrets())
	_, err = service.GetApplication(as("user", newPerson()), &accountpublicv1.GetApplicationRequest{ApplicationId: id})
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = service.RotateClientSecret(as("user", owner), &accountpublicv1.RotateClientSecretRequest{ApplicationId: id})
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "a removed Application is read, never managed")

	removed := removalsOf(t, h.published.Await(t, 1))
	require.Len(t, removed, 1)
	require.Equal(t, id, removed[0].GetApplicationId())
	require.Equal(t, h.clock.Now(), removed[0].GetOccurredAt().AsTime())
}

// removalsOf returns the Application Removed payloads of messages.
func removalsOf(t *testing.T, messages []message.Message) []*accountintegrationv1.ApplicationRemovedV1 {
	t.Helper()
	var removed []*accountintegrationv1.ApplicationRemovedV1
	for _, msg := range messages {
		payload, ok := msg.Payload().(*accountintegrationv1.ApplicationRemovedV1)
		require.True(t, ok, "Account publishes only Application Removed")
		removed = append(removed, payload)
	}
	return removed
}

func TestRemovalIsFinalAndTheOwnersAlone(t *testing.T) {
	h := newHarness(t)
	service := h.applicationService()
	owner := newPerson()
	registered, err := service.RegisterApplication(as("user", owner), &accountpublicv1.RegisterApplicationRequest{Name: "Support Desk"})
	require.NoError(t, err)
	id := registered.GetApplication().GetId()

	_, err = service.RemoveApplication(as("user", newPerson()), &accountpublicv1.RemoveApplicationRequest{ApplicationId: id})
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "another person learns nothing about it")
	status, _ := h.grant(id, registered.GetClientSecret())
	require.Equal(t, http.StatusOK, status)
	require.Empty(t, h.published.Messages())

	_, err = service.RemoveApplication(as("application", id), &accountpublicv1.RemoveApplicationRequest{ApplicationId: id})
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err), "an Application never removes itself")

	_, err = service.RemoveApplication(as("user", owner), &accountpublicv1.RemoveApplicationRequest{ApplicationId: id})
	require.NoError(t, err)
	_, err = service.RemoveApplication(as("user", owner), &accountpublicv1.RemoveApplicationRequest{ApplicationId: id})
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "a removed Application never returns")
	require.Len(t, h.published.Await(t, 1), 1)
	require.Equal(t, 1, h.outboxRecords(), "the refused repeat records nothing")
}

// The removal and the record of Application Removed commit together; the
// Relay publishes it until the broker accepts it, so a broker that is down
// delays the fact and never loses it.
func TestRemovalIsPublishedOnceTheBrokerAcceptsIt(t *testing.T) {
	h := newHarness(t)
	h.published.Fail(true)
	service := h.applicationService()
	owner := newPerson()
	registered, err := service.RegisterApplication(as("user", owner), &accountpublicv1.RegisterApplicationRequest{Name: "Support Desk"})
	require.NoError(t, err)
	id := registered.GetApplication().GetId()

	_, err = service.RemoveApplication(as("user", owner), &accountpublicv1.RemoveApplicationRequest{ApplicationId: id})
	require.NoError(t, err, "the removal does not wait for the broker")
	status, _ := h.grant(id, registered.GetClientSecret())
	require.Equal(t, http.StatusUnauthorized, status)
	require.Equal(t, 1, h.outboxRecords(), "the fact is recorded with the removal")
	h.published.Never(t)

	h.published.Fail(false)
	removed := removalsOf(t, h.published.Await(t, 1))
	require.Equal(t, id, removed[0].GetApplicationId())
}

// A removal whose events cannot be recorded rolls back: the Application
// stays, its secrets still match, and nothing is published.
func TestRemovalRollsBackWhenItsEventsAreNotRecorded(t *testing.T) {
	h := newHarness(t)
	service := h.applicationService()
	owner := newPerson()
	registered, err := service.RegisterApplication(as("user", owner), &accountpublicv1.RegisterApplicationRequest{Name: "Support Desk"})
	require.NoError(t, err)
	id := registered.GetApplication().GetId()

	h.events.failing.Store(true)
	_, err = service.RemoveApplication(as("user", owner), &accountpublicv1.RemoveApplicationRequest{ApplicationId: id})
	require.Error(t, err)
	h.events.failing.Store(false)

	status, _ := h.grant(id, registered.GetClientSecret())
	require.Equal(t, http.StatusOK, status, "the removal rolled back")
	read, err := service.GetApplication(as("user", owner), &accountpublicv1.GetApplicationRequest{ApplicationId: id})
	require.NoError(t, err)
	require.False(t, read.GetApplication().GetRemoved())
	require.Zero(t, h.outboxRecords(), "the record rolled back with it")
	h.published.Never(t)
}

// outboxRecords counts the records in Account's Outbox table.
func (h *harness) outboxRecords() int {
	h.t.Helper()
	count, err := h.engine.Table(eventbus.OutboxTable(account.Context)).Count()
	require.NoError(h.t, err)
	return int(count)
}
