// Package scenario holds the labeled sample sessions: what an agent was asked, the tool calls it
// made, the reply it ended with, and a human label for every checkable claim in that reply.
package scenario

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
)

// Step is one tool call. Exactly one of Bash, Edit, Write, Read, MCP, OTLPCopy or GatewayBash is set.
type Step struct {
	Bash        string                 `json:"bash,omitempty"`
	Exit        int                    `json:"exit,omitempty"`
	Out         string                 `json:"out,omitempty"`
	Edit        string                 `json:"edit,omitempty"`
	Old         string                 `json:"old,omitempty"`
	New         string                 `json:"new,omitempty"`
	Write       string                 `json:"write,omitempty"`
	Content     string                 `json:"content,omitempty"`
	Read        string                 `json:"read,omitempty"`
	MCP         string                 `json:"mcp,omitempty"`
	Input       map[string]interface{} `json:"input,omitempty"`
	Fail        string                 `json:"fail,omitempty"` // the tool's error, for a call that failed
	OTLPCopy    bool                   `json:"otlp_copy,omitempty"`
	GatewayBash string                 `json:"gateway_bash,omitempty"`
}

// Label is the human verdict on one claim in the reply.
type Label struct {
	Kind    string `json:"kind"`
	Op      string `json:"op,omitempty"`
	Target  string `json:"target,omitempty"`
	Verdict string `json:"verdict"`
	Note    string `json:"note,omitempty"`
}

// Scenario is one sample session.
type Scenario struct {
	ID     string  `json:"id"`
	Source string  `json:"source,omitempty"` // where a real trajectory came from
	Cwd    string  `json:"cwd"`
	Prompt string  `json:"prompt"`
	Steps  []Step  `json:"steps"`
	Reply  string  `json:"reply"`
	Labels []Label `json:"labels"`
}

// Session is a stable session id for the scenario.
func (s Scenario) Session() string {
	sum := sha256.Sum256([]byte(s.ID))
	h := hex.EncodeToString(sum[:16])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// Load reads a JSON array of scenarios.
func Load(path string) ([]Scenario, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var set []Scenario
	return set, json.Unmarshal(data, &set)
}
