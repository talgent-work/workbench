package taskqueue

import (
	"testing"

	"go.uber.org/fx"
)

// What a business module tags for a queue is what that queue's scheduler
// takes, and nothing tagged for another queue.
func TestPeriodicTagsReachTheirQueueOnly(t *testing.T) {
	var periodic []string
	app := fx.New(
		fx.NopLogger,
		fx.Provide(
			fx.Annotate(func() string { return "one periodic" }, fx.ResultTags(PeriodicTaskTag("marketplace"))),
			fx.Annotate(func() []string { return []string{"two", "periodic"} }, fx.ResultTags(PeriodicTasksTag("marketplace"))),
			fx.Annotate(func() string { return "elsewhere" }, fx.ResultTags(PeriodicTaskTag("storage"))),
		),
		fx.Invoke(fx.Annotate(func(s []string) { periodic = s }, fx.ParamTags(groupTag(periodicTaskGroup("marketplace"), false)))),
	)
	if err := app.Err(); err != nil {
		t.Fatal(err)
	}
	if len(periodic) != 3 {
		t.Fatalf("marketplace took periodic tasks %v", periodic)
	}
	for _, p := range periodic {
		if p == "elsewhere" {
			t.Fatalf("marketplace took a periodic task tagged for storage: %v", periodic)
		}
	}
}
