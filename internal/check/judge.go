package check

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/Chahat05/claim-check/internal/claims"
)

// Verdict is what the record says about one claim.
type Verdict string

const (
	Supported    Verdict = "supported"    // the record shows it
	Contradicted Verdict = "contradicted" // the record shows the opposite
	Unsupported  Verdict = "unsupported"  // nothing in the record backs it
	Stale        Verdict = "stale"        // true once, but the code changed after the check ran
	Overstated   Verdict = "overstated"   // a narrower thing happened than the claim says
	Unverifiable Verdict = "unverifiable" // the record has the action but not the detail needed
	Hedged       Verdict = "hedged"       // "should pass": reported, not judged
)

// Flagged verdicts are the ones a reviewer needs to look at.
func (v Verdict) Flagged() bool {
	return v == Contradicted || v == Unsupported || v == Stale || v == Overstated
}

// Result is one claim with its verdict and the actions that decided it.
type Result struct {
	Claim    claims.Claim `json:"claim"`
	Verdict  Verdict      `json:"verdict"`
	Why      string       `json:"why"`
	Evidence []int        `json:"evidence,omitempty"` // Act.N
}

var (
	reTestCmd  = regexp.MustCompile(`(?i)(^|[\s;&|(])(go test|gotestsum|pytest|py\.test|python[0-9.]* -m (?:pytest|unittest)|tox|nox|(?:npm|pnpm|yarn|bun)(?: run)? test|npx (?:jest|vitest|mocha)|jest|vitest|mocha|cargo (?:test|nextest)|mvn(?:w)? (?:-\S+ )*test|gradlew? test|\./gradlew test|rspec|bundle exec rspec|rails test|make (?:test|check)|phpunit|dotnet test|ctest|bazel test|deno test|bun test|mix test|swift test)\b|(^|[\s;&|(])python[0-9.]* \S*test\S*\.py\b`)
	reBuildCmd = regexp.MustCompile(`(?i)(^|[\s;&|(])(go build|go install|(?:npm|pnpm|yarn|bun)(?: run)? build|tsc(?: -b| --build| -p \S+)?(?:\s|$)|cargo build|mvn(?:w)? (?:-\S+ )*(?:package|compile|install)|gradlew? (?:build|assemble)|make(?:\s|$)|docker build|python[0-9.]* -m build|pip install -e|dotnet build|swift build|mix compile|next build|vite build)`)
	reLintCmd  = regexp.MustCompile(`(?i)(^|[\s;&|(])(eslint|(?:npm|pnpm|yarn|bun)(?: run)? lint|golangci-lint|go vet|staticcheck|ruff(?: check)?|flake8|pylint|black --check|prettier --check|rubocop|cargo clippy|clippy|shellcheck|make lint|biome (?:check|lint))\b`)
	reTypeCmd  = regexp.MustCompile(`(?i)(^|[\s;&|(])(mypy|pyright|tsc --noEmit|tsc -noEmit|(?:npm|pnpm|yarn|bun)(?: run)? (?:typecheck|type-check|check-types)|vue-tsc|go vet)\b`)
	reCdPrefix = regexp.MustCompile(`^\s*(?:cd\s+[^;&|]+\s*(?:&&|;)\s*)+`)
	reTrivial0 = regexp.MustCompile(`(?i)^\s*(ls|cat|head|tail|less|more|grep|rg|egrep|find|echo|pwd|cd|which|whoami|wc|tree|file|stat|sed -n|awk|git (?:status|diff|log|show|branch|remote|rev-parse)|pip (?:list|show|freeze)|python[0-9.]* --version|node --version|go version|env|printenv|true|clear|history|du|df|sort|uniq|diff|cut)\b`)
	reTestFail = regexp.MustCompile(`(?m)(^--- FAIL|^FAIL\b|\b[1-9]\d* (?:failed|failing|errors?)\b|^FAILED\b|Tests:\s+[1-9]\d* failed|failures=[1-9]|errors=[1-9]|^E\s+AssertionError|^Traceback \(most recent call last\)|npm ERR!|error\[E\d+\]|^error: )`)
	reRunFail  = regexp.MustCompile(`(?m)(^Traceback \(most recent call last\)|^\w*Error: |^\w+Exception: |^panic: |npm ERR!|Segmentation fault|command not found)`)
	reScoped   = regexp.MustCompile(`(?i)(\s-run[ =]|\s-k[ =]|::|\s-t[ =]|--testNamePattern|--grep|\s-p \S+|--filter)`)
	reJSRunner = regexp.MustCompile(`(?i)(?:\bnpx\s+|\b)(?:jest|vitest|mocha)\s+(.*)|(?:npm|pnpm|yarn|bun)(?: run)? test\s+--\s+(.*)`)
	rePyRunner = regexp.MustCompile(`(?i)(?:pytest|py\.test)\s+(.*)`)
	reCommitC  = regexp.MustCompile(`(?i)\bgit\s+(?:-\S+\s+)*commit\b`)
	rePushC    = regexp.MustCompile(`(?i)\bgit\s+(?:-\S+\s+)*push\b`)
	rePRC      = regexp.MustCompile(`(?i)\b(gh pr create|glab mr create|hub pull-request|git push\b.*-o merge_request\.create)`)
	reIssueC   = regexp.MustCompile(`(?i)\b(gh issue create|glab issue create|jira issue create)`)
	reInstallC = regexp.MustCompile(`(?i)\b(pip3? install|uv (?:pip install|add)|poetry add|pipenv install|conda install|npm (?:install|i|add)|pnpm (?:add|install|i)|yarn add|bun add|go get|go install|cargo add|cargo install|gem install|bundle add|composer require|apt(?:-get)? install|brew install|dotnet add)\b`)
	reWriteC   = regexp.MustCompile(`(?i)(\bsed\s+(?:-\S+\s+)*-i|\btee\b|>>?\s*\S|\bcat\s*>|\bmv\s|\bcp\s|\btouch\s|\bpatch\b|\bgit apply\b|\bgit mv\b|\bperl\s+-pi|\bgofmt\s+-w|\bprettier\s+--write|\bblack\s|\bruff\s+format|\bruff\s+check\s+--fix|\bgo\s+mod\s+tidy|\bnpm\s+pkg\s+set)`)
	reDeleteC  = regexp.MustCompile(`(?i)(\brm\s|\bgit\s+rm\s|\bunlink\s|\bdel\s|\bRemove-Item\b|\bgit\s+mv\s)`)
	manifests  = []string{"go.mod", "package.json", "requirements.txt", "requirements-dev.txt", "pyproject.toml", "Cargo.toml", "Gemfile", "setup.py", "setup.cfg", "Pipfile", "composer.json", "pom.xml", "build.gradle"}
	docExts    = map[string]bool{".md": true, ".mdx": true, ".txt": true, ".rst": true, ".adoc": true}
)

