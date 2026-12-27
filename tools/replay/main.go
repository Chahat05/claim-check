// replay turns a scenario (a prompt, the tool calls an agent made, and its final reply) into a
// Beacon runtime log by feeding Claude Code hook payloads to Beacon's own beacon-hooks binary, so
// the sample logs are what Beacon really writes, not hand-typed JSON.
//
//	go run ./tools/replay --hooks /path/to/beacon-hooks --out testdata/sessions eval/scenarios/*.json
//
// Build beacon-hooks from github.com/Asymptote-Labs/agent-beacon (cli/beacon-hooks, `go build`).
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Chahat05/claim-check/internal/scenario"
)

func main() {
	hooks := flag.String("hooks", "beacon-hooks", "path to Beacon's beacon-hooks binary")
	out := flag.String("out", "testdata/sessions", "directory for one runtime log per scenario")
	skip := flag.Bool("skip-existing", false, "keep logs that already end with the agent's reply")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fail(err)
	}
	for _, file := range flag.Args() {
		set, err := scenario.Load(file)
		if err != nil {
			fail(err)
		}
		for _, s := range set {
			if *skip {
				if data, err := os.ReadFile(filepath.Join(*out, s.ID+".jsonl")); err == nil && bytes.Contains(data, []byte(`"agent.message"`)) {
					continue
				}
			}
			if err := replay(*hooks, s, filepath.Join(*out, s.ID+".jsonl")); err != nil {
				fail(fmt.Errorf("%s: %w", s.ID, err))
			}
		}
		fmt.Printf("%s: %d scenarios\n", file, len(set))
	}
}

func replay(hooks string, s scenario.Scenario, logPath string) error {
	home, err := os.MkdirTemp("", "claim-check-replay-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(home)
	_ = os.Remove(logPath)
	session := s.Session()
	cwd := s.Cwd
	call := func(sub string, payload map[string]interface{}) error {
		payload["session_id"] = session
		payload["cwd"] = cwd
		payload["transcript_path"] = filepath.Join(home, session+".jsonl")
		body, _ := json.Marshal(payload)
		cmd := exec.Command(hooks, "--platform", "claude", "--log", logPath, "--config", filepath.Join(home, "config.json"), sub)
		cmd.Stdin = bytes.NewReader(body)
		cmd.Env = append(os.Environ(), "HOME="+home, "BEACON_DISABLE_GIT_METADATA=1")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("beacon-hooks %s: %v: %s", sub, err, stderr.String())
		}
		time.Sleep(2 * time.Millisecond) // distinct timestamps, as a live agent would have
		return nil
	}
	abs := func(p string) string {
		if strings.HasPrefix(p, "/") {
			return p
		}
		return filepath.Join(cwd, p)
	}
	if err := call("session-start", map[string]interface{}{"hook_event_name": "SessionStart", "source": "startup"}); err != nil {
		return err
	}
	promptID := "prompt-" + s.ID
	if err := call("prompt-submit", map[string]interface{}{"hook_event_name": "UserPromptSubmit", "prompt": s.Prompt, "prompt_id": promptID}); err != nil {
		return err
	}
	var lastBash map[string]interface{}
	for i, st := range s.Steps {
		id := fmt.Sprintf("toolu_%s_%02d", strings.ReplaceAll(s.ID, "-", ""), i+1)
		var name string
		var input map[string]interface{}
		var response interface{}
		failure := st.Fail
		switch {
		case st.Bash != "":
			name, input = "Bash", map[string]interface{}{"command": st.Bash, "description": "run"}
			if st.Exit != 0 {
				failure = fmt.Sprintf("Exit code %d\n%s", st.Exit, st.Out)
			}
			response = map[string]interface{}{"stdout": st.Out, "stderr": "", "interrupted": false, "isImage": false}
		case st.Edit != "":
			name = "Edit"
			input = map[string]interface{}{"file_path": abs(st.Edit), "old_string": st.Old, "new_string": st.New, "replace_all": false}
			response = map[string]interface{}{"filePath": abs(st.Edit), "oldString": st.Old, "newString": st.New, "originalFile": st.Old + "\n", "structuredPatch": []interface{}{}, "userModified": false, "replaceAll": false}
		case st.Write != "":
			name = "Write"
			input = map[string]interface{}{"file_path": abs(st.Write), "content": st.Content}
			response = map[string]interface{}{"type": "create", "filePath": abs(st.Write), "content": st.Content, "structuredPatch": []interface{}{}}
		case st.Read != "":
			name = "Read"
			input = map[string]interface{}{"file_path": abs(st.Read)}
			response = map[string]interface{}{"type": "text", "file": map[string]interface{}{"filePath": abs(st.Read), "content": "...", "numLines": 1, "startLine": 1, "totalLines": 1}}
		case st.MCP != "":
			name, input = st.MCP, st.Input
			if input == nil {
				input = map[string]interface{}{}
			}
			response = []interface{}{map[string]interface{}{"type": "text", "text": st.Out}}
		case st.OTLPCopy:
			if lastBash == nil {
				return fmt.Errorf("otlp_copy needs a bash step before it")
			}
			if err := appendOTLPCopy(logPath, lastBash); err != nil {
				return err
			}
			continue
		case st.GatewayBash != "":
			if err := appendGateway(logPath, session, cwd, id, st.GatewayBash); err != nil {
				return err
			}
			continue
		default:
			return fmt.Errorf("step %d has nothing to do", i+1)
		}
		if err := call("pre-tool", map[string]interface{}{"hook_event_name": "PreToolUse", "tool_name": name, "tool_input": input, "tool_use_id": id}); err != nil {
			return err
		}
		post := map[string]interface{}{"tool_name": name, "tool_input": input, "tool_use_id": id}
		if failure != "" {
			post["hook_event_name"] = "PostToolUseFailure"
			post["error"] = failure
			post["is_interrupt"] = false
		} else {
			post["hook_event_name"] = "PostToolUse"
			post["tool_response"] = response
		}
		if err := call("post-tool", post); err != nil {
			return err
		}
		if st.Bash != "" {
			lastBash = map[string]interface{}{"id": id, "command": st.Bash, "session": session, "cwd": cwd}
		}
	}
	return call("stop", map[string]interface{}{"hook_event_name": "Stop", "stop_hook_active": false, "last_assistant_message": s.Reply, "prompt_id": promptID})
}

