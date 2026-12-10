package dispatcher_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/dispatcher"
)

func TestAgentFeedbackConfigValidate(t *testing.T) {
	require.NoError(t, dispatcher.AgentFeedbackConfig{Addr: "http://controlplane:8080", Token: "token"}.Validate())
	require.Error(t, dispatcher.AgentFeedbackConfig{}.Validate())
	require.Error(t, dispatcher.AgentFeedbackConfig{Addr: "http://controlplane:8080"}.Validate())
	require.Error(t, dispatcher.AgentFeedbackConfig{Token: "token"}.Validate())
}

func TestInstanceIDValidate(t *testing.T) {
	require.NoError(t, dispatcher.InstanceID("disp-1").Validate())
	require.Error(t, dispatcher.InstanceID("").Validate())
	require.Error(t, dispatcher.InstanceID(" ").Validate())
}

func TestGRPCAddrValidate(t *testing.T) {
	require.NoError(t, dispatcher.GRPCAddr("127.0.0.1:8083").Validate())
	require.NoError(t, dispatcher.GRPCAddr("dispatcher-0.dispatcher:8083").Validate())
	require.Error(t, dispatcher.GRPCAddr("").Validate())
	require.Error(t, dispatcher.GRPCAddr(":8083").Validate())
	require.Error(t, dispatcher.GRPCAddr("127.0.0.1").Validate())
	require.Error(t, dispatcher.GRPCAddr("127.0.0.1:").Validate())
}
