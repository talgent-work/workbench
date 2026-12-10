package main

import (
	"fmt"
)

// validateOption checks every section the dispatcher starts with; main fills
// a missing instance ID before it runs.
func validateOption(opt Option) error {
	for _, component := range []struct {
		name     string
		validate func() error
	}{
		{name: "http", validate: opt.HTTP.Validate},
		{name: "redis", validate: opt.Redis.Validate},
		{name: "clickhouse", validate: opt.ClickHouse.Validate},
		{name: "kafka", validate: opt.Kafka.Validate},
		{name: "nats", validate: opt.NATS.Validate},
		{name: "ownership", validate: opt.Ownership.Validate},
		{name: "instance_id", validate: opt.InstanceID.Validate},
		{name: "grpc_addr", validate: opt.GRPCAddr.Validate},
		{name: "agent-feedback", validate: opt.AgentFeedback.Validate},
		{name: "native-execution", validate: opt.NativeExecution.Validate},
	} {
		if err := component.validate(); err != nil {
			return fmt.Errorf("%s config: %w", component.name, err)
		}
	}
	return nil
}
