package messagehandler_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-jimu/components/message"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	accountintegrationv1 "github.com/talgent-work/contracts/gen/go/account/integration/v1"
	computerintegrationv1 "github.com/talgent-work/contracts/gen/go/computer/integration/v1"
	marketplaceintegrationv1 "github.com/talgent-work/contracts/gen/go/marketplace/integration/v1"
	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
	"github.com/talgent-work/workbench/internal/business/agent/transport/messagehandler"
)

// delegations records each use case call a handler makes, and answers it
// with err.
type delegations struct {
	calls []any
	// messages are the message IDs the use cases were given.
	messages []string
	err      error
}

func (d *delegations) call(args ...any) error {
	d.calls = append(d.calls, args)
	return d.err
}

func (d *delegations) of(messageID string, args ...any) error {
	d.messages = append(d.messages, messageID)
	return d.call(args...)
}

func (d *delegations) ApplicationRemoved(_ context.Context, messageID, id string) error {
	return d.of(messageID, id)
}
func (d *delegations) CredentialChanged(_ context.Context, messageID, id string) error {
	return d.of(messageID, id)
}
func (d *delegations) PresenceChanged(_ context.Context, messageID, id string) error {
	return d.of(messageID, "presence", id)
}
func (d *delegations) Returned(_ context.Context, messageID, id string) error {
	return d.of(messageID, "returned", id)
}
func (d *delegations) ComputerRemoved(_ context.Context, messageID, id string) error {
	return d.of(messageID, "removed", id)
}
func (d *delegations) DeskAssigned(_ context.Context, seated command.DeskSeated) error {
	return d.call(seated)
}

func messageOf[P proto.Message](t *testing.T, payload P) (message.Message, P) {
	t.Helper()
	msg, err := message.New(message.KindOf(payload), payload)
	require.NoError(t, err)
	return msg, payload
}

// handle runs one handler on a real message of payload, returning what it
// delegated and its disposition; a use case applying the message in an
// Inbox is given the message's ID.
func handle[P proto.Message](t *testing.T, fn func(*delegations) func(context.Context, message.Message, P) error, payload P, err error) ([]any, error) {
	t.Helper()
	d := &delegations{err: err}
	msg, payload := messageOf(t, payload)
	handled := fn(d)(context.Background(), msg, payload)
	for _, id := range d.messages {
		require.Equal(t, msg.ID(), id, "the use case is given the message's ID")
	}
	return d.calls, handled
}

func TestEachMessageDelegatesToItsUseCaseOnce(t *testing.T) {
	removed := func(d *delegations) func(context.Context, message.Message, *accountintegrationv1.ApplicationRemovedV1) error {
		return messagehandler.NewApplicationRemovedHandler(d).Handle
	}
	changed := func(d *delegations) func(context.Context, message.Message, *marketplaceintegrationv1.CredentialChangedV1) error {
		return messagehandler.NewCredentialChangedHandler(d).Handle
	}
	lost := func(d *delegations) func(context.Context, message.Message, *computerintegrationv1.ComputerBecameUnreachableV1) error {
		return messagehandler.NewComputerBecameUnreachableHandler(d).Handle
	}
	back := func(d *delegations) func(context.Context, message.Message, *computerintegrationv1.ComputerBecameReachableV1) error {
		return messagehandler.NewComputerBecameReachableHandler(d).Handle
	}
	gone := func(d *delegations) func(context.Context, message.Message, *computerintegrationv1.ComputerRemovedV1) error {
		return messagehandler.NewComputerRemovedHandler(d).Handle
	}

	for name, run := range map[string]func(err error) ([]any, error){
		"application removed": func(err error) ([]any, error) {
			return handle(t, removed, &accountintegrationv1.ApplicationRemovedV1{ApplicationId: "app"}, err)
		},
		"credential changed": func(err error) ([]any, error) {
			return handle(t, changed, &marketplaceintegrationv1.CredentialChangedV1{AuthorizationId: "auth", Change: marketplaceintegrationv1.CredentialChange_CREDENTIAL_CHANGE_RENEWED}, err)
		},
		"computer became unreachable": func(err error) ([]any, error) {
			return handle(t, lost, &computerintegrationv1.ComputerBecameUnreachableV1{ComputerId: "computer"}, err)
		},
		"computer became reachable": func(err error) ([]any, error) {
			return handle(t, back, &computerintegrationv1.ComputerBecameReachableV1{ComputerId: "computer"}, err)
		},
		"computer removed": func(err error) ([]any, error) {
			return handle(t, gone, &computerintegrationv1.ComputerRemovedV1{ComputerId: "computer"}, err)
		},
	} {
		t.Run(name, func(t *testing.T) {
			calls, err := run(nil)
			require.NoError(t, err)
			require.Len(t, calls, 1)
			failure := errors.New("unavailable")
			_, err = run(failure)
			require.ErrorIs(t, err, failure, "a failure of the use case is returned as is, for the message to be handled again")
			require.NotErrorIs(t, err, message.ErrPermanent)
		})
	}

	calls, err := handle(t, lost, &computerintegrationv1.ComputerBecameUnreachableV1{ComputerId: "computer"}, nil)
	require.NoError(t, err)
	require.Equal(t, []any{[]any{"presence", "computer"}}, calls)
	calls, _ = handle(t, back, &computerintegrationv1.ComputerBecameReachableV1{ComputerId: "computer"}, nil)
	require.Equal(t, []any{[]any{"returned", "computer"}}, calls)
	calls, _ = handle(t, gone, &computerintegrationv1.ComputerRemovedV1{ComputerId: "computer"}, nil)
	require.Equal(t, []any{[]any{"removed", "computer"}}, calls)

	// A Computer that Computer no longer knows has nothing left to apply.
	for _, run := range []func() error{
		func() error {
			_, err := handle(t, lost, &computerintegrationv1.ComputerBecameUnreachableV1{ComputerId: "computer"}, domain.ErrComputerNotUsable)
			return err
		},
		func() error {
			_, err := handle(t, back, &computerintegrationv1.ComputerBecameReachableV1{ComputerId: "computer"}, domain.ErrComputerNotUsable)
			return err
		},
		func() error {
			_, err := handle(t, gone, &computerintegrationv1.ComputerRemovedV1{ComputerId: "computer"}, domain.ErrComputerNotUsable)
			return err
		},
	} {
		require.ErrorIs(t, run(), message.ErrPermanent)
	}
}

