// Package redis owns shared Redis client initialization.
package redis

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	goredis "github.com/redis/go-redis/v9"
	"github.com/samber/oops"
	"go.uber.org/fx"
)

type Config struct {
	Addr     string `json:"addr" toml:"addr" yaml:"addr"`
	Password string `json:"password" toml:"password" yaml:"password"`
	DB       int    `json:"db" toml:"db" yaml:"db"`
}

// Validate requires the server address: an empty one would make the client
// dial its library default instead of the configured server. The password may
// be empty, for a server without authentication.
func (c Config) Validate() error {
	if strings.TrimSpace(c.Addr) == "" {
		return oops.New("redis: addr is required")
	}
	if c.DB < 0 {
		return oops.New("redis: db must not be negative")
	}
	return nil
}

func (c *Config) UnmarshalJSON(data []byte) error {
	var raw struct {
		Addr     string          `json:"addr"`
		Password string          `json:"password"`
		DB       json.RawMessage `json:"db"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return oops.Wrap(err)
	}

	db, err := parseDB(raw.DB)
	if err != nil {
		return err
	}
	*c = Config{
		Addr:     raw.Addr,
		Password: raw.Password,
		DB:       db,
	}
	return nil
}

// NewClient constructs a Redis client and binds shutdown to the fx lifecycle.
func NewClient(lc fx.Lifecycle, cfg Config) *goredis.Client {
	client := goredis.NewClient(&goredis.Options{
		Addr:     cfg.Addr,
		Password: cfg.Password,
		DB:       cfg.DB,
	})
	lc.Append(fx.Hook{OnStop: func(context.Context) error {
		return oops.Wrap(client.Close())
	}})
	return client
}

func parseDB(data json.RawMessage) (int, error) {
	if len(data) == 0 || string(data) == "null" {
		return 0, nil
	}

	var db int
	if err := json.Unmarshal(data, &db); err == nil {
		return db, nil
	}

	var dbString string
	if err := json.Unmarshal(data, &dbString); err != nil {
		return 0, oops.Wrap(err)
	}
	if dbString == "" {
		return 0, nil
	}
	db, err := strconv.Atoi(dbString)
	if err != nil {
		return 0, oops.Wrap(err)
	}
	return db, nil
}

// Module provides the process's Redis client and opens it with the
// process, before any business module that uses it, so it closes after them.
var Module = fx.Module("internal.pkg.redis",
	fx.Provide(NewClient),
	fx.Invoke(func(*goredis.Client) {}),
)
