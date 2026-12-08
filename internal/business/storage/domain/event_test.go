package domain

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/talgent-work/workbench/internal/testsupport/eventtest"
)

// A file change names its Directory and its writer as plain facts, keyed by
// the Directory, and survives its stored JSON form unchanged, so the Outbox
// publishes from a record exactly what was recorded.
func TestFileChangedNamesItsDirectoryAndWriter(t *testing.T) {
	owner, err := NewDirectoryOwner([]OwnerFact{{Condition: "subject", Value: "case:1"}})
	require.NoError(t, err)
	directory, err := NewDirectoryID(owner, "inputs")
	require.NoError(t, err)
	writer, err := WorkWriter("work-1")
	require.NoError(t, err)
	at := time.Date(2026, 12, 8, 9, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))

	changed := RecordFileChanged(directory, "b.md", "a.md", FileRenamed, writer, at)

	require.Equal(t, FileChanged{
		DirectoryOwner: owner.Facts(), DirectoryName: "inputs",
		Name: "b.md", PreviousName: "a.md", Operation: FileRenamed, WriterWorkID: "work-1",
	}, eventtest.One(t, changed))
	require.Equal(t, at.UTC(), changed.OccurredAt)
	require.Equal(t, directory.Key(), changed.Key())
	require.NoError(t, changed.Validate())

	stored, err := json.Marshal(changed)
	require.NoError(t, err)
	var decoded FileChanged
	require.NoError(t, json.Unmarshal(stored, &decoded))
	require.Equal(t, changed, decoded)
}

// A change that names no file, no Directory or no known operation is
// refused at dispatch.
func TestFileChangedNamesWhatChanged(t *testing.T) {
	valid := FileChanged{DirectoryOwner: []OwnerFact{{Condition: "subject", Value: "case:1"}}, DirectoryName: "inputs", Name: "a.md", Operation: FileCreated}
	require.NoError(t, valid.Validate())
	for _, invalid := range []func(*FileChanged){
		func(e *FileChanged) { e.DirectoryOwner = nil },
		func(e *FileChanged) { e.DirectoryName = "" },
		func(e *FileChanged) { e.Name = "" },
		func(e *FileChanged) { e.Operation = "moved" },
	} {
		changed := valid
		invalid(&changed)
		require.ErrorIs(t, changed.Validate(), ErrInvalidFileChanged)
	}
}
