package taskqueue

import (
	"context"

	componenttask "github.com/go-jimu/components/task"
)

// LastAttempt reports whether the task attempt running under ctx is its last:
// it already retried as often as its ceiling allows, so a failure now ends
// it. Without retry metadata it reports false.
func LastAttempt(ctx context.Context) bool {
	execution, ok := componenttask.ExecutionInfoFromContext(ctx)
	if !ok {
		return false
	}
	retried, counted := execution.RetryCount()
	ceiling, capped := execution.MaxRetry()
	return counted && capped && retried >= ceiling
}
