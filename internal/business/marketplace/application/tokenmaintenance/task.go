package tokenmaintenance

import (
	"hash/fnv"
	"time"

	componenttask "github.com/go-jimu/components/task"
)

const (
	TaskTypeRefreshScan          componenttask.Kind = "scm.github_authorization_refresh_scan.v1"
	TaskTypeRefreshAuthorization componenttask.Kind = "scm.github_authorization_refresh.v1"
)

type RefreshScanPayload struct{}

func RegisterTaskSchemas(registry *componenttask.SchemaRegistry, cfg Config) error {
	normalized, err := cfg.Normalize()
	if err != nil {
		return err
	}
	for _, registration := range []struct {
		def     componenttask.Definition
		factory func() any
	}{
		{def: taskDefinition(TaskTypeRefreshScan, normalized.QueueName), factory: func() any { return &RefreshScanPayload{} }},
		{def: taskDefinition(TaskTypeRefreshAuthorization, normalized.QueueName), factory: func() any { return &RefreshAuthorizationPayload{} }},
	} {
		if err := registry.Register(registration.def, registration.factory); err != nil {
			return err
		}
	}
	return nil
}

func taskDefinition(taskType componenttask.Kind, queue string) componenttask.Definition {
	return componenttask.Definition{Kind: taskType, Queue: queue}
}

func AuthorizationTaskEnqueueOptions(authorizationID string, cfg Config) []componenttask.EnqueueOption {
	jitter := StableJitter(authorizationID, cfg.ScanInterval.Duration())
	return []componenttask.EnqueueOption{
		componenttask.WithDelay(jitter),
		componenttask.WithMaxRetry(5),
		componenttask.WithTimeout(5 * time.Minute),
		componenttask.WithUnique(cfg.ScanInterval.Duration() + jitter),
	}
}

func RefreshScanUniqueTTL(cfg Config) time.Duration {
	interval := cfg.ScanInterval.Duration()
	if interval <= 0 {
		interval = defaultScanInterval
	}
	unique := interval - time.Second
	if unique < time.Second {
		return time.Second
	}
	return unique
}

func StableJitter(key string, window time.Duration) time.Duration {
	if window <= 0 {
		return 0
	}
	if window > time.Minute {
		window = time.Minute
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(key))
	return time.Duration(h.Sum64() % uint64(window))
}
