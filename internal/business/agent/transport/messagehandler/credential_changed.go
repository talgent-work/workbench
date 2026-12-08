// Package messagehandler receives the Integration Messages Agent consumes,
// one handler per message, each delegating to one use case.
package messagehandler

import (
	"context"
	"fmt"
	"strings"

	"github.com/go-jimu/components/message"

	marketplaceintegrationv1 "github.com/talgent-work/contracts/gen/go/marketplace/integration/v1"
)

// CredentialChanges follows a credential change of a Provider Authorization.
type CredentialChanges interface {
	CredentialChanged(ctx context.Context, messageID, authorizationID string) error
}

// CredentialChangedHandler receives Marketplace's Credential Changed. Every
// kind of change is handled alike: the Works using the authorization receive
// whatever Marketplace supplies now, so a repeated or reordered message
// leads to the same delivery.
type CredentialChangedHandler struct {
	changes CredentialChanges
}

func NewCredentialChangedHandler(changes CredentialChanges) *CredentialChangedHandler {
	return &CredentialChangedHandler{changes: changes}
}

// Handle delivers the authorization's current credentials to the Works using
// it. A message that names no authorization breaks Marketplace's contract and
// fails for good.
func (h *CredentialChangedHandler) Handle(ctx context.Context, msg message.Message, changed *marketplaceintegrationv1.CredentialChangedV1) error {
	if strings.TrimSpace(changed.GetAuthorizationId()) == "" {
		return fmt.Errorf("%w: agent: Credential Changed names no authorization", message.ErrPermanent)
	}
	return h.changes.CredentialChanged(ctx, msg.ID(), changed.GetAuthorizationId())
}
