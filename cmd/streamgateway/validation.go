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
		{name: "clickhouse", validate: opt.ClickHouse.Validate},
		{name: "nats", validate: opt.NATS.Validate},
		{name: "agent", validate: opt.Agent.Validate},
		{name: "live", validate: opt.Live.Validate},
	} {
		if err := component.validate(); err != nil {
			return fmt.Errorf("%s config: %w", component.name, err)
		}
	}
	return nil
}