// A message that names nothing breaks its sender's contract: no retry can
// change it, so it fails for good and reaches no use case.
func TestAMessageThatNamesNothingFailsForGood(t *testing.T) {
	for name, run := range map[string]func() ([]any, error){
		"application removed": func() ([]any, error) {
			return handle(t, func(d *delegations) func(context.Context, message.Message, *accountintegrationv1.ApplicationRemovedV1) error {
				return messagehandler.NewApplicationRemovedHandler(d).Handle
			}, &accountintegrationv1.ApplicationRemovedV1{ApplicationId: " "}, nil)
		},
		"credential changed": func() ([]any, error) {
			return handle(t, func(d *delegations) func(context.Context, message.Message, *marketplaceintegrationv1.CredentialChangedV1) error {
				return messagehandler.NewCredentialChangedHandler(d).Handle
			}, &marketplaceintegrationv1.CredentialChangedV1{}, nil)
		},
		"computer removed": func() ([]any, error) {
			return handle(t, func(d *delegations) func(context.Context, message.Message, *computerintegrationv1.ComputerRemovedV1) error {
				return messagehandler.NewComputerRemovedHandler(d).Handle
			}, &computerintegrationv1.ComputerRemovedV1{}, nil)
		},
		"desk assigned": func() ([]any, error) {
			return handle(t, func(d *delegations) func(context.Context, message.Message, *computerintegrationv1.DeskAssignedV1) error {
				return messagehandler.NewDeskAssignedHandler(d).Handle
			}, &computerintegrationv1.DeskAssignedV1{WorkId: "work"}, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			calls, err := run()
			require.ErrorIs(t, err, message.ErrPermanent)
			require.Empty(t, calls)
		})
	}
}

// Desk Assigned seats the execution under the message's ID, so its Inbox
// applies a redelivery once, at the time Computer seated the Desk.
func TestDeskAssignedSeatsUnderTheMessagesID(t *testing.T) {
	seatedAt := time.Date(2026, 11, 3, 8, 0, 0, 0, time.UTC)
	d := &delegations{}
	msg, assigned := messageOf(t, &computerintegrationv1.DeskAssignedV1{ComputerId: "computer", DeskId: "desk", WorkId: "work", OccurredAt: timestamppb.New(seatedAt)})
	handler := messagehandler.NewDeskAssignedHandler(d)
	require.NoError(t, handler.Handle(context.Background(), msg, assigned))
	require.Equal(t, []any{[]any{command.DeskSeated{Reference: msg.ID(), WorkID: "work", DeskID: "desk", SeatedAt: seatedAt}}}, d.calls)

	untimed := &delegations{err: command.ErrDeskNotHeld}
	msg, assigned = messageOf(t, &computerintegrationv1.DeskAssignedV1{DeskId: "desk", WorkId: "work"})
	err := messagehandler.NewDeskAssignedHandler(untimed).Handle(context.Background(), msg, assigned)
	require.ErrorIs(t, err, command.ErrDeskNotHeld)
	require.ErrorIs(t, err, message.ErrPermanent, "a Desk not held once the use case waited for it is left to the execution's reconciliation")
	require.True(t, untimed.calls[0].([]any)[0].(command.DeskSeated).SeatedAt.IsZero(), "a message without its time leaves the seating time to Agent")
}
