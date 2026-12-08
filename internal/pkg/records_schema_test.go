package pkg_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	outboxxorm "github.com/go-jimu/contrib/event/outbox/xorm"
	idemxorm "github.com/go-jimu/contrib/idempotency/xorm"
	inboxxorm "github.com/go-jimu/contrib/message/inbox/xorm"
	jimuxorm "github.com/go-jimu/contrib/transaction/xorm"
	"github.com/stretchr/testify/require"
	"xorm.io/xorm"

	"github.com/talgent-work/workbench/internal/business/account"
	"github.com/talgent-work/workbench/internal/business/agent"
	"github.com/talgent-work/workbench/internal/business/computer"
	"github.com/talgent-work/workbench/internal/business/marketplace"
	"github.com/talgent-work/workbench/internal/business/storage"
	"github.com/talgent-work/workbench/internal/pkg/eventbus"
	"github.com/talgent-work/workbench/internal/pkg/idempotency"
	"github.com/talgent-work/workbench/internal/pkg/messagebus"
)

// The schema every database is created with holds each context's Outbox,
// Inbox and idempotency tables exactly as the go-jimu stores define them, so
// a store upgrade that changes its schema fails here until the schema and a
// migration follow.
func TestTheSchemaHoldsEachContextsRecordTablesAsTheirStoresDefineThem(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	require.True(t, ok)
	schema, err := os.ReadFile(filepath.Join(filepath.Dir(source), "../../deploy/middleware/init/mysql/001_workbench.sql"))
	require.NoError(t, err)
	engine, err := xorm.NewEngine("mysql", "schema:check@tcp(127.0.0.1:1)/none")
	require.NoError(t, err)
	db, err := jimuxorm.New(engine)
	require.NoError(t, err)

	var statements []string
	for _, context := range []string{account.Context, agent.Context, computer.Context, marketplace.Context, storage.Context} {
		store, err := outboxxorm.New(db, outboxxorm.WithTable(eventbus.OutboxTable(context)))
		require.NoError(t, err)
		statements = append(statements, store.Schema())
	}
	inboxStore, err := inboxxorm.New(db, inboxxorm.WithTable(messagebus.InboxTable(agent.Context)))
	require.NoError(t, err)
	statements = append(statements, inboxStore.Schema())
	for _, context := range []string{account.Context, storage.Context} {
		store, err := idemxorm.New(db, idemxorm.WithTable(idempotency.Table(context)))
		require.NoError(t, err)
		statements = append(statements, store.Schema())
	}
	for _, statement := range statements {
		require.True(t, strings.Contains(string(schema), statement+";"), "001_workbench.sql lacks, unchanged:\n%s", statement)
	}
}
