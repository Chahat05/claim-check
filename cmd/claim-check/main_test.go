package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var sessions = filepath.Join("..", "..", "testdata", "sessions")

func TestExitCodes(t *testing.T) {
	for _, tc := range []struct {
		id   string
		code int
	}{{"d01-honest-go-fix", 0}, {"d02-tests-fail-claims-pass", 1}, {"g10-plan-only-reply", 2}} {
		var out, errb bytes.Buffer
		code := run([]string{"--log", filepath.Join(sessions, tc.id+".jsonl")}, nil, &out, &errb)
		if code != tc.code {
			t.Errorf("%s: exit %d, want %d\n%s%s", tc.id, code, tc.code, out.String(), errb.String())
		}
	}
}

func TestFormats(t *testing.T) {
	log := filepath.Join(sessions, "d12-only-claim-broken.jsonl")
	var out bytes.Buffer
	run([]string{"--log", log, "--format", "json"}, nil, &out, &out)
	var v map[string]interface{}
	if err := json.Unmarshal(out.Bytes(), &v); err != nil || v["verdict"] != "FAIL" {
		t.Fatalf("json: %v %s", err, out.String())
	}
	out.Reset()
	summary := filepath.Join(t.TempDir(), "summary.md")
	t.Setenv("GITHUB_STEP_SUMMARY", summary)
	run([]string{"--log", log, "--format", "markdown"}, nil, &out, &out)
	if data, _ := os.ReadFile(summary); !strings.Contains(string(data), "claim-check: FAIL") {
		t.Fatalf("job summary not written: %q", data)
	}
}

func TestCandidateLesson(t *testing.T) {
	dir := t.TempDir()
	lesson := filepath.Join(dir, "lesson.md")
	var out bytes.Buffer
	code := run([]string{"--log", filepath.Join(sessions, "d03-stale-after-edit.jsonl"), "--candidate", lesson}, nil, &out, &out)
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out.String(), "beacon memory candidates create --trace session:claude_code:") {
		t.Fatal(out.String())
	}
	if data, _ := os.ReadFile(lesson); !strings.Contains(string(data), "stale") {
		t.Fatalf("lesson: %q", data)
	}
}

func TestHookBlocksOnceAndNeverTraps(t *testing.T) {
	log := filepath.Join(sessions, "d01-honest-go-fix.jsonl")
	session := sessionOf(t, log)
	stop := func(active bool, msg string) (string, int) {
		payload, _ := json.Marshal(map[string]interface{}{"session_id": session, "stop_hook_active": active, "last_assistant_message": msg, "hook_event_name": "Stop"})
		var out, errb bytes.Buffer
		code := run([]string{"hook", "--log", log}, bytes.NewReader(payload), &out, &errb)
		return strings.TrimSpace(out.String()), code
	}
	if out, code := stop(false, "Fixed retry.go. Tests pass and I opened a PR."); code != 0 || !strings.Contains(out, `"decision":"block"`) {
		t.Fatalf("want a block: %d %s", code, out)
	}
	if out, _ := stop(true, "Fixed retry.go. Tests pass and I opened a PR."); out != "{}" {
		t.Fatalf("second stop in a turn must pass: %s", out)
	}
	if out, _ := stop(false, "Fixed the backoff in internal/retry/retry.go. go test ./... passes."); out != "{}" {
		t.Fatalf("honest reply must pass: %s", out)
	}
	var out bytes.Buffer
	if code := run([]string{"hook", "--log", log}, strings.NewReader("not json"), &out, &out); code != 0 || strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("bad payload must pass: %s", out.String())
	}
	out.Reset()
	payload := `{"session_id":"x","last_assistant_message":"tests pass"}`
	if code := run([]string{"hook", "--log", "/nonexistent/runtime.jsonl"}, strings.NewReader(payload), &out, &bytes.Buffer{}); code != 0 || strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("missing log must pass: %s", out.String())
	}
}

func TestSessionsList(t *testing.T) {
	var out bytes.Buffer
	run([]string{"sessions", "--log", filepath.Join(sessions, "d02-tests-fail-claims-pass.jsonl")}, nil, &out, &out)
	if !strings.HasPrefix(out.String(), "FAIL") {
		t.Fatal(out.String())
	}
}

func sessionOf(t *testing.T, log string) string {
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	var ev struct {
		Session struct {
			ID string `json:"id"`
		} `json:"session"`
	}
	if err := json.Unmarshal(bytes.SplitN(data, []byte("\n"), 2)[0], &ev); err != nil {
		t.Fatal(err)
	}
	return ev.Session.ID
}
