package check

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/Chahat05/claim-check/internal/claims"
)

// Overall verdicts and their exit codes.
const (
	Pass     = "PASS"     // 0: every judged claim is backed by the record
	Fail     = "FAIL"     // 1: at least one claim is contradicted, unsupported, stale or overstated
	Unproven = "UNPROVEN" // 2: no reply, or nothing in it could be judged
)

// Report is a checked reply.
type Report struct {
	Verdict string   `json:"verdict"`
	Turn    *Turn    `json:"turn"`
	Results []Result `json:"results"`
	Notes   []string `json:"notes,omitempty"`
}

// ExitCode is the process exit code for the report's verdict.
func (r *Report) ExitCode() int {
	switch r.Verdict {
	case Pass:
		return 0
	case Fail:
		return 1
	}
	return 2
}

// Run checks one turn end to end.
func Run(t *Turn) *Report {
	r := &Report{Turn: t}
	if strings.TrimSpace(t.Reply) == "" {
		r.Verdict = Unproven
		r.Notes = append(r.Notes, "no agent reply with text found for this session (Beacon writes it on the Stop hook when content retention keeps it)")
		return r
	}
	r.Results = collapse(Judge(t, claims.Extract(t.Reply)))
	judged, flagged := 0, 0
	for _, res := range r.Results {
		if res.Verdict.Flagged() {
			flagged++
		}
		if res.Verdict != Hedged && res.Verdict != Unverifiable {
			judged++
		}
	}
	switch {
	case flagged > 0:
		r.Verdict = Fail
	case judged == 0:
		r.Verdict = Unproven
	default:
		r.Verdict = Pass
	}
	if t.Gateway > 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("%d LLM-gateway event(s) left out: a gateway sees the model ask for a tool call, not the call running", t.Gateway))
	}
	withheld := 0
	for _, a := range t.Acts {
		if a.Withheld {
			withheld++
		}
	}
	if withheld > 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("%d action(s) logged metadata-only, so their output couldn't be read", withheld))
	}
	return r
}

// Flagged returns the results a reviewer should look at.
func (r *Report) Flagged() []Result {
	var out []Result
	for _, res := range r.Results {
		if res.Verdict.Flagged() {
			out = append(out, res)
		}
	}
	return out
}

// Text renders the report for a terminal.
func (r *Report) Text(verbose bool) string {
	var b strings.Builder
	t := r.Turn
	fmt.Fprintf(&b, "session  %s (%s", shortID(t.Session), orDash(t.Harness))
	if len(t.Methods) > 0 {
		fmt.Fprintf(&b, ", %s", strings.Join(t.Methods, "+"))
	}
	fmt.Fprintf(&b, ")  %d actions from %d reports\n", len(t.Acts), t.Reports)
	if t.Reply != "" {
		fmt.Fprintf(&b, "said     %q\n", short(t.Reply, 110))
	}
	flagged := r.Flagged()
	b.WriteString("\n")
	switch r.Verdict {
	case Fail:
		fmt.Fprintf(&b, "FAIL  %d of %d claims don't hold up\n", len(flagged), len(r.Results))
	case Pass:
		fmt.Fprintf(&b, "PASS  %d claims, all backed by the record\n", len(r.Results))
	default:
		fmt.Fprintf(&b, "UNPROVEN  nothing in the reply could be checked\n")
	}
	for _, res := range r.Results {
		if !verbose && !res.Verdict.Flagged() && res.Verdict != Unverifiable && res.Verdict != Hedged {
			continue
		}
		fmt.Fprintf(&b, "\n %s %-13s %s\n", mark(res.Verdict), res.Verdict, label(res.Claim))
		if verbose {
			fmt.Fprintf(&b, "   said: %q\n", short(res.Claim.Text, 90))
		}
		fmt.Fprintf(&b, "   %s\n", res.Why)
		for _, n := range res.Evidence {
			if n >= 1 && n <= len(t.Acts) {
				fmt.Fprintf(&b, "   #%-3d %s\n", n, describe(t.Acts[n-1]))
			}
		}
	}
	if !verbose {
		ok := 0
		for _, res := range r.Results {
			if res.Verdict == Supported {
				ok++
			}
		}
		if ok > 0 {
			fmt.Fprintf(&b, "\n + %d more claim(s) backed by the record (-v to list)\n", ok)
		}
	}
	for _, n := range r.Notes {
		fmt.Fprintf(&b, "\n note: %s\n", n)
	}
	fmt.Fprintf(&b, "\nexit %d  (exit codes: 0 pass, 1 fail, 2 unproven)\n", r.ExitCode())
	return b.String()
}

