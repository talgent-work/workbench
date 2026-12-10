package clickhouse

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConfigValidate(t *testing.T) {
	require.NoError(t, Config{DSN: "clickhouse://127.0.0.1:9000?database=default"}.Validate())
	require.Error(t, Config{}.Validate())
	require.Error(t, Config{DSN: "clickhouse://127.0.0.1:9000?dial_timeout=soon"}.Validate())
}
