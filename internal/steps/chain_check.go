package steps

import "errors"

// ChainCEL is what the chain steps need from the cel comparator beyond Compare.
type ChainCEL interface {
	// NeedsTrace reports whether expr reads anything computed from the trace.
	NeedsTrace(expr string) (bool, error)
}

// chainCEL returns eng's cel comparator as a ChainCEL. The comparator is a built-in that
// cannot be replaced, so a failure here is a broken invariant, never a reason to skip.
func chainCEL(eng PrecheckEngine) (ChainCEL, error) {
	c, _ := eng.Comparator("cel")
	cel, ok := c.(ChainCEL)
	if !ok {
		return nil, errors.New("chain pre-check: cel comparator does not implement ChainCEL")
	}
	return cel, nil
}
