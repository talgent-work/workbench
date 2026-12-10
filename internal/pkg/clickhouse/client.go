// Package clickhouse owns shared ClickHouse connection initialization.
package clickhouse

import (
	"context"
	"strings"
	"sync"

	clickhousego "github.com/ClickHouse/clickhouse-go/v2"
	chdriver "github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/samber/oops"
	"go.uber.org/fx"
)

type Config struct {
	DSN string `json:"dsn" toml:"dsn" yaml:"dsn"`
}

// Validate requires a DSN the driver can parse, so a malformed one stops the
// process at start rather than at the first read of a lazy connection.
func (c Config) Validate() error {
	if strings.TrimSpace(c.DSN) == "" {
		return oops.New("clickhouse: dsn is required")
	}
	if _, err := clickhousego.ParseDSN(c.DSN); err != nil {
		return oops.Wrapf(err, "clickhouse: invalid dsn")
	}
	return nil
}

func NewConn(lc fx.Lifecycle, cfg Config) (chdriver.Conn, error) {
	conn, err := open(cfg)
	if err != nil {
		return nil, err
	}
	lc.Append(fx.Hook{OnStop: func(context.Context) error {
		return oops.Wrap(conn.Close())
	}})
	return conn, nil
}

type LazyConn struct {
	mu   sync.Mutex
	cfg  Config
	conn chdriver.Conn
}

func NewLazyConn(lc fx.Lifecycle, cfg Config) *LazyConn {
	client := &LazyConn{cfg: cfg}
	lc.Append(fx.Hook{OnStop: func(context.Context) error { return client.Close() }})
	return client
}

func (c *LazyConn) Conn(ctx context.Context) (chdriver.Conn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.conn != nil {
		if err := c.conn.Ping(ctx); err == nil {
			return c.conn, nil
		}
		_ = c.conn.Close()
		c.conn = nil
	}

	conn, err := open(c.cfg)
	if err != nil {
		return nil, err
	}
	c.conn = conn
	return conn, nil
}

func (c *LazyConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn != nil {
		err := c.conn.Close()
		c.conn = nil
		return err
	}
	return nil
}

func open(cfg Config) (chdriver.Conn, error) {
	opts, err := clickhousego.ParseDSN(cfg.DSN)
	if err != nil {
		return nil, oops.Wrap(err)
	}
	conn, err := clickhousego.Open(opts)
	if err != nil {
		return nil, oops.Wrap(err)
	}
	return conn, nil
}

// Module provides the process's ClickHouse connection, opened at start, before
// any business module that reads through it, so it closes after them.
var Module = fx.Module("internal.pkg.clickhouse",
	fx.Provide(NewConn),
	fx.Invoke(func(chdriver.Conn) {}),
)

// LazyModule provides the process's ClickHouse connection dialled on first
// use, so the process starts while ClickHouse is unavailable.
var LazyModule = fx.Module("internal.pkg.clickhouse.lazy",
	fx.Provide(NewLazyConn),
	fx.Invoke(func(*LazyConn) {}),
)
