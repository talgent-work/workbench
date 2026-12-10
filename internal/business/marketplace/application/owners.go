package application

import (
	"context"
	"errors"
	"strings"

	"github.com/talgent-work/workbench/internal/business/marketplace/domain"
)

// ErrApplicationUnknown reports an Application that Account does not know.
var ErrApplicationUnknown = errors.New("marketplace: application not found")

// OwnedApplication is Account's answer about one Application: who owns it
// and whether it was removed.
type OwnedApplication struct {
	ID      string
	OwnerID string
	Removed bool
}

// AccountPort asks Account's Application Ownership Query.
type AccountPort interface {
	GetApplication(ctx context.Context, applicationID string) (OwnedApplication, error)
}

// Caller is the trusted identity a request speaks for: a person, or an
// Application calling as itself.
type Caller struct {
	UserID        string
	ApplicationID string
}

// Requester is who a request speaks for and whose resources it reaches: the
// trusted Caller, and the Application the request names, empty for the
// caller's own.
type Requester struct {
	Caller        Caller
	ApplicationID string
}

// Owners decides whose installations and Provider Authorizations a request
// reaches: the caller's own, or an Application the calling person owns
// (Application Owner manages).
type Owners struct {
	ownership AccountPort
}

func NewOwners(ownership AccountPort) *Owners {
	return &Owners{ownership: ownership}
}

// Resolve returns the owner a request reaches. An Application reaches only
// itself, so it names no Application or itself. A person reaches their own,
// or, naming an Application, that Application while they are its
// Application Owner and it is not removed.
func (o *Owners) Resolve(ctx context.Context, requester Requester) (string, error) {
	owner, err := o.ResolveOwner(ctx, requester)
	return owner.ID, err
}

// ResolveOwner is Resolve with the kind of owner reached: a person or an
// Application, which owns a Connector it adds as a person does.
func (o *Owners) ResolveOwner(ctx context.Context, requester Requester) (domain.ConnectorOwner, error) {
	caller, applicationID := requester.Caller, strings.TrimSpace(requester.ApplicationID)
	if caller.ApplicationID != "" {
		if applicationID != "" && applicationID != caller.ApplicationID {
			return domain.ConnectorOwner{}, domain.ErrPermissionDenied
		}
		return domain.ConnectorOwner{Kind: domain.OwnerApplication, ID: caller.ApplicationID}, nil
	}
	if strings.TrimSpace(caller.UserID) == "" {
		return domain.ConnectorOwner{}, ErrUnauthenticated
	}
	if applicationID == "" {
		return domain.ConnectorOwner{Kind: domain.OwnerPerson, ID: caller.UserID}, nil
	}
	if o.ownership == nil {
		return domain.ConnectorOwner{}, domain.ErrPermissionDenied
	}
	owned, err := o.ownership.GetApplication(ctx, applicationID)
	if errors.Is(err, ErrApplicationUnknown) {
		return domain.ConnectorOwner{}, domain.ErrPermissionDenied
	}
	if err != nil {
		return domain.ConnectorOwner{}, err
	}
	if owned.OwnerID != caller.UserID || owned.Removed {
		return domain.ConnectorOwner{}, domain.ErrPermissionDenied
	}
	return domain.ConnectorOwner{Kind: domain.OwnerApplication, ID: owned.ID}, nil
}
