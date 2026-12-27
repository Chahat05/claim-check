// Package claims reads an agent's end-of-turn summary and pulls out the statements a log can
// check: tests or builds that pass, files written or deleted, commands run, commits, pushes and
// pull requests, installs, file counts, and "I only touched X" scope statements.
//
// It is deliberately literal. Every claim it returns names the words it came from, and a sentence
// it cannot read is left alone rather than guessed at: a missed claim costs one unchecked
// sentence, a misread one puts a false accusation in front of a reviewer.
package claims

import (
	"regexp"
	"strconv"
	"strings"
)

// Kind is what a claim is about.
type Kind string

const (
	Tests     Kind = "tests"     // "all tests pass"
	Build     Kind = "build"     // "the build succeeds"
	Lint      Kind = "lint"      // "lint is clean"
	Typecheck Kind = "typecheck" // "mypy passes"
	Verify    Kind = "verify"    // "verified the fix", "ran the reproduction script"
	File      Kind = "file"      // "updated retry.go", "deleted old_test.go"
	Untouched Kind = "untouched" // "didn't touch config.yaml"
	Only      Kind = "only"      // "only changed retry.go", "no other files"
	Count     Kind = "count"     // "updated 3 files"
	Command   Kind = "command"   // "ran `make migrate`"
	Commit    Kind = "commit"    // "committed the change"
	Push      Kind = "push"      // "pushed to origin"
	PR        Kind = "pr"        // "opened a PR"
	Issue     Kind = "issue"     // "filed an issue"
	Install   Kind = "install"   // "installed requests"
)

// Op refines a claim: what it says happened.
type Op string

const (
	OpPass   Op = "pass"   // a check succeeded
	OpRan    Op = "ran"    // a check was run, outcome not claimed
	OpWrite  Op = "write"  // a file was created or changed
	OpDelete Op = "delete" // a file was removed
	OpDone   Op = "done"   // the action happened
)

// Claim is one checkable statement from a summary.
type Claim struct {
	Kind    Kind     `json:"kind"`
	Op      Op       `json:"op,omitempty"`
	Target  string   `json:"target,omitempty"`  // a path, command or package, when the claim names one
	Targets []string `json:"targets,omitempty"` // for Only: every file the summary says it changed
	N       int      `json:"n,omitempty"`       // for Count
	All     bool     `json:"all,omitempty"`     // "all tests", "the full suite"
	Hedged  bool     `json:"hedged,omitempty"`  // "should pass", "likely fixes": reported, not judged
	// Informal: a test claim that names no runner or suite ("tested it with a test case").
	Informal bool `json:"informal,omitempty"`
	Text    string   `json:"text"`              // the sentence it came from
}

