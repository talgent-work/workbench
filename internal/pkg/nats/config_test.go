package nats

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConfigValidate(t *testing.T) {
	require.NoError(t, Config{URL: "nats://localhost:4222"}.Validate())
	require.Error(t, Config{}.Validate())
	require.Error(t, Config{URL: " "}.Validate())
}