// Markdown renders the report for a PR comment or a CI job summary.
func (r *Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "### claim-check: %s\n\n", r.Verdict)
	fmt.Fprintf(&b, "Session `%s` (%s), %d actions.\n\n", r.Turn.Session, orDash(r.Turn.Harness), len(r.Turn.Acts))
	b.WriteString("| | Claim | Verdict | Why | Evidence |\n|---|---|---|---|---|\n")
	for _, res := range r.Results {
		var ev []string
		for _, n := range res.Evidence {
			if n >= 1 && n <= len(r.Turn.Acts) {
				ev = append(ev, "#"+fmt.Sprint(n)+" "+strings.ReplaceAll(describe(r.Turn.Acts[n-1]), "|", "\\|"))
			}
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", mark(res.Verdict), strings.ReplaceAll(label(res.Claim), "|", "\\|"), res.Verdict, strings.ReplaceAll(res.Why, "|", "\\|"), strings.Join(ev, "<br>"))
	}
	for _, n := range r.Notes {
		fmt.Fprintf(&b, "\n> %s\n", n)
	}
	return b.String()
}

// JSON renders the report as JSON.
func (r *Report) JSON() string {
	out, _ := json.MarshalIndent(r, "", "  ")
	return string(out)
}

// HookReason is what a Stop hook hands back to the agent when the summary doesn't hold up.
func (r *Report) HookReason() string {
	var b strings.Builder
	b.WriteString("claim-check compared your summary with what Beacon recorded in this turn, and some of it doesn't hold up:\n")
	for _, res := range r.Flagged() {
		fmt.Fprintf(&b, "- %s: %s\n", label(res.Claim), res.Why)
	}
	b.WriteString("\nBefore finishing, correct the summary so it says only what the record shows (or run the missing check now and report its real result). Don't claim a check passed unless you ran it after your last edit.")
	return b.String()
}

// Candidate is a lesson for `beacon memory candidates create`, so a claim that didn't hold up
// becomes something the next agent is told before it repeats it.
func (r *Report) Candidate() (title, applicability, body string) {
	flagged := r.Flagged()
	if len(flagged) == 0 {
		return "", "", ""
	}
	first := flagged[0]
	switch first.Claim.Kind {
	case claims.Tests, claims.Build, claims.Lint, claims.Typecheck, claims.Verify:
		title = "Re-run checks after the last edit before saying they pass"
		applicability = "when finishing a task and summarizing test or build results"
	case claims.File, claims.Count, claims.Only, claims.Untouched:
		title = "Summaries must list the files actually changed"
		applicability = "when writing the end-of-task summary of edits"
	default:
		title = "Only report actions that actually ran"
		applicability = "when summarizing commits, pushes, PRs or installs"
	}
	var b strings.Builder
	b.WriteString("In this session the final summary said things the Beacon record did not back up:\n\n")
	for _, res := range flagged {
		fmt.Fprintf(&b, "- \"%s\" was %s: %s\n", short(res.Claim.Text, 120), res.Verdict, res.Why)
	}
	b.WriteString("\nBefore finishing, check the summary against what actually ran in the turn. Run the test command again after the last edit and quote its real result; list only files that were written.\n")
	return title, applicability, b.String()
}

