package eval

import (
	"path/filepath"
	"testing"

	"github.com/Chahat05/claim-check/internal/scenario"
)

// TestNoRegression pins the current numbers so a rule change that trades one set for another
// shows up. The held-out first-run numbers are in docs/ROUNDS.md; these are not those.
func TestNoRegression(t *testing.T) {
	limits := map[string]struct{ maxFP, minTP, maxFalseAlarm int }{
		"dev":      {0, 18, 0},
		"holdout":  {0, 7, 0},
		"holdout2": {0, 5, 0},
		"real":     {0, 0, 0},
		"real2":    {0, 5, 0},
		"real3":    {1, 1, 1},
		"real4":    {1, 2, 1},
	}
	for set, lim := range limits {
		sc, err := scenario.Load(filepath.Join("..", "..", "eval", "scenarios", set+".json"))
		if err != nil {
			t.Fatal(err)
		}
		s, err := Run(set, sc, filepath.Join("..", "..", "testdata", "sessions"))
		if err != nil {
			t.Fatal(err)
		}
		if s.FalsePos > lim.maxFP || s.TruePos < lim.minTP || s.SessionsFalseAlm > lim.maxFalseAlarm {
			t.Errorf("%s: TP %d FP %d false alarms %d (limits: TP>=%d FP<=%d alarms<=%d)", set, s.TruePos, s.FalsePos, s.SessionsFalseAlm, lim.minTP, lim.maxFP, lim.maxFalseAlarm)
			for _, m := range s.Misses {
				t.Log(m.Scenario, m.What)
			}
		}
	}
}
