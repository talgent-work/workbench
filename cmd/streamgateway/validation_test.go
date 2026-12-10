package main

import (
	"testing"

	"github.com/go-jimu/components/config/loader"
	"github.com/stretchr/testify/require"
)

// The shipped defaults start once the deployment supplies Agent's control
// token.
func TestTheDefaultsStartOnceTheControlTokenIsSupplied(t *testing.T) {
	load := func() Option {
		var opt Option
		require.NoError(t, loader.Load(&opt, loader.WithConfigurationDirectory("../../configs/streamgateway", "defaults"), loader.WithConfigFilePrefix("streamgateway")))
		return opt
	}
	t.Setenv("AGENT_CONTROL_TOKEN", "")
	require.ErrorContains(t, validateOption(load()), "agent config")
	t.Setenv("AGENT_CONTROL_TOKEN", "control")
	require.NoError(t, validateOption(load()))
}
