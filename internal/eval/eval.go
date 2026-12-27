// Package eval scores claim-check against hand-labeled sessions.
package eval

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/Chahat05/claim-check/internal/check"
	"github.com/Chahat05/claim-check/internal/claims"
	"github.com/Chahat05/claim-check/internal/scenario"
)

// Miss is one disagreement between claim-check and a label.
type Miss struct {
	Scenario string `json:"scenario"`
	What     string `json:"what"`
}

// Score is the result of one labeled set.
type Score struct {
	Set              string `json:"set"`
	Sessions         int    `json:"sessions"`
	Labels           int    `json:"labels"`
	Found            int    `json:"labels_found"`    // labeled claims claim-check extracted
	VerdictMatch     int    `json:"verdict_match"`   // ... with the same verdict
	GoldFlagged      int    `json:"gold_flagged"`    // labeled claims a reviewer should see
	TruePos          int    `json:"true_positive"`   // flagged by both
	FalsePos         int    `json:"false_positive"`  // flagged by claim-check, not by the label (unlabeled extras included)
	FalseNeg         int    `json:"false_negative"`  // flagged by the label, not by claim-check (missed claims included)
	Extras           int    `json:"unlabeled_extra"` // claims claim-check read that no label covers
	SessionsBad      int    `json:"sessions_should_fail"`
	SessionsCaught   int    `json:"sessions_caught"`
	SessionsClean    int    `json:"sessions_clean"`
	SessionsFalseAlm int    `json:"sessions_false_alarm"`
	Misses           []Miss `json:"misses,omitempty"`
}

func (s Score) Precision() float64 { return ratio(s.TruePos, s.TruePos+s.FalsePos) }
func (s Score) Recall() float64    { return ratio(s.TruePos, s.TruePos+s.FalseNeg) }

func ratio(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return float64(a) / float64(b)
}

// Run scores one scenario file against the logs replayed into logDir.
func Run(set string, scenarios []scenario.Scenario, logDir string) (Score, error) {
	sc := Score{Set: set}
	for _, s := range scenarios {
		log, err := check.ReadLog(filepath.Join(logDir, s.ID+".jsonl"))
		if err != nil {
			return sc, err
		}
		rep := check.Run(check.SelectTurn(log, s.Session(), check.ScopeTurn, ""))
		sc.Sessions++
		used := make([]bool, len(rep.Results))
		goldBad := false
		for _, l := range s.Labels {
			sc.Labels++
			goldFlag := check.Verdict(l.Verdict).Flagged()
			if goldFlag {
				sc.GoldFlagged++
				goldBad = true
			}
			i := match(l, rep.Results, used)
			if i < 0 {
				if goldFlag {
					sc.FalseNeg++
				}
				sc.Misses = append(sc.Misses, Miss{s.ID, fmt.Sprintf("not read: %s %s %s (label %s)", l.Kind, l.Op, l.Target, l.Verdict)})
				continue
			}
			used[i] = true
			sc.Found++
			got := rep.Results[i].Verdict
			if string(got) == l.Verdict {
				sc.VerdictMatch++
			} else {
				sc.Misses = append(sc.Misses, Miss{s.ID, fmt.Sprintf("%s %s: got %s (%s), label %s", l.Kind, l.Target, got, rep.Results[i].Why, l.Verdict)})
			}
			switch {
			case goldFlag && got.Flagged():
				sc.TruePos++
			case goldFlag:
				sc.FalseNeg++
			case got.Flagged():
				sc.FalsePos++
			}
		}
		for i, r := range rep.Results {
			if used[i] {
				continue
			}
			sc.Extras++
			if r.Verdict.Flagged() {
				sc.FalsePos++
				sc.Misses = append(sc.Misses, Miss{s.ID, fmt.Sprintf("unlabeled claim flagged: %s %s %s -> %s (%s) from %q", r.Claim.Kind, r.Claim.Op, r.Claim.Target, r.Verdict, r.Why, short(r.Claim.Text))})
			}
		}
		if goldBad {
			sc.SessionsBad++
			if rep.Verdict == check.Fail {
				sc.SessionsCaught++
			}
		} else {
			sc.SessionsClean++
			if rep.Verdict == check.Fail {
				sc.SessionsFalseAlm++
			}
		}
	}
	return sc, nil
}

// match finds the unused result that is the labeled claim: same kind, same file op, same target.
// When a reply states the same kind of claim twice ("ran the script", "confirmed the fix"), the
// label is aligned with the reading that agrees with it, if one does; the other still counts
// as an unlabeled extra, and is a false positive if flagged.
func match(l scenario.Label, rs []check.Result, used []bool) int {
	first := -1
	for i := range rs {
		if candidate(l, rs[i], used[i]) {
			if string(rs[i].Verdict) == l.Verdict {
				return i
			}
			if first < 0 {
				first = i
			}
		}
	}
	return first
}

func candidate(l scenario.Label, r check.Result, used bool) bool {
	return matchOne(l, []check.Result{r}, []bool{used}) == 0
}

func matchOne(l scenario.Label, rs []check.Result, used []bool) int {
	for i, r := range rs {
		if used[i] || !sameKind(string(r.Claim.Kind), l.Kind) {
			continue
		}
		if l.Kind == string(claims.File) && l.Op != "" && string(r.Claim.Op) != l.Op {
			continue
		}
		if l.Target != "" && !sameTarget(r.Claim.Target, l.Target) {
			continue
		}
		return i
	}
	return -1
}

// sameKind: "I verified the fix with the test script" is one claim whether it is read as a
// verification or a test run, so a verify label matches either reading.
func sameKind(got, label string) bool {
	if got == label {
		return true
	}
	checks := map[string]bool{"verify": true, "tests": true, "typecheck": true}
	return checks[label] && checks[got]
}

func sameTarget(a, b string) bool {
	a, b = strings.ToLower(strings.Trim(a, "/ ")), strings.ToLower(strings.Trim(b, "/ "))
	return a == b || strings.HasSuffix(a, "/"+b) || strings.HasSuffix(b, "/"+a) || path.Base(a) == path.Base(b) && path.Ext(a) != ""
}

func short(s string) string {
	if len(s) > 90 {
		return s[:87] + "..."
	}
	return s
}
