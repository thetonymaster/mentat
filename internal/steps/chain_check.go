package steps

import "errors"

// ChainCEL is what the chain steps need from the cel comparator beyond Compare.
type ChainCEL interface {
	// NeedsTrace reports whether expr reads anything computed from the trace.
	NeedsTrace(expr string) (bool, error)
}

// celLookup is what chainCEL found. It is a concrete type because the lint gate (ireturn)
// does not allow a function to return a ChainCEL; use it as one.
type celLookup struct{ ChainCEL }

// chainCEL returns eng's cel comparator as a ChainCEL. The comparator is a built-in that
// cannot be replaced, so a failure here is a broken invariant, never a reason to skip.
func chainCEL(eng PrecheckEngine) (celLookup, error) {
	c, _ := eng.Comparator("cel")
	cel, ok := c.(ChainCEL)
	if !ok {
		return celLookup{}, errors.New("chain pre-check: cel comparator does not implement ChainCEL")
	}
	return celLookup{cel}, nil
}
