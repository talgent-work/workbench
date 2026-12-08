package domain

import "github.com/talgent-work/workbench/internal/pkg/occurrence"

// Occurrence names an event: its EventID, a UUIDv7 given when the Aggregate
// records it, and its OccurredAt. A publication reads both from the event.
type Occurrence = occurrence.Occurrence