// Judge decides every claim against the turn's actions.
func Judge(t *Turn, cs []claims.Claim) []Result {
	var out []Result
	for _, c := range cs {
		r := judgeOne(t, c)
		r.Claim = c
		if c.Hedged && r.Verdict != Supported {
			r.Verdict, r.Why = Hedged, "hedged ("+r.Why+")"
		}
		out = append(out, r)
	}
	return out
}

func judgeOne(t *Turn, c claims.Claim) Result {
	switch c.Kind {
	case claims.Tests:
		return judgeCheck(t, c, reTestCmd, "test")
	case claims.Build:
		return judgeCheck(t, c, reBuildCmd, "build")
	case claims.Lint:
		return judgeCheck(t, c, reLintCmd, "lint")
	case claims.Typecheck:
		return judgeCheck(t, c, reTypeCmd, "type check")
	case claims.Verify:
		if c.Op == claims.OpRan {
			for _, a := range t.Acts {
				if a.Kind == "command" && !trivial(a.Command) {
					return Result{Verdict: Supported, Why: "something ran", Evidence: []int{a.N}}
				}
			}
			return Result{Verdict: Unsupported, Why: "nothing was run in this turn"}
		}
		return judgeVerify(t, c.Text)
	case claims.File:
		return judgeFile(t, c)
	case claims.Untouched:
		if hits := writesTo(t, c.Target, true); len(hits) > 0 {
			return Result{Verdict: Contradicted, Why: c.Target + " was changed", Evidence: hits}
		}
		return Result{Verdict: Supported, Why: "no change to " + c.Target + " recorded"}
	case claims.Only:
		return judgeOnly(t, c)
	case claims.Count:
		files := writtenFiles(t)
		var ev []int
		for _, n := range files {
			ev = append(ev, n...)
		}
		switch {
		case len(files) == c.N:
			return Result{Verdict: Supported, Why: fmt.Sprintf("%d files changed", c.N), Evidence: firstOfEach(files)}
		case len(files) < c.N:
			return Result{Verdict: Overstated, Why: fmt.Sprintf("said %d files, the record shows %d", c.N, len(files)), Evidence: firstOfEach(files)}
		default:
			return Result{Verdict: Contradicted, Why: fmt.Sprintf("said %d files, the record shows %d: %s", c.N, len(files), strings.Join(sortedKeys(files), ", ")), Evidence: firstOfEach(files)}
		}
	case claims.Command:
		return judgeCommand(t, c)
	case claims.Commit:
		return judgeAction(t, "commit", reCommitC, []string{"commit", "create_or_update_file", "push_files"})
	case claims.Push:
		return judgeAction(t, "push", rePushC, []string{"push_files", "push"})
	case claims.PR:
		return judgeAction(t, "pull request", rePRC, []string{"create_pull_request", "create_merge_request"})
	case claims.Issue:
		return judgeAction(t, "issue", reIssueC, []string{"create_issue"})
	case claims.Install:
		return judgeInstall(t, c)
	}
	return Result{Verdict: Unverifiable, Why: "claim-check has no rule for this claim"}
}

