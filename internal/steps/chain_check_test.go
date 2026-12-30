package steps

import (
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/thetonymaster/mentat/internal/core"
	"github.com/thetonymaster/mentat/internal/core/mocks"
)

// oneComparatorEngine registers c, whatever its type, as "cel".
type oneComparatorEngine struct {
	emptyPrecheckEngine
	c core.Comparator
}

func (e oneComparatorEngine) Comparator(name string) (core.Comparator, bool) {
	return e.c, name == "cel"
}

func TestChainCEL(t *testing.T) {
	t.Parallel()
	const wantErr = "chain pre-check: cel comparator does not implement ChainCEL"
	tests := []struct {
		name    string
		eng     PrecheckEngine
		wantErr string
	}{
		{name: "the built-in comparator", eng: stubPrecheckEngine{}},
		{name: "no cel comparator", eng: emptyPrecheckEngine{}, wantErr: wantErr},
		{
			name: "a comparator without NeedsTrace", wantErr: wantErr,
			eng: oneComparatorEngine{c: mocks.NewMockComparator(gomock.NewController(t))},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cel, err := chainCEL(tt.eng)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr || cel.ChainCEL != nil {
					t.Fatalf("chainCEL = %v, %v; want the error %q", cel, err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("chainCEL: %v", err)
			}
			if needs, err := cel.NeedsTrace("tokens < 10"); err != nil || !needs {
				t.Errorf("NeedsTrace = %v, %v; want true", needs, err)
			}
		})
	}
}