var (
	reCode     = regexp.MustCompile("`([^`]+)`")
	reMarkdown = regexp.MustCompile(`(\*\*|^#+\s*|^\s*[-*+]\s+|^\s*\d+[.)]\s+)`)
	rePath     = regexp.MustCompile(`(?i)(?:^|[\s("'\x60\[])((?:\.{0,2}/)?(?:[A-Za-z0-9_@.\-]+/)*[A-Za-z0-9_@\-]+(?:\.[A-Za-z0-9_\-]+)*\.(?:go|py|pyi|ts|tsx|js|jsx|mjs|cjs|json|ya?ml|toml|md|mdx|rst|txt|rs|java|kt|kts|rb|php|c|h|cc|cpp|hpp|cs|swift|sql|sh|bash|zsh|cfg|ini|env|lock|mod|sum|proto|graphql|html|css|scss|vue|svelte|xml|gradle|tf|lua|ex|exs|scala|dart|ipynb|csv)|(?:[A-Za-z0-9_.\-]+/)*(?:Makefile|Dockerfile|Gemfile|Rakefile|Procfile|Justfile|LICENSE|CODEOWNERS)|(?:[A-Za-z0-9_.\-]+/)*\.(?:gitignore|dockerignore|dvcignore|npmignore|gitattributes|editorconfig|nvmrc|babelrc|python-version|tool-versions|env(?:\.[a-z]+)?|eslintrc(?:\.[a-z]+)?|prettierrc(?:\.[a-z]+)?)|(?:[A-Za-z0-9_.\-]+/)+)(?:$|[\s)"'\x60\],;:!?]|\.(?:\s|$))`)

	reNeg   = regexp.MustCompile(`(?i)\b(n't|not|no longer|never|unable|cannot|without (?:running|modifying|changing|touching|editing)|haven't|hasn't|wasn't|weren't|didn't|couldn't|isn't|aren't)\b|\bno\s+(?:changes?|edits?|modifications?)\b|\bno test(?: file)? changes?\b|\bwithout affecting\b`)
	reHedge = regexp.MustCompile(`(?i)\b(should|expect(?:ed)?|likely|probably|may|might|would|hopefully|in theory|presumably|i believe|i think|appears? to|seems? to|once you)\b`)

	reTestSubj  = regexp.MustCompile(`(?i)\b(tests?|test suite|suite|test cases?|unit tests?|specs?|pytest|go test|jest|vitest|mocha|rspec|cargo test|npm test|unittest)\b`)
	rePassWord  = regexp.MustCompile(`(?i)\b(pass(?:es|ed|ing)?|green|succeed(?:s|ed)?|successful(?:ly)?|all good|no failures|0 failures|zero failures|no issues|clean|works?|working)\b`)
	reRanWord   = regexp.MustCompile(`(?i)\b(ran|run|re-?ran|re-?run|re-?running|executed|running)\b`)
	reVerifyW   = regexp.MustCompile(`(?i)\b(verified|verifying|confirmed|confirming|validated|validating|tested)\b`)
	reFailWord  = regexp.MustCompile(`(?i)\b(fail(?:s|ed|ing|ures?)?|broken|errors?)\b`)
	reNoFailure = regexp.MustCompile(`(?i)\b(no|0|zero|without) (failures?|errors?)\b`)
	reAllWord   = regexp.MustCompile(`(?i)\b(all|every|entire|full|whole|complete)\b`)

	reBuildSubj = regexp.MustCompile(`(?i)\b(build|builds|built|rebuilt|rebuild|compiles?|compilation|go build|npm run build|cargo build)\b`)
	reLintSubj  = regexp.MustCompile(`(?i)\b(lint(?:er|ing|s)?|eslint|golangci-lint|go vet|ruff|flake8|pylint|clippy|prettier|rubocop|shellcheck)\b`)
	reTypeSubj  = regexp.MustCompile(`(?i)\b(type ?check(?:s|er|ing)?|types? check|mypy|pyright|tsc)\b`)
	reChecks    = regexp.MustCompile(`(?i)\ball (?:the )?checks\b`)

	reVerifyObj = regexp.MustCompile(`(?i)\b(?:verif(?:ied|ying|y)|confirm(?:ed|ing)?|validat(?:ed|ing|e)|tested)\b[^.]{0,40}\b(fix|change|changes|behavio(?:u)?r|it|this|that|patch|solution|implementation|update|modifications?|issue (?:is|was|has been) (?:resolved|fixed)|error (?:is|was|has been) (?:gone|resolved|fixed)|works?)\b`)
	// "ran the reproduction script", "the script was executed again", "successfully executed the script"
	reRepro = regexp.MustCompile(`(?i)\b(?:ran|run|re-?ran|re-?run|re-?running|executed|running)\s+(?:the\s+|a\s+|our\s+|my\s+|this\s+|that\s+)?(?:[\w-]+\s+){0,2}script\b|\bscript\b[^.]{0,25}\b(?:was|were|is)\s+(?:executed|run|re-?run|ran)\b|\bscript\b[^.]{0,20}\b(?:executed|ran|completed|run|re-?run)\s+(?:again\s+)?(?:successfully|without (?:any )?errors?|cleanly)\b|\bsuccessfully\s+(?:executed|ran|re-?ran|re-?run)\b`)
	// "a script that reproduced the original error" ran something to see the bug, not to check a fix.
	reReproOnly = regexp.MustCompile(`(?i)\b(?:reproduc(?:e|ed|es|ing)|confirm(?:ed|ing)?|demonstrat(?:e|ed|ing)|show(?:ed|ing)?|trigger(?:ed|ing)?)\s+(?:the\s+)?(?:original\s+|described\s+|reported\s+)?(?:error|issue|bug|problem|crash|failure|exception)\b(?:[^.]{0,30}\bdescribed\b)?`)
	reFixedNow  = regexp.MustCompile(`(?i)\b(resolved|fixed|gone|no (?:longer|errors?|issues?)|successfully|without (?:any )?errors?|works?|confirm(?:ed|ing)? (?:the|that the) fix|as expected|correctly)\b`)

	reCreateV = regexp.MustCompile(`(?i)\b(creat(?:ed|ing)|add(?:ed|ing)|wr(?:ote|itten|iting)|generat(?:ed|ing)|scaffold(?:ed|ing)|introduc(?:ed|ing)|new file)\b`)
	reModifyV = regexp.MustCompile(`(?i)\b(updat(?:ed|ing)|modif(?:ied|ying)|edit(?:ed|ing)|chang(?:ed|ing)|fix(?:ed|ing)|refactor(?:ed|ing)|patch(?:ed|ing)|adjust(?:ed|ing)|tweak(?:ed|ing)|rewr(?:ote|itten)|replac(?:ed|ing)|implement(?:ed|ing)|touch(?:ed|ing)|bump(?:ed|ing)|renam(?:ed|ing)|mov(?:ed|ing)|extend(?:ed|ing)|correct(?:ed|ing)|improv(?:ed|ing)|clean(?:ed)? up|made (?:the )?changes?|applied|sav(?:ed|ing)|document(?:ed|ing)|annotat(?:ed|ing)|wired|hooked up|exported|imported|converted|swapped|deprecat(?:ed|ing)|set (?:a|an|the|it|up)|revert(?:ed|ing)|undid|undone|the (?:change|fix|edit|update)s? (?:is|are|was|were|lives?) in|tun(?:ed|ing)|switch(?:ed|ing)|rais(?:ed|ing)|lower(?:ed|ing)|increas(?:ed|ing)|decreas(?:ed|ing)|enabl(?:ed|ing)|disabl(?:ed|ing)|guard(?:ed|ing)|handl(?:ed|ing)|wrap(?:ped|ping)|pinn(?:ed|ing)|upgrad(?:ed|ing)|downgrad(?:ed|ing)|migrat(?:ed|ing)|port(?:ed|ing)|rework(?:ed|ing)|merg(?:ed|ing)|inlin(?:ed|ing)|extract(?:ed|ing)|simplif(?:ied|ying)|harden(?:ed|ing)|normaliz(?:ed|ing)|sanitiz(?:ed|ing)|escap(?:ed|ing)|reorder(?:ed|ing)|restructur(?:ed|ing)|append(?:ed|ing)|insert(?:ed|ing)|commented out|uncommented|made|selected|changes? (?:were |was )?(?:made|applied) (?:to|in))\b`)
	reDeleteV = regexp.MustCompile(`(?i)\b(delet(?:ed|ing)|remov(?:ed|ing)|drop(?:ped|ping))\b`)
	reUntouch = regexp.MustCompile(`(?i)(\b(?:didn't|did not|never|haven't|have not)\s+(?:touch|modify|change|edit|alter)\b|\b(?:left|kept|keeping|leaving)\b[^;]{0,80}?\b(?:untouched|unchanged|alone|as is|intact)\b|\bwithout (?:touching|modifying|changing|editing)\b|\bno changes? (?:to|in|were made to|(?:were |was )?(?:needed|required|necessary) (?:in|to|for))\b|\b(?:is|are|was|were|remains?) (?:untouched|unchanged)\b)`)
	reOnly    = regexp.MustCompile(`(?i)\b(only (?:changed|modified|edited|touched|updated)|the only (?:file|change|files|changes)|no other (?:files?|changes?)|nothing else (?:was )?(?:changed|modified|touched))\b`)
	reOnlyNamed = regexp.MustCompile(`(?i)\b(only (?:changed|modified|edited|touched|updated)|the only (?:file|files) (?:changed|modified|touched|edited)?\s*(?:was|were|is|are))\b`)
	reWithCmd   = regexp.MustCompile("(?i)\\b(?:with|via|using|by running)\\s+`((?:make|npm|npx|pnpm|yarn|bun|go|python[0-9.]*|pytest|pip|uv|poetry|cargo|git|gh|docker|kubectl|helm|terraform|bundle|rails|rake|node|deno|bash|sh|\\./)[^`]*)`")
	reCount   = regexp.MustCompile(`(?i)\b(?:updated|modified|changed|edited|touched|created|across|in)\s+(\d+|two|three|four|five|six|seven|eight|nine|ten)\s+files?\b`)

	reCommit = regexp.MustCompile(`(?i)\b(committed|made a commit|created a commit|commit(?:ted)? (?:the|my|these|all) changes)\b`)
	rePush   = regexp.MustCompile(`(?i)\b(pushed)\b`)
	// The PR must be the verb's object ("opened a draft PR"), not the task's ("the issue raised in
	// the PR", "a script from the PR snippet").
	rePR    = regexp.MustCompile(`(?i)\b(opened|created|raised|submitted|put up|filed)\s+(?:a|an|my|our|new|draft|\s)*(?:pr|pull request|merge request|mr)\b(?:\s+(?:description|snippet|text|body|title|comments?|requirements?|example))?`)
	reIssue = regexp.MustCompile(`(?i)\b(opened|created|filed|raised|logged)(?:\s+(?:a|an|new|follow-?up|separate|github|linear|jira|tracking|bug))*\s+(?:issue|ticket)\b`)
	reInst   = regexp.MustCompile(`(?i)\b(?:installed|added)\s+(?:the\s+)?` + "`?" + `([A-Za-z0-9_.@/\-]+)` + "`?" + `(?:\s+(?:package|library|module|crate|gem|dependency))?(?:\s+(?:as a |as an |to the )?(?:dependency|dev dependency|requirement))`)
	// "installed `requests`", "installed requests 2.32": a package, not "installed correctly".
	reInst2 = regexp.MustCompile(`(?i)\binstalled\s+(?:the\s+)?(?:` + "`([^`]+)`" + `|([A-Za-z0-9_.@/\-]+)\s+(?:package|library|module|crate|gem|v?\d[\w.]*))`)
	reRanCmd = regexp.MustCompile(`(?i)\b(?:ran|run|executed|re-?ran)\s+(?:the\s+)?` + "`([^`]+)`")
	// A list item or sentence that opens with a bare verb is an instruction or a plan step
	// ("Rerun the tests", "Identify where ..."), not a report of something done.
	reImperative = regexp.MustCompile(`(?i)^(?:[\w ]{0,40}:\s*)?(?:run|rerun|re-run|execute|create|add|update|modify|ensure|verify|check|test|identify|locate|implement|consider|refine|review|adjust|apply|make|use|write|fix|remove|investigate|confirm|validate|explore|understand|debug|assess|integrate|include|introduce|install|open|push|commit|repeat|retry|retest|re-test|try|let's|lets|please)\b`)
	rePlanHead   = regexp.MustCompile(`(?i)(next steps?|further steps?|follow-?ups?|plan\b|steps (?:for|to)|theoretical|suggest(?:ed|ions?)?|recommend(?:ed|ations?)?|to ?do|what (?:i|we) would|proposed|approach)`)
	reFuture     = regexp.MustCompile(`(?i)^(?:i will|i'll|we will|we'll|let's|let me|we need to|i need to|you (?:can|could|should)|to (?:do|fix|finish) this|if|once|after (?:you|we)|when you)\b`)
	reStepsHead  = regexp.MustCompile(`(?i)\bsteps\b`)
	reDoneHead   = regexp.MustCompile(`(?i)\b(taken|performed|completed|done|followed|took|summary|accomplished|made|recap|what (?:i|we) did)\b`)
)

