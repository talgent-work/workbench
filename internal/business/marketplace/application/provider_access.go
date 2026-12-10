package application

import (
	"context"
	"errors"
	"time"

	"github.com/talgent-work/workbench/internal/business/marketplace/application/query"
	"github.com/talgent-work/workbench/internal/business/marketplace/domain"
)

const (
	// accessObservationTimeout bounds one live observation of a Provider's reach.
	accessObservationTimeout = 2 * time.Minute
	// authorizationObservationTimeout bounds the observation an authorization
	// callback waits for; a slower one continues as a scheduled observation.
	authorizationObservationTimeout = 15 * time.Second
	// scopeSaveAttempts covers credential renewals saved while observing.
	scopeSaveAttempts = 3
)

// ProviderAccessView is the Provider page's read: the connection state and,
// while connected, the accounts, repositories and permissions last observed.
type ProviderAccessView struct {
	State       *query.ProviderConnectionState
	Accounts    []ProviderAccount
	Permissions []ProviderPermission
	ManageURL   string
	// ObservedAt is when the reach was last observed; zero when never.
	ObservedAt time.Time
	// AccessUnavailable reports that a requested observation failed; the last
	// observed reach is still shown and the authorization's state is unchanged.
	AccessUnavailable bool
}

// BeginProviderAuthorization is an owner's request to connect a Provider,
// returning to RedirectURI.
type BeginProviderAuthorization struct {
	Provider    domain.Provider
	RedirectURI string
}

func (a *PersonalConnections) BeginPersonalAuthorization(ctx context.Context, requester Requester, begin BeginProviderAuthorization) (BeginProviderAuthorizationResult, error) {
	owner, err := a.owners.Resolve(ctx, requester)
	if err != nil {
		return BeginProviderAuthorizationResult{}, err
	}
	port, err := a.establishment(begin.Provider)
	if err != nil {
		return BeginProviderAuthorizationResult{}, err
	}
	return port.BeginProviderAuthorization(ctx, BeginProviderAuthorizationInput{OwnerID: owner, Provider: begin.Provider, RedirectURI: begin.RedirectURI})
}

// ListAccessibleRepositories offers the repositories last observed as reachable
// under the owner's authorization, without asking the Provider. The Provider
// still decides each actual access when a repository is used.
func (a *PersonalConnections) ListAccessibleRepositories(ctx context.Context, requester Requester, provider domain.Provider) ([]ProviderRepository, error) {
	actor, err := a.owners.Resolve(ctx, requester)
	if err != nil {
		return nil, err
	}
	auth, err := a.authorizations.GetByOwnerAndProvider(ctx, actor, provider)
	if errors.Is(err, domain.ErrProviderNotFound) {
		return nil, ErrProviderUnavailable
	}
	if err != nil {
		return nil, err
	}
	if err := auth.CredentialSupplyError(); err != nil {
		return nil, err
	}
	return assembleRepositories(auth.Provider, auth.AccessScope.Repositories()), nil
}

// GetProviderAccess describes the connection and its last observed reach.
// Permissions are those granted when observed, or those connecting requests.
func (a *PersonalConnections) GetProviderAccess(ctx context.Context, requester Requester, provider domain.Provider) (ProviderAccessView, error) {
	actor, err := a.owners.Resolve(ctx, requester)
	if err != nil {
		return ProviderAccessView{}, err
	}
	return a.providerAccess(ctx, actor, provider)
}

func (a *PersonalConnections) providerAccess(ctx context.Context, actor string, provider domain.Provider) (ProviderAccessView, error) {
	declaration, err := a.declared(provider)
	if err != nil {
		return ProviderAccessView{}, err
	}
	state, err := a.queries.GetProviderConnectionState(ctx, actor, provider)
	if err != nil {
		return ProviderAccessView{}, err
	}
	view := ProviderAccessView{State: state}
	// Only a Provider that decides what an authorization reaches is observed.
	if !declaration.ObservesAccessScope {
		return view, nil
	}
	if view.ManageURL, err = a.github.ManageURL(ctx, provider); err != nil {
		view.ManageURL = ""
	}
	if state.Status != string(domain.ProviderAuthorizationActive) {
		// Unknown requested permissions are omitted rather than guessed.
		view.Permissions, _ = a.github.RequestedPermissions(ctx, provider)
		return view, nil
	}
	auth, err := a.authorizations.GetByOwnerAndProvider(ctx, actor, provider)
	if err != nil {
		return ProviderAccessView{}, err
	}
	view.Accounts, view.Permissions, view.ObservedAt = assembleScope(auth.Provider, auth.AccessScope)
	return view, nil
}

