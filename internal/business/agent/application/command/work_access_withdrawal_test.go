package command_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/agent/application/command"
	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

type streamAccess struct {
	sent []command.WorkAccessWithdrawal
}

func (s *streamAccess) PublishWorkAccessWithdrawal(_ context.Context, w command.WorkAccessWithdrawal) error {
	s.sent = append(s.sent, w)
	return nil
}

// A withdrawal names the readers who lost access and carries the event's ID,
// so a repeat of the same event sends the same withdrawal.
func TestAWithdrawalNamesTheReadersWhoLostAccess(t *testing.T) {
	streams := &streamAccess{}
	withdrawals := command.NewWorkAccessWithdrawals(streams)
	revoked := domain.WorkShareRevoked{EventID: uuid.NewString(), OccurredAt: time.Now().UTC(), WorkID: "w", ReaderID: "reader"}
	private := domain.WorkMadePrivate{EventID: uuid.NewString(), OccurredAt: time.Now().UTC(), WorkID: "w", Owners: []string{"owner"}, ShareReaderIDs: []string{"kept"}}

	require.NoError(t, withdrawals.EndRevokedReader(context.Background(), revoked))
	require.NoError(t, withdrawals.EndRevokedReader(context.Background(), revoked))
	require.NoError(t, withdrawals.EndUnretainedReaders(context.Background(), private))

	require.Equal(t, []command.WorkAccessWithdrawal{
		{ID: revoked.EventID, WorkID: "w", RevokedReaderID: "reader"},
		{ID: revoked.EventID, WorkID: "w", RevokedReaderID: "reader"},
		{ID: private.EventID, WorkID: "w", MadePrivate: true, RetainedReaderIDs: []string{"owner", "kept"}},
	}, streams.sent)
}