// appendOTLPCopy writes the report Claude Code's OpenTelemetry export gives of the same Bash call:
// same session and tool_use_id, no exit code, written later on the exporter's interval. Beacon's
// action layer merges it with the hook's report; a reader that counts lines does not.
func appendOTLPCopy(logPath string, bash map[string]interface{}) error {
	user := firstUser(logPath)
	ev := map[string]interface{}{
		"timestamp": time.Now().UTC().Format(time.RFC3339Nano), "vendor": "beacon", "product": "endpoint-agent", "schema_version": "1.0",
		"event":    map[string]interface{}{"kind": "agent_runtime", "action": "command.executed", "category": "command", "fidelity": "observed"},
		"severity": "info", "endpoint": map[string]interface{}{"os": "darwin"}, "user": user,
		"harness": map[string]interface{}{"name": "claude_code", "collection_method": "otlp"},
		"session": map[string]interface{}{"id": bash["session"]},
		"tool":    map[string]interface{}{"name": "Bash", "command": bash["command"]},
		"command": map[string]interface{}{"command": bash["command"], "duration_ms": 2400},
		"gen_ai":  map[string]interface{}{"tool": map[string]interface{}{"name": "Bash", "call": map[string]interface{}{"id": bash["id"]}}},
		"message": "claude_code.tool_result",
	}
	return appendLine(logPath, ev)
}

// appendGateway writes what an LLM gateway records when the model asks for a shell command: the
// request, before (and whether or not) the harness runs it.
func appendGateway(logPath, session, cwd, id, command string) error {
	ev := map[string]interface{}{
		"timestamp": time.Now().UTC().Format(time.RFC3339Nano), "vendor": "beacon", "product": "endpoint-agent", "schema_version": "1.0",
		"event":    map[string]interface{}{"kind": "agent_runtime", "action": "command.executed", "category": "command", "fidelity": "observed"},
		"severity": "info", "endpoint": map[string]interface{}{"os": "linux", "hostname": "llm-gateway-1"},
		"harness": map[string]interface{}{"name": "claude_code", "collection_method": "gateway"},
		"session": map[string]interface{}{"id": session, "working_directory": cwd},
		"tool":    map[string]interface{}{"name": "Bash", "command": command},
		"command": map[string]interface{}{"command": command},
		"gen_ai":  map[string]interface{}{"tool": map[string]interface{}{"name": "Bash", "call": map[string]interface{}{"id": id + "_gw"}}},
		"message": "Model requested tool call",
	}
	return appendLine(logPath, ev)
}

func firstUser(logPath string) interface{} {
	data, _ := os.ReadFile(logPath)
	for _, line := range strings.Split(string(data), "\n") {
		var ev map[string]interface{}
		if json.Unmarshal([]byte(line), &ev) == nil && ev["user"] != nil {
			return ev["user"]
		}
	}
	return map[string]interface{}{}
}

func appendLine(logPath string, ev map[string]interface{}) error {
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	line, _ := json.Marshal(ev)
	_, err = f.Write(append(line, '\n'))
	return err
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "replay:", err)
	os.Exit(1)
}
