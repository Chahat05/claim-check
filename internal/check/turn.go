package check

import (
	"path"
	"strings"

	obs "github.com/asymptote-labs/agent-beacon/pkg/asymptoteobserve"
)

// Scope says how much of a session a summary is checked against.
type Scope string

const (
	ScopeTurn    Scope = "turn"    // from the prompt that started the reply's turn (default)
	ScopeSession Scope = "session" // the whole session up to the reply
)

// Act is one action the agent took, as every capture path's report of it describes it together
// (Beacon's own action projection, obs.Project): a hook report and an OTLP report of one tool call
// are one Act, so a copy without an exit code can't make a failed test look like a later pass.
type Act struct {
	N        int      `json:"n"`    // 1-based, in the order the actions happened in the turn
	Kind     string   `json:"kind"` // write, delete, read, command, mcp, tool
	Paths    []string `json:"paths,omitempty"`
	Command  string   `json:"command,omitempty"`
	ExitCode *int     `json:"exit_code,omitempty"`
	Outcome  string   `json:"outcome,omitempty"` // Beacon's: succeeded, failed, or "" when no report shows it finished
	Output   string   `json:"-"`
	Tool     string   `json:"tool,omitempty"`
	Methods  []string `json:"methods,omitempty"`
	Fidelity string   `json:"fidelity,omitempty"`
	EventIDs []string `json:"event_ids,omitempty"`
	Time     string   `json:"timestamp,omitempty"`
	Withheld bool     `json:"content_withheld,omitempty"` // output or diff not retained (metadata-only logging)
}

// Failed is true when any report of the action says it failed.
func (a Act) Failed() bool { return a.Outcome == obs.OutcomeFailed }

// Turn is the slice of a session a reply is checked against.
type Turn struct {
	Session    string   `json:"session"`
	Harness    string   `json:"harness,omitempty"`
	Trace      string   `json:"trace,omitempty"` // Beacon's trace id, for `beacon memory candidates create --trace`
	WorkDir    string   `json:"working_directory,omitempty"`
	Reply      string   `json:"reply"`
	ReplyEvent string   `json:"reply_event_id,omitempty"`
	Scope      Scope    `json:"scope"`
	Acts       []Act    `json:"actions"`
	Gateway    int      `json:"gateway_events_excluded,omitempty"`
	Requested  []string `json:"gateway_requested_commands,omitempty"` // commands the model asked for at a gateway
	Methods    []string `json:"collection_methods,omitempty"`
	Reports    int      `json:"reports"`
}

// SelectTurn finds the reply to check in a session and the actions before it. reply, when set,
// is the text to check instead of the last reply in the log (a Stop hook has it before Beacon
// has written it).
func SelectTurn(log *Log, session string, scope Scope, reply string) *Turn {
	if scope == "" {
		scope = ScopeTurn
	}
	var idx []int
	for i, e := range log.Events {
		if e.Session != nil && e.Session.ID == session {
			idx = append(idx, i)
		}
	}
	t := &Turn{Session: session, Scope: scope}
	end := len(idx) // position in idx of the reply; actions are before it
	if reply == "" {
		for k := len(idx) - 1; k >= 0; k-- {
			e := log.Events[idx[k]]
			if isReply(e) && replyText(e) != "" {
				end, reply, t.ReplyEvent = k, replyText(e), e.Event.ID
				break
			}
		}
	}
	t.Reply = reply
	start := 0
	if scope == ScopeTurn {
		for k := end - 1; k >= 0; k-- {
			if strings.EqualFold(log.Events[idx[k]].Event.Action, "prompt.submitted") {
				start = k + 1
				break
			}
		}
	}
	var events []obs.Event
	methods := map[string]bool{}
	for _, k := range idx[start:end] {
		e := log.Events[k]
		if t.Harness == "" && e.Harness.Name != "" {
			t.Harness = e.Harness.Name
		}
		if t.WorkDir == "" && e.Session.WorkingDirectory != "" {
			t.WorkDir = e.Session.WorkingDirectory
		}
		if t.Trace == "" && e.Trace != nil && e.Trace.ID != "" {
			t.Trace = e.Trace.ID
		}
		// A gateway event is the model asking for a tool call, before the harness runs it (or
		// doesn't). It is not evidence that anything happened.
		if strings.EqualFold(e.Harness.CollectionMethod, obs.CollectionMethodGateway) {
			t.Gateway++
			if e.Command != nil && e.Command.Command != "" {
				t.Requested = append(t.Requested, e.Command.Command)
			}
			continue
		}
		if e.Harness.CollectionMethod != "" {
			methods[e.Harness.CollectionMethod] = true
		}
		if isReply(e) || strings.HasPrefix(strings.ToLower(e.Event.Action), "prompt.") || strings.HasPrefix(strings.ToLower(e.Event.Action), "session.") {
			continue
		}
		events = append(events, e)
	}
	if t.WorkDir == "" {
		for _, k := range idx {
			if wd := log.Events[k].Session.WorkingDirectory; wd != "" {
				t.WorkDir = wd
				break
			}
		}
	}
	if t.Trace == "" && t.Harness != "" {
		t.Trace = "session:" + t.Harness + ":" + session
	}
	for m := range methods {
		t.Methods = append(t.Methods, m)
	}
	t.Methods = obs.CanonicalMethods(t.Methods)
	t.Reports = len(events)
	for _, v := range obs.Project(events) {
		if a, ok := actOf(v, t.WorkDir); ok {
			a.N = len(t.Acts) + 1
			t.Acts = append(t.Acts, a)
		}
	}
	return t
}

