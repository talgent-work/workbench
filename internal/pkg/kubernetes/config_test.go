package kubernetes

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// An empty kubeconfig path is the in-cluster configuration, not a missing one.
func TestConfigValidateAcceptsInClusterAndPath(t *testing.T) {
	require.NoError(t, Config{}.Validate())
	require.NoError(t, Config{KubeconfigPath: "/etc/kube/config"}.Validate())
}
