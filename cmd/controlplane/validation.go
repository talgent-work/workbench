package main

import (
	"fmt"
)

func validateOption(opt Option) error {
	for _, component := range []struct {
		name     string
		validate func() error
	}{
		{name: "http", validate: opt.HTTP.Validate},
		{name: "outbox", validate: opt.Outbox.Validate},
		{name: "inbox", validate: opt.Inbox.Validate},
		{name: "redis", validate: opt.Redis.Validate},
		{name: "nats", validate: opt.NATS.Validate},
		{name: "clickhouse", validate: opt.ClickHouse.Validate},
		{name: "kubernetes", validate: opt.Kubernetes.Validate},
		{name: "computer", validate: opt.Computer.Validate},
		{name: "storage", validate: opt.Storage.Validate},
		{name: "marketplace-taskqueue", validate: opt.MarketplaceTaskQueue.Validate},
		{name: "agent-taskqueue", validate: opt.AgentTaskQueue.Validate},
		{name: "agent-preparation-taskqueue", validate: opt.AgentPreparationTaskQueue.Validate},
		{name: "storage-preview-taskqueue", validate: opt.StoragePreviewTaskQueue.Validate},
		{name: "storage-maintenance-taskqueue", validate: opt.StorageMaintenanceTaskQueue.Validate},
		{name: "account-maintenance-taskqueue", validate: opt.AccountMaintenanceTaskQueue.Validate},
		{name: "marketplace", validate: opt.Marketplace.Validate},
		{name: "agent-marketplace", validate: opt.AgentMarketplace.Validate},
		{name: "agent-built-in-plugins", validate: opt.AgentBuiltInPlugins.Validate},
		{name: "account", validate: opt.Account.Validate},
		{name: "agent-account", validate: opt.AgentAccount.Validate},
		{name: "agent-personal-variables", validate: opt.AgentPersonalVariables.Validate},
		{name: "agent-storage", validate: opt.AgentStorage.Validate},
		{name: "agent-rpc", validate: opt.AgentRPC.Validate},
		{name: "agent-computer", validate: opt.AgentComputer.Validate},
		{name: "agent-recovery", validate: opt.AgentRecovery.Validate},
		{name: "agent-credential-changes", validate: opt.AgentCredentialChanges.Validate},
		{name: "agent-input-changes", validate: opt.AgentInputChanges.Validate},
		{name: "agent-desk-assignments", validate: opt.AgentDeskAssignments.Validate},
		{name: "agent-computer-presence", validate: opt.AgentComputerPresence.Validate},
		{name: "agent-application-removal", validate: opt.AgentApplicationRemoval.Validate},
		{name: "trace-clickhouse", validate: opt.TraceClickHouse.Validate},
		{name: "trace-access", validate: opt.TraceAccess.Validate},
	} {
		if err := component.validate(); err != nil {
			return fmt.Errorf("%s config: %w", component.name, err)
		}
	}
	return nil
}
