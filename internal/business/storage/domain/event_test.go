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

// A File Changed an Outbox record of the earlier release stores, where
// event_id and occurred_at came from an embedded value, decodes with the same
// EventID and OccurredAt and encodes back under the same names.
func TestAStoredFileChangedKeepsItsEventIDAndTime(t *testing.T) {
	stored := `{"event_id":"0193b4c2-7d10-7a3e-9f00-1a2b3c4d5e6f","occurred_at":"2026-12-08T01:00:00Z","directory_owner":[{"condition":"subject","value":"case:1"}],"directory_name":"inputs","name":"a.md","operation":"created","writer_work_id":"work-1"}`

	var changed FileChanged
	require.NoError(t, json.Unmarshal([]byte(stored), &changed))
	require.Equal(t, "0193b4c2-7d10-7a3e-9f00-1a2b3c4d5e6f", changed.EventID)
	require.Equal(t, time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC), changed.OccurredAt)
	encoded, err := json.Marshal(changed)
	require.NoError(t, err)
	require.JSONEq(t, stored, string(encoded))
}
