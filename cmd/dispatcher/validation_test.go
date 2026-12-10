package main

import (
	"testing"

	"github.com/go-jimu/components/config/loader"
	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/dispatcher"
)

// The shipped defaults start once the deployment supplies the tokens and an
// instance ID, which main generates when none is set.
func TestTheDefaultsStartOnceTheTokensAreSupplied(t *testing.T) {
	load := func() Option {
		var opt Option
		require.NoError(t, loader.Load(&opt, loader.WithConfigurationDirectory("../../configs/dispatcher", "defaults"), loader.WithConfigFilePrefix("dispatcher")))
		opt.InstanceID = dispatcher.InstanceID("disp-test")
		return opt
	}
	t.Setenv("AGENT_FEEDBACK_TOKEN", "")
	t.Setenv("DISPATCHER_EXECUTION_CONTROL_TOKEN", "control")
	require.ErrorContains(t, validateOption(load()), "agent-feedback config")
	t.Setenv("AGENT_FEEDBACK_TOKEN", "feedback")
	require.NoError(t, validateOption(load()))
}
