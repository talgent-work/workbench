package dispatcher_test

import (
	"log/slog"
	"net/http"
	"testing"

	chdriver "github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	goredis "github.com/redis/go-redis/v9"
	"go.uber.org/fx"

	"github.com/talgent-work/workbench/internal/business/dispatcher"
	"github.com/talgent-work/workbench/internal/pkg/connectrpc"
	pkgnats "github.com/talgent-work/workbench/internal/pkg/nats"
	"github.com/talgent-work/workbench/internal/testsupport/connecttest"
)

// The module assembles from what cmd/dispatcher's runtime modules provide.
func TestModuleAssembles(t *testing.T) {
	err := fx.ValidateApp(
		fx.NopLogger,
		fx.Supply(slog.Default(), http.DefaultClient, dispatcher.AgentFeedbackConfig{}, dispatcher.NativeExecutionConfig{}, dispatcher.OwnershipConfig{}, dispatcher.InstanceID("replica"), dispatcher.GRPCAddr("127.0.0.1:8083")),
		fx.Provide(func() connectrpc.Server { return connecttest.NewServer() }),
		fx.Provide(func() *goredis.Client { return nil }, func() chdriver.Conn { return nil }, func() *pkgnats.LazyConn { return nil }),
		dispatcher.Module,
	)
	if err != nil {
		t.Fatal(err)
	}
}
