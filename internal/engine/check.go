package engine

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/thetonymaster/mentat/internal/config"
	"github.com/thetonymaster/mentat/internal/judge"
	"github.com/thetonymaster/mentat/internal/registry"
)

// ConfigDefect is one reason composing an engine from a config would fail.
type ConfigDefect struct {
	Err error
	// Option names the facade option that can register the missing name, or is empty
	// when no registration would fix the defect.
	Option string
}

// CheckConfig reports every defect that BuildCorrelator, BuildStore and Build would
// refuse in a resolved config, judged against the BUILT-IN seams only. It is for callers
// that cannot compose an engine but must not certify a config that composition rejects.
//
// It shares the registrations and the checks with those functions, so a new built-in is
// visible to both. It performs no I/O: it creates the built-in drivers, which are inert
// until run, and looks stores and judges up by name without calling their factories.
//
// Two things composition also does are left out. Expectation files are read by
// expectations.Load, which the caller runs itself. The file store's directory is not
// read, so a missing directory or a broken fixture is found only when a store is built.
func CheckConfig(resolved config.Resolved) []ConfigDefect {
	cfg, err := resolved.Config()
	if err != nil {
		return []ConfigDefect{{Err: fmt.Errorf("engine: %w", err)}}
	}

	reg := registry.New()
	registerBuiltinDrivers(reg, slog.New(slog.DiscardHandler))
	registerBuiltinStores(reg)
	judge.RegisterBuiltins(reg)

	var defects []ConfigDefect
	_, pollErrs := resolvePoll(cfg)
	for _, err := range pollErrs {
		defects = append(defects, ConfigDefect{Err: err})
	}
	if _, err := lookupStore(reg, cfg.Store); err != nil {
		defects = append(defects, ConfigDefect{
			Err:    fmt.Errorf("%w (registered: %s)", err, strings.Join(reg.Stores(), ", ")),
			Option: "WithStore",
		})
	}
	if _, err := lookupJudge(reg, cfg.Judge.Backend); err != nil {
		defects = append(defects, ConfigDefect{
			Err:    fmt.Errorf("%w (registered: %s)", err, strings.Join(reg.Judges(), ", ")),
			Option: "WithJudge",
		})
	}
	for _, err := range adapterErrors(reg, cfg.Targets) {
		defects = append(defects, ConfigDefect{Err: err, Option: "WithDriver"})
	}
	return defects
}