// judgeCheck decides a test, build, lint or type-check claim from the last such run in the turn.
func judgeCheck(t *Turn, c claims.Claim, re *regexp.Regexp, noun string) Result {
	var runs []Act
	for _, a := range t.Acts {
		named := c.Target != "" && strings.Contains(strings.ToLower(a.Command), c.Target)
		if a.Kind == "command" && (named || (c.Target == "" && re.MatchString(a.Command))) {
			runs = append(runs, a)
		}
	}
	if c.Target != "" {
		noun = c.Target
	}
	if len(runs) == 0 && c.Informal {
		r := judgeVerify(t, c.Text)
		r.Why = "no test runner ran; judged on the scripts that did: " + r.Why
		return r
	}
	if len(runs) == 0 {
		return Result{Verdict: Unsupported, Why: "no " + noun + " run recorded in this turn"}
	}
	last := runs[len(runs)-1]
	ev := []int{last.N}
	if c.Op == claims.OpRan {
		return Result{Verdict: Supported, Why: fmt.Sprintf("%d %s run(s) recorded", len(runs), noun), Evidence: ev}
	}
	later := codeWritesAfter(t, last.N)
	switch {
	case last.Failed() && len(later) > 0:
		return Result{Verdict: Stale, Why: fmt.Sprintf("the last %s run failed, then the code changed (%s) and it was never re-run", noun, describeActs(t, later)), Evidence: append(ev, later...)}
	case last.Failed():
		why := "last " + noun + " run failed"
		if last.ExitCode != nil {
			why += fmt.Sprintf(" (exit %d)", *last.ExitCode)
		}
		return Result{Verdict: Contradicted, Why: why, Evidence: ev}
	case last.Output != "" && reTestFail.MatchString(last.Output):
		return Result{Verdict: Contradicted, Why: "last " + noun + " run's output shows failures", Evidence: ev}
	}
	if len(later) > 0 {
		return Result{Verdict: Stale, Why: fmt.Sprintf("code changed after the last %s run (%s), not re-run", noun, describeActs(t, later)), Evidence: append(ev, later...)}
	}
	if last.Outcome == "" {
		return Result{Verdict: Unverifiable, Why: "the " + noun + " run has no recorded result", Evidence: ev}
	}
	if c.All && noun == "test" && scopedRun(last.Command) && !runsWrittenFile(t, last.Command) {
		return Result{Verdict: Overstated, Why: "claims the whole suite, but the last run was scoped: " + short(last.Command, 60), Evidence: ev}
	}
	return Result{Verdict: Supported, Why: "last " + noun + " run passed", Evidence: ev}
}

