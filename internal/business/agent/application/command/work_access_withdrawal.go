package command

import (
	"context"
	"slices"

	"github.com/talgent-work/workbench/internal/business/agent/domain"
)

// WorkAccessWithdrawal tells open message-stream readers of one Work that
// access ended: for the revoked reader, or, when the Work became private, for
// every reader other than the retained ones. ID names it by the event it
// follows, so a repeat is recognizably the same withdrawal.
type WorkAccessWithdrawal struct {
	ID                string
	WorkID            string
	RevokedReaderID   string
	MadePrivate       bool
	RetainedReaderIDs []string
}

// StreamAccessPort reaches the open message streams of a Work.
type StreamAccessPort interface {
	PublishWorkAccessWithdrawal(context.Context, WorkAccessWithdrawal) error
}

// WorkAccessWithdrawals ends revoked stream access (End revoked stream
// access): a reader no longer allowed stops reading the Work's message stream
// at once. A repeated withdrawal ends nothing more, and a reader that
// reconnects is admitted again only from current facts.
type WorkAccessWithdrawals struct {
	streams StreamAccessPort
}

func NewWorkAccessWithdrawals(streams StreamAccessPort) *WorkAccessWithdrawals {
	return &WorkAccessWithdrawals{streams: streams}
}

// EndRevokedReader ends the stream of the reader whose Work Share was revoked.
func (w *WorkAccessWithdrawals) EndRevokedReader(ctx context.Context, revoked domain.WorkShareRevoked) error {
	return w.streams.PublishWorkAccessWithdrawal(ctx, WorkAccessWithdrawal{ID: revoked.EventID, WorkID: revoked.WorkID, RevokedReaderID: revoked.ReaderID})
}

// EndUnretainedReaders ends the stream of every reader of a Work made private
// other than its Owners and its Work Share holders.
func (w *WorkAccessWithdrawals) EndUnretainedReaders(ctx context.Context, private domain.WorkMadePrivate) error {
	return w.streams.PublishWorkAccessWithdrawal(ctx, WorkAccessWithdrawal{
		ID: private.EventID, WorkID: private.WorkID, MadePrivate: true,
		RetainedReaderIDs: append(slices.Clone(private.Owners), private.ShareReaderIDs...),
	})
}
