// Package runtimetest runs the bounded contexts' runtimes in a test app, as
// pkg.Lifecycle does in a process, for tests that compose context modules
// without the process's entry points.
package runtimetest

import (
	"errors"

	"github.com/go-jimu/components/lifecycle"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/pkg/runtimes"
)

// Option starts every runtime the app's modules provide, in their order,
// once the hooks listed before it started, and shuts them down in reverse
// before those stop. List it after the context modules.
func Option() fx.Option {
	return fx.Invoke(fx.Annotate(func(lc fx.Lifecycle, all []runtimes.Runtime) error {
		group := lifecycle.NewGroup()
		var added []error
		for _, runtime := range runtimes.Ordered(all) {
			added = append(added, group.Add(runtime.Name, runtime.Service))
		}
		lc.Append(fx.StartStopHook(group.Start, group.Shutdown))
		return errors.Join(added...)
	}, fx.ParamTags("", runtimes.Tag)))
}