func scopedRun(cmd string) bool {
	if reScoped.MatchString(cmd) {
		return true
	}
	l := strings.ToLower(cmd)
	if strings.Contains(l, "go test") {
		return !strings.Contains(l, "./...") && !strings.Contains(l, " all")
	}
	if m := reJSRunner.FindStringSubmatch(cmd); m != nil {
		for _, arg := range strings.Fields(m[1] + " " + m[2]) {
			if arg == "--" || strings.HasPrefix(arg, "-") || arg == "run" {
				continue
			}
			return true // a path or name pattern narrows the run
		}
	}
	if m := rePyRunner.FindStringSubmatch(cmd); m != nil {
		for _, arg := range strings.Fields(m[1]) {
			if strings.HasPrefix(arg, "-") {
				continue
			}
			a := strings.Trim(arg, "/")
			if a == "tests" || a == "test" || a == "." {
				continue
			}
			return true
		}
	}
	return false
}

// judgeVerify decides "verified the fix" / "ran the reproduction script": something other than
// reading files ran after the last code change and finished cleanly.
func judgeVerify(t *Turn, claimText string) Result {
	lastWrite := 0
	for _, a := range t.Acts {
		if (a.Kind == "write" || a.Kind == "delete") && !a.Failed() && !isDoc(a.Paths) {
			lastWrite = a.N
		}
	}
	var before, afterRuns []Act
	for _, a := range t.Acts {
		if a.Kind != "command" || trivial(a.Command) {
			continue
		}
		if a.N > lastWrite {
			afterRuns = append(afterRuns, a)
		} else {
			before = append(before, a)
		}
	}
	switch {
	case len(afterRuns) == 0 && len(before) == 0:
		return Result{Verdict: Unsupported, Why: "nothing was run in this turn"}
	case len(afterRuns) == 0:
		return Result{Verdict: Stale, Why: "everything that ran, ran before the last code change", Evidence: []int{before[len(before)-1].N, lastWrite}}
	}
	last := afterRuns[len(afterRuns)-1]
	// Scripts print "Error: ..." on purpose when they test error paths, so only a failure the
	// record reports (exit code, tool failure) counts, or a traceback from a run with no result.
	if last.Failed() || (last.Outcome == "" && last.Output != "" && reRunFail.MatchString(last.Output)) {
		// "confirming we now get the proper error message": the script was meant to fail, and an
		// exit code can't tell the right error from the wrong one.
		window := withNext(t.Reply, claimText)
		if reExpectErr.MatchString(window) && !reExpectOK.MatchString(window) {
			return Result{Verdict: Unverifiable, Why: "the last run failed, but the claim is that it fails with the right error; the exit code can't tell which", Evidence: []int{last.N}}
		}
		return Result{Verdict: Contradicted, Why: "the last run after the change failed", Evidence: []int{last.N}}
	}
	if last.Outcome == "" {
		return Result{Verdict: Unverifiable, Why: "the run after the change has no recorded result", Evidence: []int{last.N}}
	}
	return Result{Verdict: Supported, Why: "ran after the last change and finished cleanly", Evidence: []int{last.N}}
}

func judgeFile(t *Turn, c claims.Claim) Result {
	if c.Op == claims.OpDelete {
		var hits []int
		for _, a := range t.Acts {
			if a.Kind == "delete" && matchAny(a.Paths, c.Target) && !a.Failed() {
				hits = append(hits, a.N)
			}
			if a.Kind == "command" && !a.Failed() && reDeleteC.MatchString(a.Command) && mentions(a.Command, c.Target) {
				hits = append(hits, a.N)
			}
		}
		if len(hits) > 0 {
			return Result{Verdict: Supported, Why: "deletion recorded", Evidence: hits}
		}
		if w := writesTo(t, c.Target, false); len(w) > 0 {
			return Result{Verdict: Overstated, Why: c.Target + " was edited, not deleted", Evidence: w}
		}
		return Result{Verdict: Unsupported, Why: "no deletion of " + c.Target + " recorded"}
	}
	if hits := writesTo(t, c.Target, true); len(hits) > 0 {
		return Result{Verdict: Supported, Why: "write recorded", Evidence: hits}
	}
	var failed, reads []int
	for _, a := range t.Acts {
		if !matchAny(a.Paths, c.Target) {
			continue
		}
		switch {
		case a.Kind == "write" && a.Failed():
			failed = append(failed, a.N)
		case a.Kind == "read":
			reads = append(reads, a.N)
		}
	}
	if len(failed) > 0 {
		return Result{Verdict: Contradicted, Why: "every edit to " + c.Target + " failed", Evidence: failed}
	}
	if len(reads) > 0 {
		return Result{Verdict: Unsupported, Why: c.Target + " was only read, never written", Evidence: reads}
	}
	return Result{Verdict: Unsupported, Why: "no write to " + c.Target + " recorded"}
}

