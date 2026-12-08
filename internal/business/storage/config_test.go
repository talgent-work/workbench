package storage

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/business/storage/application"
	"github.com/talgent-work/workbench/internal/business/storage/domain"
)

func validConfig(t *testing.T) Config {
	return Config{PersistentRoot: t.TempDir(), WorkingRoot: t.TempDir(), LinkSecret: "s", AgentToken: "a",
		Mounts: MountConfig{NASClaim: "nas", JuiceFSClaim: "juicefs"}, Preview: PreviewConfig{GotenbergAddress: "http://gotenberg"}}
}

// The core starts with Agent as its only caller; callers beyond it, such as
// an extension's, are configured only when deployed.
func TestConfigNeedsOnlyAgentAmongItsCallers(t *testing.T) {
	config := validConfig(t)
	require.NoError(t, config.Validate())
	config.AgentToken = " "
	require.Error(t, config.Validate())
	config = validConfig(t)
	config.Mounts.JuiceFSClaim = ""
	require.Error(t, config.Validate(), "every backend's claim is named")
}

// Each caller of whole content maps beneath its own prefix, which no other
// caller's overlaps.
func TestMappingPrefixesAreMappedPathsApartFromEachOther(t *testing.T) {
	config := validConfig(t)
	config.ContentCallers = []ContentCallerConfig{{Token: "k", MappingPrefix: "project-originals"}, {Token: "m"}}
	require.NoError(t, config.Validate())
	config.ContentCallers = append(config.ContentCallers, ContentCallerConfig{Token: "n", MappingPrefix: "project-originals/x"})
	require.Error(t, config.Validate(), "one caller's tree lies inside another's")
	config.ContentCallers = []ContentCallerConfig{{Token: "k", MappingPrefix: "../escape"}}
	require.Error(t, config.Validate())
}

// A Work without a Session Workspace sends up to 64 MiB to publish an
// Artifact unless a test lowers the bound; cases exercise the bound lowered.
func TestTheSentContentBoundIs64MiB(t *testing.T) {
	require.Equal(t, 64<<20, domain.MaxSentContentBytes)
	app, err := assemble(validConfig(t), nil, nil, application.TaskLanes{}, application.Ports{}, slog.Default())
	require.NoError(t, err)
	require.Equal(t, domain.MaxSentContentBytes, app.SentContentLimit())
}
