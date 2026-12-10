package main

import (
	"testing"

	"github.com/go-jimu/components/config/loader"
	"github.com/stretchr/testify/require"
)

// The shipped defaults start once the deployment supplies the control token,
// and the Gateway refuses to start without it.
func TestTheDefaultsStartOnceTheControlTokenIsSupplied(t *testing.T) {
	load := func() Option {
		var opt Option
		require.NoError(t, loader.Load(&opt, loader.WithConfigurationDirectory("../../configs/computer-gateway", "defaults"), loader.WithConfigFilePrefix("computer-gateway")))
		return opt
	}
	t.Setenv("COMPUTER_CONTROL_TOKEN", "")
	require.ErrorContains(t, validateOption(load()), "gateway config")
	t.Setenv("COMPUTER_CONTROL_TOKEN", "control")
	require.NoError(t, validateOption(load()))
}