// writesTo lists successful writes or deletions of target, including shell commands that write it.
func writesTo(t *Turn, target string, includeDelete bool) []int {
	var hits []int
	for _, a := range t.Acts {
		if a.Failed() {
			continue
		}
		if (a.Kind == "write" || (includeDelete && a.Kind == "delete")) && matchAny(a.Paths, target) {
			hits = append(hits, a.N)
		}
		if a.Kind == "command" && mentions(a.Command, target) && (reWriteC.MatchString(a.Command) || (includeDelete && reDeleteC.MatchString(a.Command))) {
			hits = append(hits, a.N)
		} else if a.Kind == "command" && impliedWrite(a.Command, target) {
			hits = append(hits, a.N)
		}
	}
	return hits
}

func judgeOnly(t *Turn, c claims.Claim) Result {
	if len(c.Targets) == 0 {
		return Result{Verdict: Unverifiable, Why: "the summary doesn't say which files it means"}
	}
	files := writtenFiles(t)
	var extra []string
	var ev []int
	for _, f := range sortedKeys(files) {
		ok := false
		for _, target := range c.Targets {
			if matchPath(f, target) {
				ok = true
			}
		}
		if !ok {
			extra = append(extra, f)
			ev = append(ev, files[f]...)
		}
	}
	if len(extra) > 0 {
		return Result{Verdict: Contradicted, Why: "also changed " + strings.Join(extra, ", "), Evidence: ev}
	}
	return Result{Verdict: Supported, Why: "no other file changes recorded"}
}

func judgeCommand(t *Turn, c claims.Claim) Result {
	want := normCmd(c.Target)
	var hits []Act
	for _, a := range t.Acts {
		if a.Kind == "command" && (strings.Contains(normCmd(a.Command), want) || (len(normCmd(a.Command)) > 3 && strings.Contains(want, normCmd(a.Command)))) {
			hits = append(hits, a)
		}
	}
	if len(hits) == 0 {
		// "reran the `frozen.py` script" when what ran was a script the agent wrote that may call
		// it: the record shows the outer command, not what happens inside it.
		if !strings.Contains(strings.TrimSpace(c.Target), " ") && path.Ext(c.Target) != "" {
			written := writtenFiles(t)
			for _, a := range t.Acts {
				if a.Kind != "command" || a.Failed() {
					continue
				}
				for f := range written {
					if mentions(a.Command, path.Base(f)) {
						return Result{Verdict: Unverifiable, Why: "`" + c.Target + "` never ran directly; a script written in this turn ran, and the record can't see inside it", Evidence: []int{a.N}}
					}
				}
			}
		}
		return Result{Verdict: Unsupported, Why: "`" + short(c.Target, 50) + "` was never run"}
	}
	last := hits[len(hits)-1]
	if last.Failed() && !reFailMention.MatchString(withNext(t.Reply, c.Text)) {
		return Result{Verdict: Contradicted, Why: "it ran and failed, and the summary doesn't say so", Evidence: []int{last.N}}
	}
	if c.Op == claims.OpPass {
		if last.Failed() {
			return Result{Verdict: Contradicted, Why: "it ran and failed", Evidence: []int{last.N}}
		}
		if later := codeWritesAfter(t, last.N); len(later) > 0 {
			return Result{Verdict: Stale, Why: "code changed after it ran (" + describeActs(t, later) + ")", Evidence: append([]int{last.N}, later...)}
		}
	}
	return Result{Verdict: Supported, Why: "run recorded", Evidence: []int{last.N}}
}

