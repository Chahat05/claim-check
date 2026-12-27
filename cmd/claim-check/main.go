// claim-check compares what a coding agent says it did (its final reply) with what Beacon
// recorded it doing, and flags the claims the record doesn't back up.
//
//	claim-check [--log runtime.jsonl] [--session ID] [--scope turn|session] [--format text|json|markdown] [-v]
//	claim-check hook [--log runtime.jsonl]     # Claude Code Stop hook: reads the Stop payload on stdin
//	claim-check sessions [--log runtime.jsonl] # list sessions with a reply
//
// Exit codes: 0 pass, 1 fail, 2 unproven (no reply, or nothing in it could be checked), 3 error.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Chahat05/claim-check/internal/check"
)

var version = "0.1.0"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "hook":
			return runHook(args[1:], stdin, stdout, stderr)
		case "sessions":
			return runSessions(args[1:], stdout, stderr)
		case "version", "--version":
			fmt.Fprintln(stdout, "claim-check", version)
			return 0
		}
	}
	fs := flag.NewFlagSet("claim-check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	logPath := fs.String("log", "", "Beacon runtime log (default: ~/.beacon/endpoint/logs/runtime.jsonl; - for stdin)")
	session := fs.String("session", "", "session id (default: the newest session with a reply)")
	scope := fs.String("scope", "turn", "turn: actions since the reply's prompt; session: the whole session")
	format := fs.String("format", "text", "text, json or markdown")
	reply := fs.String("reply", "", "check this text instead of the logged reply")
	verbose := fs.Bool("v", false, "list supported claims too")
	candidate := fs.String("candidate", "", "on FAIL, write a Beacon memory lesson to this file and print the command that files it")
	if err := fs.Parse(args); err != nil {
		return 3
	}
	log, err := check.ReadLog(logPaths(*logPath)...)
	if err != nil {
		fmt.Fprintln(stderr, "claim-check:", err)
		return 3
	}
	id := *session
	if id == "" {
		id = log.LatestSessionWithReply()
	}
	if id == "" {
		fmt.Fprintln(stderr, "claim-check: no session with an agent reply in the log")
		return 2
	}
	rep := check.Run(check.SelectTurn(log, id, check.Scope(*scope), *reply))
	switch *format {
	case "json":
		fmt.Fprintln(stdout, rep.JSON())
	case "markdown", "md":
		fmt.Fprint(stdout, rep.Markdown())
		if summary := os.Getenv("GITHUB_STEP_SUMMARY"); summary != "" {
			if f, err := os.OpenFile(summary, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644); err == nil {
				fmt.Fprint(f, rep.Markdown())
				f.Close()
			}
		}
	default:
		fmt.Fprint(stdout, rep.Text(*verbose))
	}
	if *candidate != "" && rep.Verdict == check.Fail {
		title, applies, body := rep.Candidate()
		if err := os.WriteFile(*candidate, []byte(body), 0o600); err != nil {
			fmt.Fprintln(stderr, "claim-check:", err)
			return 3
		}
		fmt.Fprintf(stdout, "\nlesson written to %s; file it for review with:\n  beacon memory candidates create --trace %s --kind gotcha --title %q --applicability %q --body-file %s\n",
			*candidate, rep.Turn.Trace, title, applies, *candidate)
	}
	return rep.ExitCode()
}

// runHook is a Claude Code Stop hook. It blocks the stop once per turn when the reply claims
// something the Beacon record doesn't show, and hands the agent the reason. Any error lets the
// stop through: a broken checker must never trap an agent.
func runHook(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	fs.SetOutput(stderr)
	logPath := fs.String("log", "", "Beacon runtime log")
	report := fs.Bool("report-only", false, "print the reason to stderr but never block")
	if err := fs.Parse(args); err != nil {
		return 0
	}
	var payload struct {
		SessionID      string `json:"session_id"`
		StopHookActive bool   `json:"stop_hook_active"`
		LastMessage    string `json:"last_assistant_message"`
	}
	data, err := io.ReadAll(stdin)
	if err != nil || json.Unmarshal(data, &payload) != nil || payload.SessionID == "" {
		fmt.Fprintln(stdout, "{}")
		return 0
	}
	if payload.StopHookActive {
		fmt.Fprintln(stdout, "{}") // already blocked once this turn; let it finish
		return 0
	}
	log, err := check.ReadLog(logPaths(*logPath)...)
	if err != nil {
		fmt.Fprintln(stderr, "claim-check hook:", err)
		fmt.Fprintln(stdout, "{}")
		return 0
	}
	rep := check.Run(check.SelectTurn(log, payload.SessionID, check.ScopeTurn, payload.LastMessage))
	if rep.Verdict != check.Fail {
		fmt.Fprintln(stdout, "{}")
		return 0
	}
	if *report {
		fmt.Fprintln(stderr, rep.HookReason())
		fmt.Fprintln(stdout, "{}")
		return 0
	}
	out, _ := json.Marshal(map[string]string{"decision": "block", "reason": rep.HookReason()})
	fmt.Fprintln(stdout, string(out))
	return 0
}

func runSessions(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sessions", flag.ContinueOnError)
	fs.SetOutput(stderr)
	logPath := fs.String("log", "", "Beacon runtime log")
	if err := fs.Parse(args); err != nil {
		return 3
	}
	log, err := check.ReadLog(logPaths(*logPath)...)
	if err != nil {
		fmt.Fprintln(stderr, "claim-check:", err)
		return 3
	}
	for _, id := range log.Sessions() {
		t := check.SelectTurn(log, id, check.ScopeSession, "")
		if t.Reply == "" {
			continue
		}
		rep := check.Run(t)
		fmt.Fprintf(stdout, "%-8s %-40s %-12s %s\n", rep.Verdict, id, t.Harness, strings.ReplaceAll(firstLine(t.Reply), "\t", " "))
	}
	return 0
}

func logPaths(p string) []string {
	if p != "" {
		return strings.Split(p, ",")
	}
	if env := os.Getenv("BEACON_RUNTIME_LOG"); env != "" {
		return []string{env}
	}
	home, _ := os.UserHomeDir()
	user := filepath.Join(home, ".beacon", "endpoint", "logs", "runtime.jsonl")
	if _, err := os.Stat(user); err == nil {
		return []string{user}
	}
	return []string{"/var/log/beacon-agent/runtime.jsonl"}
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 70 {
		s = s[:67] + "..."
	}
	return s
}
