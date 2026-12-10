package pkg

import (
	"github.com/go-jimu/components/logging"
	"go.uber.org/fx"
)

// Module provides what every process shares: its logger. Each client a
// process uses is the Module of its own package under internal/pkg, listed
// before any business module: fx stops hooks in reverse registration order,
// so those clients close only after every business module that uses them has
// stopped and drained its Domain Events.
var Module = fx.Module("internal.pkg",
	fx.Provide(logging.New),
)