// RefreshProviderAccess observes the owner's reach now, on the owner's request.
// A failed observation keeps the last observed reach and reports it as
// unavailable.
func (a *PersonalConnections) RefreshProviderAccess(ctx context.Context, requester Requester, provider domain.Provider) (ProviderAccessView, error) {
	actor, err := a.owners.Resolve(ctx, requester)
	if err != nil {
		return ProviderAccessView{}, err
	}
	auth, err := a.authorizations.GetByOwnerAndProvider(ctx, actor, provider)
	if err != nil && !errors.Is(err, domain.ErrProviderNotFound) {
		return ProviderAccessView{}, err
	}
	var observeErr error
	if auth != nil && auth.IsActive() {
		observeErr = a.ObserveAccessScope(ctx, auth.ID)
	}
	view, err := a.providerAccess(ctx, actor, provider)
	if err != nil {
		return ProviderAccessView{}, err
	}
	if observeErr != nil {
		if !errors.Is(observeErr, ErrProviderUnavailable) && !errors.Is(observeErr, domain.ErrAuthorizationReconnectRequired) {
			return ProviderAccessView{}, observeErr
		}
		view.AccessUnavailable = true
	}
	return view, nil
}

// ObserveAccessScope replaces an Active authorization's retained scope with a
// live observation. A failed observation changes nothing and is returned, so
// the caller decides whether to retry. A non-Active authorization reaches
// nothing and is left alone.
func (a *PersonalConnections) ObserveAccessScope(ctx context.Context, authorizationID string) error {
	return a.observeAccessScope(ctx, authorizationID, accessObservationTimeout)
}

func (a *PersonalConnections) observeAccessScope(ctx context.Context, authorizationID string, timeout time.Duration) error {
	auth, err := a.authorizations.Get(ctx, authorizationID)
	if errors.Is(err, domain.ErrProviderNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !auth.IsActive() {
		return nil
	}
	if declaration, err := a.declared(auth.Provider); err != nil || !declaration.ObservesAccessScope {
		return nil
	}
	observeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var scope domain.AccessScope
	err = a.withFreshToken(observeCtx, auth, func(token string) (err error) {
		scope, err = a.github.ObserveAccess(observeCtx, token)
		return err
	})
	if err != nil {
		return err
	}
	// Observation may renew the credential and save the authorization; apply
	// the scope to the current version.
	for attempt := 0; ; attempt++ {
		current, err := a.authorizations.Get(ctx, authorizationID)
		if errors.Is(err, domain.ErrProviderNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if !current.IsActive() {
			return nil
		}
		if err := current.ObserveAccessScope(scope); err != nil {
			return err
		}
		err = a.authorizations.Save(ctx, current)
		if !errors.Is(err, domain.ErrConcurrentModification) || attempt == scopeSaveAttempts-1 {
			return err
		}
	}
}

// observeAfterAuthorization records the reach of a newly established or
// reauthorized authorization so the owner sees it at once. Failure leaves the
// scope to the next observation.
func (a *PersonalConnections) observeAfterAuthorization(ctx context.Context, authorizationID string) {
	if err := a.observeAccessScope(context.WithoutCancel(ctx), authorizationID, authorizationObservationTimeout); err != nil && a.tasks != nil {
		_ = a.tasks.ScheduleAccessScopeObservation(context.WithoutCancel(ctx), authorizationID)
	}
}

// withFreshToken calls the Provider with the authorization's current
// credential. A Provider that rejects it before its stated expiry gets one
// renewed credential; a second rejection is final.
func (a *PersonalConnections) withFreshToken(ctx context.Context, auth *domain.ProviderAuthorization, call func(token string) error) error {
	if a.credentials == nil {
		return ErrProviderUnavailable
	}
	_, token, err := a.credentials.Fresh(ctx, auth.ID, auth.OwnerID, false)
	if err != nil {
		return err
	}
	if err = call(token); !errors.Is(err, ErrCredentialRejected) {
		return err
	}
	if _, token, err = a.credentials.Fresh(ctx, auth.ID, auth.OwnerID, true); err != nil {
		return err
	}
	if err = call(token); errors.Is(err, ErrCredentialRejected) {
		return NewProviderError(ProviderErrorCredentialFailed, false, "the Provider rejected the renewed credential", err)
	}
	return err
}
