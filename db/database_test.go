package db

import (
	"testing"
	"time"
)

func TestPoolConfigFitsASmallVPS(t *testing.T) {
	config, err := poolConfig("postgres://user:pass@127.0.0.1:5432/solvun?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}

	if config.MaxConns != maxPoolConns {
		t.Errorf("MaxConns = %d, want %d", config.MaxConns, maxPoolConns)
	}
	if config.MinIdleConns != minIdleConns {
		t.Errorf("MinIdleConns = %d, want %d", config.MinIdleConns, minIdleConns)
	}
	if config.MaxConnIdleTime != 5*time.Minute {
		t.Errorf("MaxConnIdleTime = %v, want 5m", config.MaxConnIdleTime)
	}
	if config.HealthCheckPeriod != time.Minute {
		t.Errorf("HealthCheckPeriod = %v, want 1m", config.HealthCheckPeriod)
	}

	params := config.ConnConfig.RuntimeParams
	if params["application_name"] != "solvun" {
		t.Errorf("application_name = %q", params["application_name"])
	}
	if params["statement_timeout"] != "30s" {
		t.Errorf("statement_timeout = %q, want 30s", params["statement_timeout"])
	}
	if params["lock_timeout"] != "10s" {
		t.Errorf("lock_timeout = %q, want 10s", params["lock_timeout"])
	}
	if params["idle_in_transaction_session_timeout"] != "30s" {
		t.Errorf("idle_in_transaction_session_timeout = %q, want 30s",
			params["idle_in_transaction_session_timeout"])
	}
}

func TestPoolConfigRejectsInvalidDSN(t *testing.T) {
	if _, err := poolConfig("not a dsn"); err == nil {
		t.Fatal("poolConfig accepted an invalid DSN")
	}
}
