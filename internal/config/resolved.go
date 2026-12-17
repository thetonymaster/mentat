package config

import (
	"errors"
	"maps"
	"slices"
)

// errNotResolved reports the zero Resolved. Go lets any package write Resolved{}, so the
// type alone cannot rule it out.
var errNotResolved = errors.New("config: not resolved: this config.Resolved is a zero value; obtain one from config.Resolve")

// Resolved is a Config that Resolve accepted: every default is applied and every rule
// checked. Composition takes this type instead of Config, so a config that skipped Resolve
// cannot reach the engine, where an unset timeout, kill grace or settle window would
// silently disarm the mechanism it configures.
//
// It is immutable. Resolve copies its input in, and Config copies it out.
type Resolved struct {
	cfg *Config // nil only in the zero value
}

// Config returns the resolved settings as a copy the caller may change freely. It fails on
// a zero Resolved rather than returning an empty Config, which would pass for a real one.
func (r Resolved) Config() (Config, error) {
	if r.cfg == nil {
		return Config{}, errNotResolved
	}
	return Clone(*r.cfg), nil
}

// Clone returns a copy of c that shares no map or slice with it. Assigning a Config copies
// only the map and slice headers, so both sides would still write to the same contents.
// The compiled extract pattern is copied too: Policy exposes it, and its Longest method
// changes how it matches.
//
// It must copy every map and slice reachable from Config;
// TestCloneSharesNothingMutable fails when a new one is missed.
func Clone(c Config) Config {
	c.Targets = maps.Clone(c.Targets)
	for name, t := range c.Targets {
		t.Command = slices.Clone(t.Command)
		t.HTTP.Headers = maps.Clone(t.HTTP.Headers)
		if t.Extract.compiled != nil {
			re := *t.Extract.compiled
			t.Extract.compiled = &re
		}
		c.Targets[name] = t
	}
	c.Pricing = maps.Clone(c.Pricing)
	return c
}
