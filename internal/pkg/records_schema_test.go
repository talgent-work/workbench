package pkg_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	outboxxorm "github.com/go-jimu/contrib/event/outbox/xorm"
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
	"github.com/talgent-work/workbench/internal/pkg/messagebus"
)

// Each database's schema and its records patch create exactly the records
// of the contexts that use that database, as the go-jimu stores define them,
// so a store upgrade that changes its schema fails here until the schema and
// a patch follow, and a database holds no other context's record tables.
func TestEachDatabaseHoldsOnlyItsContextsRecordTablesAsTheirStoresDefineThem(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	require.True(t, ok)
	migrations := filepath.Join(filepath.Dir(source), "../../migrations")
	engine, err := xorm.NewEngine("mysql", "schema:check@tcp(127.0.0.1:1)/none")
	require.NoError(t, err)
	db, err := jimuxorm.New(engine)
	require.NoError(t, err)
	outboxOf := func(context string) string {
		store, err := outboxxorm.New(db, outboxxorm.WithTable(eventbus.OutboxTable(context)))
		require.NoError(t, err)
		return store.Schema()
	}
	inbox, err := inboxxorm.New(db, inboxxorm.WithTable(messagebus.InboxTable(agent.Context)))
	require.NoError(t, err)

	for database, statements := range map[string][]string{
		"mysql-account":   {outboxOf(account.Context)},
		"mysql-agent":     {outboxOf(agent.Context), inbox.Schema()},
		"mysql-workbench": {outboxOf(computer.Context), outboxOf(marketplace.Context), outboxOf(storage.Context)},
	} {
		schema, err := os.ReadFile(filepath.Join(migrations, database, "schema.sql"))
		require.NoError(t, err)
		patch, err := os.ReadFile(filepath.Join(migrations, database, "patches", "20261208-context-records.sql"))
		require.NoError(t, err)
		for _, statement := range statements {
			require.Contains(t, string(schema), statement+";", "%s/schema.sql lacks, unchanged:\n%s", database, statement)
			require.Contains(t, string(patch), statement+";", "%s's records patch lacks, unchanged:\n%s", database, statement)
		}
		require.Equal(t, len(statements), strings.Count(string(schema), "_records` ("), "%s/schema.sql creates only its contexts' records", database)
		require.Equal(t, len(statements), strings.Count(string(patch), "CREATE TABLE"), "%s's records patch creates only its contexts' records", database)
	}
}
