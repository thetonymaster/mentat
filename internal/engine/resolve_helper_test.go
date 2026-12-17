package engine

import (
	"testing"

	"github.com/thetonymaster/mentat/internal/config"
)

// mustResolve resolves cfg the way every production caller does, failing the test if
// config.Resolve rejects it.
func mustResolve(t testing.TB, cfg config.Config) config.Resolved {
	t.Helper()
	r, err := config.Resolve(cfg)
	if err != nil {
		t.Fatalf("resolve test config: %v", err)
	}
	return r
}

// noSettle asks for a zero settle window. Without it a shell or http target gets a window
// of seconds, and a test that drives one through the real correlator waits it out or hits
// its poll timeout instead of the failure it means to provoke.
var noSettle = config.Completeness{SettleRaw: "0s"}
