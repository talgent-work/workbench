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
		{name: "redis", validate: opt.Redis.Validate},
		{name: "gateway", validate: opt.Gateway.Validate},
	} {
		if err := component.validate(); err != nil {
			return fmt.Errorf("%s config: %w", component.name, err)
		}
	}
	return nil
}
