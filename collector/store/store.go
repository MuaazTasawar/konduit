// Package store is the ClickHouse persistence layer.
package store

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/MuaazTasawar/konduit/collector/config"
)

type Store struct{ conn driver.Conn }

// Open connects to ClickHouse, waiting up to the context deadline for it to
// come up, and creates the database if it does not exist.
func Open(ctx context.Context, cfg config.ClickHouse) (*Store, error) {
	admin, err := dial(cfg, "default")
	if err != nil {
		return nil, err
	}
	defer admin.Close()

	for {
		err = admin.Ping(ctx)
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("clickhouse not reachable at %s:%s: %w", cfg.Host, cfg.Port, err)
		case <-time.After(time.Second):
		}
	}
	// The name is restricted to an identifier by config.Load.
	if err := admin.Exec(ctx, "CREATE DATABASE IF NOT EXISTS "+cfg.Database); err != nil {
		return nil, fmt.Errorf("create database: %w", err)
	}

	conn, err := dial(cfg, cfg.Database)
	if err != nil {
		return nil, err
	}
	return &Store{conn: conn}, nil
}

func dial(cfg config.ClickHouse, database string) (driver.Conn, error) {
	opts := &clickhouse.Options{
		Addr: []string{net.JoinHostPort(cfg.Host, cfg.Port)},
		Auth: clickhouse.Auth{
			Database: database,
			Username: cfg.User,
			Password: cfg.Password,
		},
		Protocol:        clickhouse.HTTP,
		DialTimeout:     5 * time.Second,
		ReadTimeout:     30 * time.Second,
		MaxOpenConns:    10,
		MaxIdleConns:    5,
		ConnMaxLifetime: time.Hour,
	}
	if cfg.Secure {
		opts.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	conn, err := clickhouse.Open(opts)
	if err != nil {
		return nil, fmt.Errorf("open clickhouse: %w", err)
	}
	return conn, nil
}

func (s *Store) Ping(ctx context.Context) error { return s.conn.Ping(ctx) }

func (s *Store) Close() error { return s.conn.Close() }
