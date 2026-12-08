package application

import (
	"context"

	domainevent "github.com/go-jimu/components/event"
	"github.com/go-jimu/components/transaction"

	"github.com/talgent-work/workbench/internal/business/marketplace/domain"
)

// CredentialChangeDispatch is the AuthorizationStore every credential
// operation saves through. It saves an authorization and dispatches the
// credential changes the authorization recorded in one transaction, so
// renewal, reauthorization, cancellation and accepted revocation all reach
// consumers however they were triggered: a change commits with the record of
// its events, and a dispatch error rolls the change back.
type CredentialChangeDispatch struct {
	AuthorizationStore
	transactions transaction.Transactor
	events       domainevent.Dispatcher
}

var _ AuthorizationStore = (*CredentialChangeDispatch)(nil)

// NewCredentialChangeDispatch saves through store in transactions of
// Marketplace's database and dispatches to events, Marketplace's Outbox.
func NewCredentialChangeDispatch(store AuthorizationStore, transactions transaction.Transactor, events domainevent.Dispatcher) *CredentialChangeDispatch {
	return &CredentialChangeDispatch{AuthorizationStore: store, transactions: transactions, events: events}
}

func (s *CredentialChangeDispatch) Save(ctx context.Context, authorization *domain.ProviderAuthorization) error {
	return s.transactions.Within(ctx, func(ctx context.Context) error {
		if err := s.AuthorizationStore.Save(ctx, authorization); err != nil {
			return err
		}
		events := authorization.Events()
		if len(events) == 0 {
			return nil
		}
		return s.events.DispatchAll(ctx, events)
	})
}
