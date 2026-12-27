package check

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	obs "github.com/asymptote-labs/agent-beacon/pkg/asymptoteobserve"
	"github.com/asymptote-labs/agent-beacon/pkg/asymptoteobserve/threatrules"
)

// Log is a Beacon runtime log read into events, in Beacon's own order (timestamp, then sequence,
// then position), which is not the order the lines were appended in.
type Log struct {
	Events  []obs.Event
	Skipped int // lines that were not Beacon events
}

// ReadLog reads one or more runtime.jsonl files (rotated archives included, in any order).
func ReadLog(paths ...string) (*Log, error) {
	log := &Log{}
	for _, path := range paths {
		var r io.Reader
		if path == "-" {
			r = os.Stdin
		} else {
			f, err := os.Open(path)
			if err != nil {
				return nil, err
			}
			defer f.Close()
			r = f
		}
		if err := log.read(r); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	threatrules.SortEvents(log.Events)
	return log, nil
}

// ParseLog reads events from r.
func ParseLog(r io.Reader) (*Log, error) {
	log := &Log{}
	if err := log.read(r); err != nil {
		return nil, err
	}
	threatrules.SortEvents(log.Events)
	return log, nil
}

func (l *Log) read(r io.Reader) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e obs.Event
		if err := json.Unmarshal([]byte(line), &e); err != nil || e.Event.Action == "" {
			l.Skipped++
			continue
		}
		l.Events = append(l.Events, e)
	}
	return sc.Err()
}

// Sessions lists session ids in the order their last event happened, newest last.
func (l *Log) Sessions() []string {
	last := map[string]int{}
	for i, e := range l.Events {
		if e.Session != nil && e.Session.ID != "" {
			last[e.Session.ID] = i
		}
	}
	ids := make([]string, 0, len(last))
	for id := range last {
		ids = append(ids, id)
	}
	sortBy(ids, func(a, b string) bool { return last[a] < last[b] })
	return ids
}

// LatestSessionWithReply is the newest session that has an agent reply in it.
func (l *Log) LatestSessionWithReply() string {
	for i := len(l.Events) - 1; i >= 0; i-- {
		e := l.Events[i]
		if isReply(e) && e.Session != nil && replyText(e) != "" {
			return e.Session.ID
		}
	}
	return ""
}

func isReply(e obs.Event) bool {
	switch strings.ToLower(e.Event.Action) {
	case "agent.message", "agent.response.completed", "assistant.message":
		return true
	}
	return false
}

func replyText(e obs.Event) string {
	return strings.TrimSpace(obs.RetainedOutputText(e.GenAI, obs.GenAIPartTypeText))
}

func sortBy(s []string, less func(a, b string) bool) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && less(s[j], s[j-1]); j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