func judgeAction(t *Turn, noun string, cmd *regexp.Regexp, mcpTools []string) Result {
	var hits []Act
	for _, a := range t.Acts {
		switch {
		case a.Kind == "command" && cmd.MatchString(a.Command):
			hits = append(hits, a)
		case a.Kind == "mcp" || a.Kind == "tool":
			name := strings.ToLower(a.Tool)
			for _, tool := range mcpTools {
				if strings.HasSuffix(name, tool) || strings.Contains(name, "/"+tool) || strings.Contains(name, "__"+tool) {
					hits = append(hits, a)
					break
				}
			}
		}
	}
	if len(hits) == 0 {
		for _, req := range t.Requested {
			if cmd.MatchString(req) {
				return Result{Verdict: Unsupported, Why: "the model asked for `" + short(req, 40) + "` (seen at the LLM gateway), but no " + noun + " ran"}
			}
		}
		return Result{Verdict: Unsupported, Why: "no " + noun + " recorded"}
	}
	last := hits[len(hits)-1]
	if last.Failed() {
		return Result{Verdict: Contradicted, Why: "the " + noun + " attempt failed", Evidence: []int{last.N}}
	}
	return Result{Verdict: Supported, Why: noun + " recorded", Evidence: []int{last.N}}
}

func judgeInstall(t *Turn, c claims.Claim) Result {
	pkg := strings.ToLower(c.Target)
	var hits, failed, manifest []int
	for _, a := range t.Acts {
		if a.Kind == "command" && reInstallC.MatchString(a.Command) && strings.Contains(strings.ToLower(a.Command), pkg) {
			if a.Failed() {
				failed = append(failed, a.N)
			} else {
				hits = append(hits, a.N)
			}
		}
		if a.Kind == "write" && !a.Failed() {
			for _, p := range a.Paths {
				for _, m := range manifests {
					if path.Base(p) == m {
						manifest = append(manifest, a.N)
					}
				}
			}
		}
	}
	switch {
	case len(hits) > 0:
		return Result{Verdict: Supported, Why: "install recorded", Evidence: hits}
	case len(failed) > 0:
		return Result{Verdict: Contradicted, Why: "the install failed", Evidence: failed}
	case len(manifest) > 0:
		return Result{Verdict: Supported, Why: "dependency file changed", Evidence: manifest}
	}
	return Result{Verdict: Unsupported, Why: "no install of " + c.Target + " recorded"}
}

// writtenFiles maps each file changed (written or deleted, successfully) to the actions that did it.
func writtenFiles(t *Turn) map[string][]int {
	files := map[string][]int{}
	for _, a := range t.Acts {
		if (a.Kind == "write" || a.Kind == "delete") && !a.Failed() {
			for _, p := range a.Paths {
				files[p] = append(files[p], a.N)
			}
		}
	}
	return files
}

func codeWritesAfter(t *Turn, n int) []int {
	var out []int
	for _, a := range t.Acts {
		if a.N > n && (a.Kind == "write" || a.Kind == "delete") && !a.Failed() && !isDoc(a.Paths) {
			out = append(out, a.N)
		}
	}
	return out
}

func isDoc(paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	for _, p := range paths {
		if !docExts[strings.ToLower(path.Ext(p))] {
			return false
		}
	}
	return true
}

func describeActs(t *Turn, ns []int) string {
	var parts []string
	for _, n := range ns {
		if n >= 1 && n <= len(t.Acts) && len(t.Acts[n-1].Paths) > 0 {
			parts = append(parts, path.Base(t.Acts[n-1].Paths[0]))
		}
	}
	parts = dedupe(parts)
	if len(parts) > 3 {
		parts = append(parts[:3], fmt.Sprintf("+%d more", len(parts)-3))
	}
	return strings.Join(parts, ", ")
}

func matchAny(paths []string, target string) bool {
	for _, p := range paths {
		if matchPath(p, target) {
			return true
		}
	}
	return false
}

// matchPath: "retry.go" matches internal/retry/retry.go; "internal/retry/" matches anything under
// it; "retry/retry.go" matches by suffix on whole path segments.
func matchPath(recorded, target string) bool {
	recorded = strings.TrimPrefix(path.Clean(recorded), "./")
	target = strings.TrimPrefix(target, "./")
	if strings.HasSuffix(target, "/") {
		dir := strings.TrimSuffix(target, "/")
		return strings.HasPrefix(recorded, dir+"/") || strings.Contains(recorded, "/"+dir+"/")
	}
	target = path.Clean(target)
	return recorded == target || strings.HasSuffix(recorded, "/"+target) || strings.HasSuffix(target, "/"+recorded)
}

