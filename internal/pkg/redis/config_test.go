package redis

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConfigValidate(t *testing.T) {
	require.NoError(t, Config{Addr: "127.0.0.1:6379"}.Validate())
	require.NoError(t, Config{Addr: "redis:6379", Password: "secret", DB: 2}.Validate())
	require.Error(t, Config{}.Validate())
	require.Error(t, Config{Addr: "  "}.Validate())
	require.Error(t, Config{Addr: "127.0.0.1:6379", DB: -1}.Validate())
}