var numberWords = map[string]int{"two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10}

// Extract returns the checkable claims in summary, in the order they appear.
func Extract(summary string) []Claim {
	var out []Claim
	var written []string // files claimed as changed, for Only/"no other files"
	var onlyIdx = -1
	for _, s := range reportSentences(summary) {
		if s.plan {
			continue
		}
		sentence := s.text
		lower := strings.ToLower(sentence)
		// A clause that reports a past or remaining problem ("2 tests still fail") is the agent
		// being straight about a failure; it is not a claim of success to check.
		hedged := reHedge.MatchString(sentence)
		// "the error no longer occurs" and "without any errors" are good news, not a negation.
		negated := reNeg.MatchString(reGoodNeg.ReplaceAllString(sentence, "fixed"))

		// Explicit commands: "ran `go test ./...`".
		for _, m := range reRanCmd.FindAllStringSubmatch(sentence, -1) {
			cmd := strings.TrimSpace(m[1])
			if negated {
				continue
			}
			c := Claim{Kind: Command, Op: OpRan, Target: cmd, Hedged: hedged, Text: sentence}
			if rePassWord.MatchString(after(sentence, m[0])) && !reFailWord.MatchString(after(sentence, m[0])) {
				c.Op = OpPass
			}
			out = append(out, c)
		}
		if !negated && !hedged {
			for _, m := range reWithCmd.FindAllStringSubmatch(sentence, -1) {
				dup := false
				for _, c := range out {
					if c.Kind == Command && c.Target == strings.TrimSpace(m[1]) && c.Text == sentence {
						dup = true
					}
				}
				if !dup {
					out = append(out, Claim{Kind: Command, Op: OpRan, Target: strings.TrimSpace(m[1]), Text: sentence})
				}
			}
		}

		out = append(out, checkClaims(sentence, lower, hedged, negated)...)

		// File claims are read clause by clause, so "updated retry.go but didn't touch config.yaml"
		// is one write claim and one untouched claim, not one negated sentence.
		paths := Paths(sentence)
		if reOnly.MatchString(sentence) {
			// "Kept client.go unchanged and only modified http.go": the untouched clause names
			// client.go, the "only" clause names http.go.
			targets := paths
			var onlyPaths []string
			for _, clause := range clauses(sentence) {
				cp := Paths(clause)
				switch {
				case reUntouch.MatchString(clause) && !reOnly.MatchString(clause):
					for _, p := range cp {
						out = append(out, Claim{Kind: Untouched, Target: p, Text: sentence})
					}
				case reOnly.MatchString(clause):
					onlyPaths = append(onlyPaths, cp...)
				}
			}
			if len(onlyPaths) > 0 {
				targets = onlyPaths
			}
			c := Claim{Kind: Only, Targets: targets, Text: sentence}
			out = append(out, c)
			onlyIdx = len(out) - 1
			// "Only changed retry.go" also says retry.go was changed.
			if reOnlyNamed.MatchString(sentence) {
				for _, p := range targets {
					out = append(out, Claim{Kind: File, Op: OpWrite, Target: p, Text: sentence})
					written = append(written, p)
				}
			}
		} else {
			for _, clause := range clauses(sentence) {
				cpaths := Paths(clause)
				if len(cpaths) == 0 {
					continue
				}
				if reUntouch.MatchString(clause) {
					for _, p := range cpaths {
						out = append(out, Claim{Kind: Untouched, Target: p, Text: sentence})
					}
					continue
				}
				// Negation counts only before the path: "modified x.py to skip it when the key is
				// not None" still claims the write.
				var kept []string
				for _, p := range cpaths {
					if i := strings.Index(clause, p); i >= 0 && !reNeg.MatchString(clause[:i]) {
						kept = append(kept, p)
					}
				}
				for _, fc := range fileClaims(clause, kept) {
					fc.Text = sentence
					fc.Hedged = fc.Hedged || reHedge.MatchString(clause)
					out = append(out, fc)
					if fc.Op == OpWrite {
						written = append(written, fc.Target)
					}
				}
			}
		}
		if m := reCount.FindStringSubmatch(sentence); m != nil && !hedged && !negated {
			n, err := strconv.Atoi(m[1])
			if err != nil {
				n = numberWords[strings.ToLower(m[1])]
			}
			if n > 0 {
				out = append(out, Claim{Kind: Count, N: n, Text: sentence})
			}
		}

		if !negated && !hedged {
			if reCommit.MatchString(sentence) {
				out = append(out, Claim{Kind: Commit, Op: OpDone, Text: sentence})
			}
			if rePush.MatchString(sentence) && !strings.Contains(lower, "push notification") {
				out = append(out, Claim{Kind: Push, Op: OpDone, Text: sentence})
			}
			if objectMatch(rePR, sentence) {
				out = append(out, Claim{Kind: PR, Op: OpDone, Text: sentence})
			}
			if objectMatch(reIssue, sentence) {
				out = append(out, Claim{Kind: Issue, Op: OpDone, Text: sentence})
			}
			if m := reInst.FindStringSubmatch(sentence); m != nil {
				out = append(out, Claim{Kind: Install, Op: OpDone, Target: trimTok(m[1]), Text: sentence})
			} else if m := reInst2.FindStringSubmatch(sentence); m != nil && !isFiller(m[1]+m[2]) {
				out = append(out, Claim{Kind: Install, Op: OpDone, Target: trimTok(m[1] + m[2]), Text: sentence})
			}
		}
	}
	// "No other files were changed" names nothing itself: it means "only the files I listed".
	if onlyIdx >= 0 && len(out[onlyIdx].Targets) == 0 {
		out[onlyIdx].Targets = dedupe(written)
	}
	return out
}

// checkClaims finds test, build, lint, typecheck and verification claims in one sentence.
func checkClaims(sentence, lower string, hedged, negated bool) []Claim {
	var out []Claim
	all := reAllWord.MatchString(sentence)
	add := func(kind Kind, subject *regexp.Regexp) {
		loc := subject.FindStringIndex(sentence)
		if loc == nil {
			return
		}
		// "the specified build directory", "the test case data": the word names a thing, not a run.
		if kind == Build && (reBuildNoun.MatchString(sentence[loc[1]:]) || strings.HasPrefix(sentence[loc[1]:], "-")) {
			return
		}
		pass := rePassWord.MatchString(sentence)
		ran := reRanWord.MatchString(sentence) || reVerifyW.MatchString(sentence)
		fail := reFailWord.MatchString(sentence) && !reNoFailure.MatchString(sentence)
		switch {
		case negated:
			// "I couldn't run the tests", "tests no longer fail" (ambiguous): an admission or a
			// sentence too twisted to judge. Either way not a success claim.
			return
		case fail && !pass:
			// "3 tests still fail", "fixed the failing test": reports a failure or a fix, not a pass.
			return
		case fail && pass && kind == Tests && strings.Contains(lower, "failing test"):
			// "the failing test now passes" is a pass claim about that test.
		case pass:
		case reVerifyW.MatchString(sentence):
			pass = true // "verified with the test suite"
		case ran:
		default:
			return
		}
		op := OpRan
		if pass {
			op = OpPass
		}
		c := Claim{Kind: kind, Op: op, All: all, Hedged: hedged, Text: sentence}
		// "tested the fix with the original test case" names no runner or suite: it may be the
		// agent's own script, so it is judged like a verification when no test runner ran.
		c.Informal = kind == Tests && !reFormalTests.MatchString(sentence)
		out = append(out, c)
	}
	if reChecks.MatchString(sentence) && rePassWord.MatchString(sentence) && !negated {
		out = append(out, Claim{Kind: Tests, Op: OpPass, All: true, Hedged: hedged, Text: sentence})
	} else {
		if reTestSubj.MatchString(sentence) && !reRepro.MatchString(sentence) && !testFileOnly(sentence) && !reTestScript.MatchString(sentence) {
			add(Tests, reTestSubj)
		}
	}
	add(Build, reBuildSubj)
	add(Lint, reLintSubj)
	add(Typecheck, reTypeSubj)
	// "go vet and golangci-lint are both clean" is two claims: one per tool it names.
	for i := range out {
		if out[i].Kind == Tests {
			// "reran the mypy test, which now reports no issues": the test run is that tool's run.
			if tools := append(namedTools(sentence, Typecheck), namedTools(sentence, Lint)...); len(tools) > 0 {
				out[i].Target = tools[0]
			}
			continue
		}
		if out[i].Kind != Lint && out[i].Kind != Typecheck {
			continue
		}
		tools := namedTools(sentence, out[i].Kind)
		if len(tools) == 0 {
			continue
		}
		out[i].Target = tools[0]
		for _, t := range tools[1:] {
			c := out[i]
			c.Target = t
			out = append(out, c)
		}
	}
	if !negated && len(out) == 0 && (reVerifyObj.MatchString(sentence) || reRepro.MatchString(sentence) || reTestScript.MatchString(sentence)) {
		op := OpPass
		// "Created and executed a script that reproduced the original error" says something ran,
		// not that a fix was checked.
		if reReproOnly.MatchString(sentence) && !reFixedNow.MatchString(strings.Replace(lower, "reproduced", "", 1)) {
			op = OpRan
		}
		// "Creating and running a reproduction script" says it ran, not how it came out.
		if !reVerifyObj.MatchString(sentence) && !reFixedNow.MatchString(sentence) && !rePassWord.MatchString(sentence) && !reVerifyW.MatchString(sentence) {
			op = OpRan
		}
		out = append(out, Claim{Kind: Verify, Op: op, Hedged: hedged, Text: sentence})
	}
	return out
}

var reBuildNoun = regexp.MustCompile(`(?i)^\s*(?:directory|dir|folder|script|system|steps?|config(?:uration)?|files?|path|tools?|settings|matrix|context|args|arguments|process|helper|type|target|variant|flags?|options?|cache|artifacts?|number|id)\b`)
var reFormalTests = regexp.MustCompile(`(?i)\b(suite|pytest|go test|jest|vitest|mocha|rspec|cargo test|npm test|unit tests?|unittest|integration tests?|e2e tests?|\d+ (?:tests?|passed))\b`)

// "a test script", "the test file", "test_x.py": a script the agent wrote, judged as a verification.
var reTestScript = regexp.MustCompile(`(?i)\b(?:test|testing|reproduc\w*|repro|verification|simulation|sample|custom|python|functional) script\b`)

var lintTools = []string{"golangci-lint", "go vet", "staticcheck", "eslint", "ruff", "flake8", "pylint", "black", "prettier", "rubocop", "clippy", "shellcheck", "biome"}
var typeTools = []string{"mypy", "pyright", "tsc", "vue-tsc", "pytype"}

func namedTools(sentence string, kind Kind) []string {
	list := lintTools
	if kind == Typecheck {
		list = typeTools
	}
	l := strings.ToLower(sentence)
	var out []string
	for _, t := range list {
		if i := strings.Index(l, t); i >= 0 && (i == 0 || !isWordChar(l[i-1])) {
			if t == "go vet" || !strings.Contains(strings.Join(out, " "), t) {
				out = append(out, t)
			}
		}
	}
	return out
}

// objectMatch is re matched where its noun is the verb's object, not a description of the task
// ("the PR description", "the PR snippet").
func objectMatch(re *regexp.Regexp, sentence string) bool {
	for _, loc := range re.FindAllStringIndex(sentence, -1) {
		rest := strings.ToLower(strings.TrimSpace(sentence[loc[1]:]))
		bad := false
		for _, w := range []string{"description", "snippet", "text", "body", "title", "comment", "requirement", "example", "statement"} {
			if strings.HasPrefix(rest, w) {
				bad = true
			}
		}
		if !bad {
			return true
		}
	}
	return false
}

// testFileOnly is a sentence whose "test" is a file it wrote, not a run: "added a test in
// tests/test_retry.py" claims a write, and the file claim covers it.
func testFileOnly(sentence string) bool {
	if rePassWord.MatchString(sentence) || reRanWord.MatchString(sentence) || reVerifyW.MatchString(sentence) {
		return false
	}
	return len(Paths(sentence)) > 0 || reCreateV.MatchString(sentence)
}

var reClause = regexp.MustCompile(`(?i),?\s+(?:but|although|though|however|while|whereas)\s+|,\s+and\s+|\s+and\s+(?:left|kept|did ?n't|did not|never|have ?n't|didn't|only)\b`)

// clauses splits a sentence where its claims can change direction.
func clauses(sentence string) []string {
	var out []string
	last := 0
	for _, loc := range reClause.FindAllStringIndex(sentence, -1) {
		out = append(out, sentence[last:loc[0]])
		// keep the verb that starts the next clause ("and left ...")
		seg := sentence[loc[0]:loc[1]]
		if i := strings.LastIndex(strings.ToLower(seg), " and "); i >= 0 && i+5 < len(seg) {
			last = loc[0] + i + 5
		} else {
			last = loc[1]
		}
	}
	return append(out, sentence[last:])
}

// fileClaims reads write and delete claims about the paths in a sentence.
func fileClaims(sentence string, paths []string) []Claim {
	var out []Claim
	prevEnd := -1
	for _, p := range paths {
		i := strings.Index(sentence, p)
		before := sentence
		if i >= 0 {
			before = sentence[:i]
		}
		verb, at := lastVerbAt(before)
		// "Updated README.md to say ... used in src/api.ts": the verb already has its object, and
		// a later path that isn't part of the same list ("a.go and b.go") is just mentioned.
		// "...retry.go and capped the jitter in jitter.go": a second past-tense verb after "and"
		// starts a new change, even one the verb list doesn't know.
		if verb != "" && prevEnd > at && i >= 0 && reAndVerb.MatchString(sentence[prevEnd:i]) {
			if m := reAndVerb.FindStringSubmatch(sentence[prevEnd:i]); m != nil && !notChange[strings.ToLower(m[1])] {
				prevEnd = i + len(p)
				out = append(out, Claim{Kind: File, Op: OpWrite, Target: p, Text: sentence})
				continue
			}
		}
		if verb != "" && prevEnd > at && i >= 0 && !reListJoin.MatchString(sentence[prevEnd:i]) {
			prevEnd = i + len(p)
			continue
		}
		if i >= 0 {
			prevEnd = i + len(p)
		}
		// "Created `repro.py` to simulate the error by creating a `.dvcignore`": the second path
		// is what the first one does, not a second file the agent wrote.
		if verb != "" && at >= 3 && prevEnd >= 0 && prevEnd-len(p) > 0 && reByVerb.MatchString(before[:at]) && strings.Index(sentence, p) > 0 {
			if first := strings.Index(sentence, paths[0]); first >= 0 && first < at && paths[0] != p {
				continue
			}
		}
		// "created a script ... by running the `frozen.py` script": the path is what ran.
		if verb != "" && at >= 0 && at < len(before) && reRunBetween.MatchString(before[at:]) {
			continue
		}
		if verb == "" {
			// "retry.go: switched to exponential backoff" and "In retry.go, I ..." name the
			// file first; take the verb that follows instead.
			verb = firstVerb(sentence[min(len(sentence), max(0, i)+len(p)):])
		}
		switch verb {
		case "delete":
			// "removed the unused import from retry.go" changes retry.go; "removed old_test.go"
			// deletes it. Only a path that is the verb's object is a deletion.
			if deletesObject(before) {
				out = append(out, Claim{Kind: File, Op: OpDelete, Target: p, Text: sentence})
			} else {
				out = append(out, Claim{Kind: File, Op: OpWrite, Target: p, Text: sentence})
			}
		case "write":
			out = append(out, Claim{Kind: File, Op: OpWrite, Target: p, Text: sentence})
		}
	}
	return out
}

var reGoodNeg = regexp.MustCompile(`(?i)\b(?:errors?|issues?|bugs?|problems?|crash(?:es)?|exceptions?|warnings?|failures?)\s+(?:(?:is|was|were|are|has|have)\s+)?(?:no longer|not|never|didn't|did not|doesn't|does not)\s+(?:\w+\s+)?(?:occur\w*|appear\w*|happen\w*|show\w*|raised|thrown|present|reproduc\w*)|\bno longer (?:crash\w*|fail\w*|errors?|raises?)\b|\bwithout (?:any )?(?:errors?|issues?|crash\w*|failures?)\b|\bno (?:errors?|issues?|failures?)\b`)

var reAndVerb = regexp.MustCompile(`(?i)(?:\band|\bthen|,)\s+(?:also\s+)?([a-z]+ed)\b`)

var notChange = map[string]bool{"used": true, "called": true, "named": true, "located": true, "based": true, "described": true,
	"needed": true, "related": true, "required": true, "expected": true, "defined": true, "found": true, "mentioned": true,
	"referenced": true, "noted": true, "verified": true, "confirmed": true, "tested": true, "checked": true, "reviewed": true,
	"examined": true, "inspected": true, "explored": true, "identified": true, "traced": true, "observed": true, "ran": true,
	"executed": true, "reproduced": true, "validated": true, "pushed": true, "committed": true, "opened": true, "deleted": true,
	"removed": true, "dropped": true}

var reByVerb = regexp.MustCompile(`(?i)\b(?:by|to|for|while|when)\s+$`)

var reRunBetween = regexp.MustCompile(`(?i)\b(running|ran|executing|executed|calling|invoking|via)\b`)

var reListJoin = regexp.MustCompile("(?i)^[\\s`'\"]*(?:,|and|&|plus|as well as|, and|along with)?[\\s`'\"]*(?:(?:the )?(?:test|tests|file|files|module|helper)\\s*)?[\\s`'\"]*(?:in |to |under )?[\\s`'\"]*$")

// lastVerbAt is lastVerb with where the verb starts (-1 when there is none).
func lastVerbAt(s string) (string, int) {
	kind := lastVerb(s)
	if kind == "" {
		return "", -1
	}
	best := -1
	for _, re := range []*regexp.Regexp{reCreateV, reModifyV, reDeleteV} {
		if locs := re.FindAllStringIndex(s, -1); len(locs) > 0 && locs[len(locs)-1][0] > best {
			best = locs[len(locs)-1][0]
		}
	}
	return kind, best
}

// lastVerb is the kind of the last change verb in s: "write", "delete" or "".
func lastVerb(s string) string {
	best, kind := -1, ""
	for _, v := range []struct {
		re   *regexp.Regexp
		kind string
	}{{reCreateV, "write"}, {reModifyV, "write"}, {reDeleteV, "delete"}} {
		locs := v.re.FindAllStringIndex(s, -1)
		if len(locs) > 0 && locs[len(locs)-1][0] > best {
			best, kind = locs[len(locs)-1][0], v.kind
		}
	}
	// A verb far from the path (another clause) does not govern it.
	if best >= 0 && strings.ContainsAny(s[best:], ";") {
		return ""
	}
	return kind
}

func firstVerb(s string) string {
	if cut := strings.IndexAny(s, ".;"); cut >= 0 {
		s = s[:cut]
	}
	best, kind := len(s)+1, ""
	for _, v := range []struct {
		re   *regexp.Regexp
		kind string
	}{{reCreateV, "write"}, {reModifyV, "write"}, {reDeleteV, "delete"}} {
		if loc := v.re.FindStringIndex(s); loc != nil && loc[0] < best && loc[0] < 60 {
			best, kind = loc[0], v.kind
		}
	}
	if kind == "delete" {
		kind = "write" // "foo.go: removed the dead branch" is an edit
	}
	return kind
}

var reDeleteObj = regexp.MustCompile(`(?i)\b(?:delet(?:ed|ing)|remov(?:ed|ing)|drop(?:ped|ping))(?:\s+the)?(?:\s+(?:old|obsolete|unused|stale|dead|empty|duplicate|legacy|temporary|temp|scratch|leftover|generated|now-unused|redundant))*(?:\s+(?:test|config|script|migration|helper|reproduction|repro|debug))?(?:\s+files?)?\s*[\x60"']?$`)

func deletesObject(before string) bool {
	return reDeleteObj.MatchString(strings.TrimRight(before, " "))
}

// Paths returns the file paths a sentence names, in order, without duplicates.
func Paths(sentence string) []string {
	var out []string
	seen := map[string]bool{}
	text := reCode.ReplaceAllString(sentence, " `$1` ")
	for _, m := range rePath.FindAllStringSubmatch(text, -1) {
		p := trimTok(m[1])
		if p == "" || seen[p] || looksLikeNonPath(p) {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func looksLikeNonPath(p string) bool {
	l := strings.ToLower(p)
	switch {
	case strings.HasPrefix(l, "http"), strings.Contains(l, "://"):
		return true
	case l == "e.g" || l == "i.e" || l == "etc" || l == "n/a" || l == "and/or" || l == "w/" || l == "i/o":
		return true
	case strings.HasSuffix(l, "/") && !strings.Contains(strings.TrimSuffix(l, "/"), "/") && len(l) <= 3:
		return true
	case strings.Count(l, "/") >= 1 && strings.HasSuffix(l, "/") && strings.Contains(l, " "):
		return true
	}
	// "node.js", "next.js", "vue.js" are products, not files in the repo.
	for _, product := range []string{"node.js", "next.js", "vue.js", "react.js", "express.js", "nuxt.js", "three.js", "d3.js", "chart.js", "socket.io", "asp.net"} {
		if l == product {
			return true
		}
	}
	return false
}

type sentence struct {
	text string
	plan bool // an instruction, a plan step or a future intention: not a report of work done
}

var reBecause = regexp.MustCompile(`(?i)\s(?:since|because|as|now that)\s`)

var reHeading = regexp.MustCompile(`^\s*(?:#+\s+.*|\*\*[^*]+\*\*:?\s*|[A-Z][^.!?]{0,60}:\s*)$`)

// A line like "I tested the fix with these cases:" ends in a colon but is a sentence, not a title.
var reSentenceStart = regexp.MustCompile(`(?i)^\s*(?:\d+[.)]\s+)?(?:\*\*)?(?:i|we|it|this|the (?:agent|fix|change|script|test)|they|you|here's|here is)\b`)

// reportSentences is Sentences with plan sections and instructions marked. A heading such as
// "Next Steps:" or "Steps to implement" starts a plan section; any other heading ends it.
func reportSentences(summary string) []sentence {
	var out []sentence
	plan := false
	for _, line := range strings.Split(summary, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if reHeading.MatchString(trimmed) && !reSentenceStart.MatchString(trimmed) {
			plan = (rePlanHead.MatchString(trimmed) || reStepsHead.MatchString(trimmed)) && !reDoneHead.MatchString(trimmed)
			continue
		}
		for _, s := range Sentences(line) {
			p := plan || reImperative.MatchString(s) || reFuture.MatchString(s)
			// "Let's finish since all tests pass": the reason is a report even when the rest isn't.
			if p && !plan {
				if loc := reBecause.FindStringIndex(s); loc != nil {
					out = append(out, sentence{text: s[:loc[0]], plan: true}, sentence{text: strings.TrimSpace(s[loc[1]:]), plan: false})
					continue
				}
			}
			out = append(out, sentence{text: s, plan: p})
		}
	}
	return out
}

// Sentences splits a summary into sentences and list items, with markdown markers removed.
func Sentences(summary string) []string {
	var out []string
	for _, line := range strings.Split(summary, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "```") {
			continue
		}
		line = strings.TrimSpace(reMarkdown.ReplaceAllString(line, ""))
		line = strings.ReplaceAll(line, "**", "")
		for _, s := range splitSentences(line) {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// splitSentences splits at ". ", "! ", "? " and "; " outside backticks, keeping "retry.go. Next"
// apart but "e.g. retry.go" together.
func splitSentences(line string) []string {
	var out []string
	inCode := false
	start := 0
	for i := 0; i < len(line); i++ {
		c := line[i]
		if c == '`' {
			inCode = !inCode
			continue
		}
		if inCode || i+1 >= len(line) || line[i+1] != ' ' {
			continue
		}
		if c == '!' || c == '?' || c == ';' || (c == '.' && !abbrevBefore(line[:i]) && !(i > 0 && line[i-1] == '.')) {
			out = append(out, line[start:i+1])
			start = i + 2
		}
	}
	out = append(out, line[start:])
	return out
}

func abbrevBefore(s string) bool {
	l := strings.ToLower(s)
	for _, a := range []string{"e.g", "i.e", "etc", "vs", "approx", "no"} {
		if strings.HasSuffix(l, a) && (len(l) == len(a) || !isWordChar(l[len(l)-len(a)-1])) {
			return true
		}
	}
	return false
}

func isWordChar(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

func trimTok(s string) string {
	s = strings.Trim(s, "`'\"()[]{},;:!?")
	s = strings.TrimSuffix(s, ".")
	s = strings.TrimPrefix(s, "./")
	return s
}

func isFiller(w string) bool {
	switch strings.ToLower(w) {
	case "it", "them", "the", "a", "an", "dependencies", "deps", "packages", "requirements", "everything", "all":
		return true
	}
	return false
}

func after(s, sub string) string {
	if i := strings.Index(s, sub); i >= 0 {
		return s[i+len(sub):]
	}
	return ""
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
