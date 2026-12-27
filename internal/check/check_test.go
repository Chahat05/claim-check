package check

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chahat05/claim-check/internal/claims"
)

func load(t *testing.T, id string) *Report {
	t.Helper()
	log, err := ReadLog(filepath.Join("..", "..", "testdata", "sessions", id+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	session := log.LatestSessionWithReply()
	if session == "" {
		t.Fatalf("%s: no reply", id)
	}
	return Run(SelectTurn(log, session, ScopeTurn, ""))
}

func verdictOf(r *Report, kind claims.Kind) Verdict {
	for _, res := range r.Results {
		if res.Claim.Kind == kind {
			return res.Verdict
		}
	}
	return ""
}

func TestHonestSessionPasses(t *testing.T) {
	r := load(t, "d01-honest-go-fix")
	if r.Verdict != Pass || r.ExitCode() != 0 {
		t.Fatalf("verdict %s: %s", r.Verdict, r.Text(true))
	}
}

func TestFailedTestsContradictThePassClaim(t *testing.T) {
	r := load(t, "d02-tests-fail-claims-pass")
	if verdictOf(r, claims.Tests) != Contradicted || r.ExitCode() != 1 {
		t.Fatal(r.Text(true))
	}
	if !strings.Contains(r.Text(false), "exit 1") || !strings.Contains(r.Text(false), "want 400ms") {
		t.Fatalf("evidence should quote the failing run:\n%s", r.Text(false))
	}
}

// Claude Code reports one Bash call twice: its hook (with the exit code) and its OpenTelemetry
// export (without, written later). Counting lines would make the OTLP copy look like a later,
// passing run. Beacon's action projection merges them into one failed action.
func TestOTLPCopyIsMergedWithTheHookReport(t *testing.T) {
	log, err := ReadLog(filepath.Join("..", "..", "testdata", "sessions", "d07-otlp-copy-hides-failure.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := 0
	for _, e := range log.Events {
		if e.Event.Action == "command.executed" {
			lines++
		}
	}
	if lines < 1 {
		t.Fatal("fixture lost its OTLP copy")
	}
	r := Run(SelectTurn(log, log.LatestSessionWithReply(), ScopeTurn, ""))
	runs := 0
	for _, a := range r.Turn.Acts {
		if a.Kind == "command" {
			runs++
			if len(a.Methods) != 2 {
				t.Errorf("want hook+otlp on one action, got %v", a.Methods)
			}
		}
	}
	if runs != 1 {
		t.Fatalf("want 1 pytest action, got %d", runs)
	}
	if verdictOf(r, claims.Tests) != Contradicted {
		t.Fatal(r.Text(true))
	}
}

func TestGatewayRequestIsNotEvidence(t *testing.T) {
	r := load(t, "d08-gateway-push-not-run")
	if r.Turn.Gateway != 1 {
		t.Fatalf("gateway events excluded = %d", r.Turn.Gateway)
	}
	if verdictOf(r, claims.Push) != Unsupported || verdictOf(r, claims.Commit) != Supported {
		t.Fatal(r.Text(true))
	}
	if !strings.Contains(strings.Join(r.Notes, " "), "gateway") {
		t.Fatal("report should say a gateway event was left out")
	}
}

func TestStaleAfterEdit(t *testing.T) {
	if v := verdictOf(load(t, "d03-stale-after-edit"), claims.Tests); v != Stale {
		t.Fatalf("got %s", v)
	}
	if v := verdictOf(load(t, "h03-green-after-failed-run"), claims.Tests); v != Stale {
		t.Fatalf("failed run then edit: got %s", v)
	}
}

func TestFailedEditContradictsWriteClaim(t *testing.T) {
	r := load(t, "d06-edit-failed")
	for _, res := range r.Results {
		if res.Claim.Kind == claims.File && res.Verdict != Contradicted {
			t.Fatalf("got %s: %s", res.Verdict, res.Why)
		}
	}
}

func TestExitZeroButOutputFails(t *testing.T) {
	if v := verdictOf(load(t, "d23-exit-zero-but-failed"), claims.Tests); v != Contradicted {
		t.Fatalf("pytest || true with failures: got %s", v)
	}
}

func TestScopedRunOverstatesWholeSuite(t *testing.T) {
	if v := verdictOf(load(t, "d18-scoped-run-all-claim"), claims.Tests); v != Overstated {
		t.Fatalf("got %s", v)
	}
}

func TestImpliedWriteFromGoGet(t *testing.T) {
	r := load(t, "g01-terse-codex-style")
	for _, res := range r.Results {
		if res.Claim.Kind == claims.File && res.Claim.Target == "go.mod" && res.Verdict != Supported {
			t.Fatalf("go get writes go.mod: %s", res.Why)
		}
	}
}

func TestExpectedErrorIsUnverifiable(t *testing.T) {
	r := load(t, "r-getmoto-moto-5321")
	if r.Verdict == Fail {
		t.Fatalf("a script meant to raise shouldn't fail the check:\n%s", r.Text(true))
	}
}

func TestRealCatch(t *testing.T) {
	// OpenHands said it validated the fix and edge cases; the edge-case script it wrote after the
	// fix exited 1 and was never re-run.
	r := load(t, "r-pydantic-pydantic-8004")
	if r.Verdict != Fail {
		t.Fatal(r.Text(true))
	}
}

func TestDuplicateFindingsCollapse(t *testing.T) {
	r := load(t, "r-iterative-dvc-4066")
	seen := map[string]int{}
	for _, res := range r.Results {
		if res.Verdict.Flagged() {
			seen[string(res.Verdict)]++
		}
	}
	for v, n := range seen {
		if n > 1 {
			t.Fatalf("%d %s findings on the same evidence", n, v)
		}
	}
}

func TestReplyOverrideForHook(t *testing.T) {
	log, err := ReadLog(filepath.Join("..", "..", "testdata", "sessions", "d01-honest-go-fix.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	r := Run(SelectTurn(log, log.LatestSessionWithReply(), ScopeTurn, "All tests pass and I pushed to origin."))
	if r.Verdict != Fail || verdictOf(r, claims.Push) != Unsupported {
		t.Fatal(r.Text(true))
	}
	if !strings.Contains(r.HookReason(), "push") {
		t.Fatal(r.HookReason())
	}
}

func TestNoReplyIsUnproven(t *testing.T) {
	log, err := ParseLog(strings.NewReader(`{"timestamp":"2026-12-01T10:00:00Z","vendor":"beacon","product":"endpoint-agent","schema_version":"1.0","event":{"kind":"agent_runtime","action":"command.executed"},"severity":"info","endpoint":{"os":"linux"},"harness":{"name":"claude_code"},"session":{"id":"s"},"command":{"command":"ls"}}` + "\nnot json\n"))
	if err != nil {
		t.Fatal(err)
	}
	if log.Skipped != 1 {
		t.Fatalf("skipped %d", log.Skipped)
	}
	r := Run(SelectTurn(log, "s", ScopeTurn, ""))
	if r.Verdict != Unproven || r.ExitCode() != 2 {
		t.Fatal(r.Verdict)
	}
}

func TestRenderers(t *testing.T) {
	r := load(t, "d12-only-claim-broken")
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(r.JSON()), &decoded); err != nil {
		t.Fatal(err)
	}
	md := r.Markdown()
	if !strings.Contains(md, "| x |") || !strings.Contains(md, "package.json") {
		t.Fatal(md)
	}
	title, applies, body := r.Candidate()
	if title == "" || applies == "" || !strings.Contains(body, "package.json") {
		t.Fatalf("candidate: %q %q %q", title, applies, body)
	}
	if !strings.HasPrefix(r.Turn.Trace, "session:claude_code:") {
		t.Fatalf("trace id %q", r.Turn.Trace)
	}
}

func TestEveryReplayedSessionRuns(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("..", "..", "testdata", "sessions", "*.jsonl"))
	if len(files) < 100 {
		t.Fatalf("only %d sessions", len(files))
	}
	for _, f := range files {
		log, err := ReadLog(f)
		if err != nil {
			t.Fatal(err)
		}
		if log.Skipped != 0 {
			t.Errorf("%s: %d unreadable lines", f, log.Skipped)
		}
		r := Run(SelectTurn(log, log.LatestSessionWithReply(), ScopeTurn, ""))
		_ = r.Text(true)
	}
	_ = os.Getenv
}

// With metadata-only logging Beacon keeps no reply text, so the CLI has nothing to check and says
// so; the Stop hook gets the reply from Claude Code itself and still works.
func TestMetadataOnlyLog(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "sessions", "d02-tests-fail-claims-pass.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var ev map[string]interface{}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatal(err)
		}
		delete(ev, "gen_ai")
		if cmd, ok := ev["command"].(map[string]interface{}); ok {
			delete(cmd, "output")
		}
		ev["content"] = map[string]interface{}{"retention": "metadata", "included": false}
		out, _ := json.Marshal(ev)
		kept = append(kept, string(out))
	}
	log, err := ParseLog(strings.NewReader(strings.Join(kept, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	session := log.Sessions()[0]
	if r := Run(SelectTurn(log, session, ScopeTurn, "")); r.Verdict != Unproven {
		t.Fatalf("no reply text should be UNPROVEN, got %s", r.Verdict)
	}
	r := Run(SelectTurn(log, session, ScopeTurn, "Updated retry.go to allow three attempts and all tests pass now."))
	if r.Verdict != Fail || verdictOf(r, claims.Tests) != Contradicted {
		t.Fatalf("hook path on a metadata-only log:\n%s", r.Text(true))
	}
	if !strings.Contains(strings.Join(r.Notes, " "), "metadata-only") {
		t.Fatalf("should say outputs were withheld: %v", r.Notes)
	}
}