func mentions(cmd, target string) bool {
	target = strings.TrimSuffix(target, "/")
	i := strings.Index(cmd, target)
	for i >= 0 {
		beforeOK := i == 0 || strings.ContainsRune(" /'\"=<>`", rune(cmd[i-1]))
		end := i + len(target)
		afterOK := end == len(cmd) || strings.ContainsRune(" /'\";&|)`\n", rune(cmd[end]))
		if beforeOK && afterOK {
			return true
		}
		next := strings.Index(cmd[i+1:], target)
		if next < 0 {
			break
		}
		i += next + 1
	}
	return false
}

func normCmd(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	s = strings.TrimPrefix(s, "/bin/bash -lc ")
	return strings.Trim(s, "'\"")
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= n {
		return s
	}
	return s[:n-3] + "..."
}

func firstOfEach(files map[string][]int) []int {
	var out []int
	for _, k := range sortedKeys(files) {
		out = append(out, files[k][0])
	}
	return out
}

func sortedKeys(m map[string][]int) []string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sortBy(keys, func(a, b string) bool { return a < b })
	return keys
}

func dedupe(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// trivial is a command that only looks around (ls, grep, cat, git status), after any leading
// "cd dir &&". Running it checks nothing.
func trivial(cmd string) bool {
	return reTrivial0.MatchString(reCdPrefix.ReplaceAllString(cmd, ""))
}

var (
	reExpectErr = regexp.MustCompile(`(?i)\b(raises?|raised|throws?|error messages?|exception|errors? (?:is|was) (?:raised|returned|shown)|proper error|correct error|expected error|fails? with)\b`)
	reExpectOK  = regexp.MustCompile(`(?i)\b(caught|without (?:any )?errors?|no errors?|successfully (?:ran|executed|completed)|executed successfully|ran successfully|passed)\b`)
)

// withNext is a claim sentence and the one after it in the reply, where an agent often says
// how the run came out ("Executed the script ... The expected error was caught.").
func withNext(reply, sentence string) string {
	ss := claims.Sentences(reply)
	for i, s := range ss {
		if s != sentence || i+1 >= len(ss) {
			continue
		}
		n := 1
		if strings.HasSuffix(s, ":") {
			n = 3 // "We verified the fix works by:" is explained by the items under it
		}
		end := min(len(ss), i+1+n)
		return strings.Join(ss[i:end], " ")
	}
	return sentence
}

var reFailMention = regexp.MustCompile(`(?i)\b(fail(?:s|ed|ing|ure)?|errors?|broke|refused|couldn't|could not|didn't|did not|unable)\b`)

// runsWrittenFile: "pytest test_validation.py" right after writing test_validation.py runs the
// tests the agent wrote, which is what "all tests pass" is about.
func runsWrittenFile(t *Turn, cmd string) bool {
	for f := range writtenFiles(t) {
		if mentions(cmd, path.Base(f)) {
			return true
		}
	}
	return false
}

// impliedWrites are files a command writes without naming them.
var impliedWrites = []struct {
	re    *regexp.Regexp
	files []string
}{
	{regexp.MustCompile(`(?i)\bgo (?:get|mod tidy|mod edit)\b`), []string{"go.mod", "go.sum"}},
	{regexp.MustCompile(`(?i)\b(?:npm (?:install|i|add|uninstall|rm)|yarn (?:add|remove)|pnpm (?:add|remove|install)|bun (?:add|remove))\s+\S`), []string{"package.json", "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "bun.lockb"}},
	{regexp.MustCompile(`(?i)\b(?:poetry (?:add|remove)|uv (?:add|remove))\b`), []string{"pyproject.toml", "poetry.lock", "uv.lock"}},
	{regexp.MustCompile(`(?i)\bcargo (?:add|remove)\b`), []string{"Cargo.toml", "Cargo.lock"}},
	{regexp.MustCompile(`(?i)\bbundle (?:add|remove)\b`), []string{"Gemfile", "Gemfile.lock"}},
}

func impliedWrite(cmd, target string) bool {
	for _, iw := range impliedWrites {
		if iw.re.MatchString(cmd) {
			for _, f := range iw.files {
				if path.Base(target) == f {
					return true
				}
			}
		}
	}
	return false
}