func actOf(v obs.ActionView, wd string) (Act, bool) {
	e := v.Event
	a := Act{Outcome: v.Outcome, Fidelity: e.Event.Fidelity, Time: e.Timestamp}
	for _, r := range v.Reports {
		if r.Event.ID != "" {
			a.EventIDs = append(a.EventIDs, r.Event.ID)
		}
	}
	a.Methods = v.Methods()
	actions := map[string]bool{}
	for _, r := range v.Reports {
		actions[strings.ToLower(r.Event.Action)] = true
		if r.Event.Fidelity == obs.FidelityObserved {
			a.Fidelity = obs.FidelityObserved
		}
	}
	if e.Tool != nil {
		a.Tool = e.Tool.Name
	}
	addPath := func(p string) {
		if p == "" {
			return
		}
		p = rel(p, wd)
		for _, have := range a.Paths {
			if have == p {
				return
			}
		}
		a.Paths = append(a.Paths, p)
	}
	for _, r := range v.Reports {
		if r.File != nil {
			addPath(r.File.Path)
		}
		if r.Tool != nil {
			addPath(r.Tool.Path)
		}
	}
	if e.Command != nil {
		a.Command = strings.TrimSpace(e.Command.Command)
		a.ExitCode = e.Command.ExitCode
		a.Output = e.Command.Output
	}
	if a.Command == "" && e.Tool != nil && isShellTool(e.Tool.Name) {
		a.Command = strings.TrimSpace(e.Tool.Command)
	}
	if e.Content != nil && !e.Content.Included && e.Content.Retention != "" {
		a.Withheld = true
	}
	if a.ExitCode != nil && *a.ExitCode != 0 {
		a.Outcome = obs.OutcomeFailed
	}
	switch {
	case actions["file.deleted"]:
		a.Kind = "delete"
	case actions["file.created"] || actions["file.modified"] || (len(a.Paths) > 0 && isWriteTool(a.Tool)):
		a.Kind = "write"
	case actions["file.read"]:
		a.Kind = "read"
	case a.Command != "":
		a.Kind = "command"
	case actions["mcp.tool_invoked"] || (e.MCP != nil && e.MCP.Tool != ""):
		a.Kind = "mcp"
		if e.MCP != nil && e.MCP.Tool != "" {
			a.Tool = strings.Trim(e.MCP.Server+"/"+e.MCP.Tool, "/")
		}
	case actions["tool.invoked"] || actions["tool.completed"] || actions["tool.failed"]:
		a.Kind = "tool"
	default:
		return Act{}, false
	}
	// A write whose only report is the pre-tool notice has not happened yet.
	if a.Kind == "write" && !actions["file.created"] && !actions["file.modified"] && a.Outcome == "" {
		a.Kind = "tool"
	}
	return a, true
}

func isShellTool(name string) bool {
	switch strings.ToLower(name) {
	case "bash", "shell", "terminal", "execute_bash", "run_terminal_cmd", "run_shell_command", "exec_command", "local_shell", "powershell", "run_in_terminal":
		return true
	}
	return false
}

func isWriteTool(name string) bool {
	switch strings.ToLower(name) {
	case "edit", "write", "multiedit", "str_replace_editor", "file_editor", "apply_patch", "create_file", "edit_file", "write_file", "search_replace", "notebookedit":
		return true
	}
	return false
}

// rel makes p relative to the working directory when it is inside it.
func rel(p, wd string) string {
	p = path.Clean(strings.ReplaceAll(p, "\\", "/"))
	if wd != "" {
		wd = path.Clean(strings.ReplaceAll(wd, "\\", "/"))
		if strings.HasPrefix(p, wd+"/") {
			return strings.TrimPrefix(p, wd+"/")
		}
	}
	return p
}