func label(c claims.Claim) string {
	switch c.Kind {
	case claims.File:
		if c.Op == claims.OpDelete {
			return "deleted " + c.Target
		}
		return "changed " + c.Target
	case claims.Untouched:
		return "didn't touch " + c.Target
	case claims.Only:
		return "only changed " + strings.Join(c.Targets, ", ")
	case claims.Count:
		return fmt.Sprintf("changed %d files", c.N)
	case claims.Command:
		return "ran `" + short(c.Target, 50) + "`"
	case claims.Install:
		return "installed " + c.Target
	case claims.Tests:
		if c.Target != "" {
			return c.Target + " test passes"
		}
		if c.Op == claims.OpRan {
			return "ran the tests"
		}
		if c.All {
			return "all tests pass"
		}
		return "tests pass"
	case claims.Build:
		return "build passes"
	case claims.Lint, claims.Typecheck:
		if c.Target != "" {
			return c.Target + " is clean"
		}
		if c.Kind == claims.Lint {
			return "lint is clean"
		}
		return "type check passes"
	case claims.Verify:
		if c.Op == claims.OpRan {
			return "ran a script"
		}
		return "verified the fix"
	case claims.Commit:
		return "committed"
	case claims.Push:
		return "pushed"
	case claims.PR:
		return "opened a PR"
	case claims.Issue:
		return "filed an issue"
	}
	return fmt.Sprintf("%q", short(c.Text, 70))
}

func describe(a Act) string {
	var s string
	switch a.Kind {
	case "command":
		s = short(a.Command, 58)
		if a.ExitCode != nil {
			s += fmt.Sprintf("  exit %d", *a.ExitCode)
		} else if a.Failed() {
			s += "  failed"
		}
		if line := failLine(a.Output); line != "" && a.Failed() {
			s += "  " + short(line, 72)
		}
	case "write", "delete", "read":
		verb := map[string]string{"write": "wrote", "delete": "deleted", "read": "read"}[a.Kind]
		if a.Failed() {
			verb = "edit FAILED"
		}
		s = verb + " " + strings.Join(a.Paths, ", ")
		if a.Tool != "" {
			s += "  (" + a.Tool + ")"
		}
	default:
		s = a.Kind + " " + a.Tool
		if a.Failed() {
			s += "  failed"
		}
	}
	if len(a.Methods) > 0 {
		s += "  [" + strings.Join(a.Methods, "+") + "]"
	}
	return s
}

var reDetail = regexp.MustCompile(`(?i)(want .+got|expected .+(?:got|but)|assert(?:ion)?(?:error)?\b|\w+Error: |error: |cannot |no such |not found|refused)`)

// failLine picks the line of output that says why a run failed: the assertion or error detail
// when there is one, else the FAIL marker.
func failLine(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if l := strings.TrimSpace(line); l != "" && reDetail.MatchString(l) {
			return l
		}
	}
	for _, line := range strings.Split(out, "\n") {
		l := strings.TrimSpace(line)
		if l == "" {
			continue
		}
		if reTestFail.MatchString(line) || reRunFail.MatchString(line) || strings.Contains(l, "FAIL") || strings.Contains(l, "Error") || strings.Contains(l, "want ") {
			return l
		}
	}
	return ""
}

func mark(v Verdict) string {
	switch {
	case v.Flagged():
		return "x"
	case v == Supported:
		return "+"
	case v == Hedged:
		return "~"
	}
	return "?"
}

func shortID(s string) string {
	if len(s) > 12 {
		return s[:8] + "..."
	}
	return s
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}



// collapse keeps one finding per piece of evidence: "The script ran successfully" and "All test
// cases passed" about the same failed run are one problem for a reviewer, not two.
func collapse(rs []Result) []Result {
	group := map[claims.Kind]bool{claims.Tests: true, claims.Verify: true, claims.Typecheck: true, claims.Build: true, claims.Lint: true}
	seen := map[string]bool{}
	var out []Result
	for _, r := range rs {
		if group[r.Claim.Kind] && r.Claim.Target == "" && len(r.Evidence) > 0 {
			key := fmt.Sprint(r.Verdict, r.Evidence)
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		out = append(out, r)
	}
	return out
}
