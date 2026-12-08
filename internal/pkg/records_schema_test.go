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

// The schema every database is created with holds each context's Outbox
// and Inbox tables exactly as the go-jimu stores define them, so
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
	for _, statement := range statements {
		require.True(t, strings.Contains(string(schema), statement+";"), "001_workbench.sql lacks, unchanged:\n%s", statement)
	}
}

// Each context's records are created by the migration of its own database
// only, exactly as its stores define them: a database holds no other
// context's record tables.
func TestEachDatabasesMigrationCreatesOnlyItsContextsRecordTables(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	require.True(t, ok)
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

	for file, statements := range map[string][]string{
		"20261208-context-records-account.sql":   {outboxOf(account.Context)},
		"20261208-context-records-agent.sql":     {outboxOf(agent.Context), inbox.Schema()},
		"20261208-context-records-workbench.sql": {outboxOf(computer.Context), outboxOf(marketplace.Context), outboxOf(storage.Context)},
	} {
		migration, err := os.ReadFile(filepath.Join(filepath.Dir(source), "../../deploy/middleware/migrations", file))
		require.NoError(t, err)
		for _, statement := range statements {
			require.Contains(t, string(migration), statement+";", "%s lacks, unchanged:\n%s", file, statement)
		}
		require.Equal(t, len(statements), strings.Count(string(migration), "CREATE TABLE"), "%s creates only its database's tables", file)
	}
}
