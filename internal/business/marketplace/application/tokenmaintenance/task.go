package tokenmaintenance

import (
	"hash/fnv"
	"time"

	componenttask "github.com/go-jimu/components/task"
)

// AuthorizationTaskEnqueueOptions is the policy of one authorization's
// renewal: delayed by a jitter stable per authorization, unique for a scan
// interval past it, so the scans that find it meanwhile schedule nothing more.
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
