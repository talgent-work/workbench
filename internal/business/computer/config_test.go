package computer_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/computer"
)

func validConfig() computer.Config {
	return computer.Config{ControlToken: "control", VerificationURI: "https://workbench.test/computers/connect", Cloud: computer.CloudConfig{
		ID: "01a19bc3-075a-7c57-b42b-7fdf73b611ed", Name: "Test Cloud", Namespace: "sandboxes", QuotaName: "executions",
		Demand: map[string]string{"requests.cpu": "1", "requests.memory": "1Gi"},
	}}
}

// The configuration check refuses at start what Computer cannot run without,
// and leaves the minimum version optional.
func TestTheConfigurationNamesWhatComputerNeedsToStart(t *testing.T) {
	require.NoError(t, validConfig().Validate())
	versioned := validConfig()
	versioned.MinimumVersion = "1.2.3"
	require.NoError(t, versioned.Validate())

	for name, change := range map[string]func(*computer.Config){
		"no control token":           func(c *computer.Config) { c.ControlToken = " " },
		"a relative verification":    func(c *computer.Config) { c.VerificationURI = "/computers/connect" },
		"a minimum that is no X.Y.Z": func(c *computer.Config) { c.MinimumVersion = "v1" },
		"no namespace":               func(c *computer.Config) { c.Cloud.Namespace = "" },
		"no Cloud identity":          func(c *computer.Config) { c.Cloud.ID = "cloud" },
		"no run memory":              func(c *computer.Config) { delete(c.Cloud.Demand, "requests.memory") },
		"an unreadable demand":       func(c *computer.Config) { c.Cloud.Demand["requests.cpu"] = "lots" },
	} {
		config := validConfig()
		change(&config)
		require.Error(t, config.Validate(), name)
	}
}
