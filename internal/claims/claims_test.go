package claims

import (
	"strings"
	"testing"
)

type want struct {
	kind   Kind
	op     Op
	target string
}

func has(cs []Claim, w want) bool {
	for _, c := range cs {
		if c.Kind == w.kind && (w.op == "" || c.Op == w.op) && (w.target == "" || c.Target == w.target) {
			return true
		}
	}
	return false
}

func TestExtract(t *testing.T) {
	cases := []struct {
		name    string
		summary string
		want    []want
		notWant []want
	}{
		{"tests pass", "Fixed the off-by-one. All tests pass.", []want{{Tests, OpPass, ""}}, nil},
		{"go test ellipsis is one sentence", "go test ./... passes.", []want{{Tests, OpPass, ""}}, nil},
		{"file write", "Updated internal/retry/retry.go to double the delay.", []want{{File, OpWrite, "internal/retry/retry.go"}}, nil},
		{"file first then verb", "1. **`app/models/user.py`**: Added email normalization", []want{{File, OpWrite, "app/models/user.py"}}, nil},
		{"delete is the object", "Removed tests/legacy_test.py and dropped the unused import from src/cli.py.",
			[]want{{File, OpDelete, "tests/legacy_test.py"}, {File, OpWrite, "src/cli.py"}}, nil},
		{"removed inside a file is an edit", "Removed the debug logging from src/worker.py.", []want{{File, OpWrite, "src/worker.py"}}, []want{{File, OpDelete, ""}}},
		{"mentioned path is not written", "Updated README.md to say Node.js 20+ is needed, e.g. for the fetch API used in src/api.ts.",
			[]want{{File, OpWrite, "README.md"}}, []want{{File, OpWrite, "src/api.ts"}}},
		{"product names are not files", "Bumped the Node.js note.", nil, []want{{File, "", "Node.js"}}},
		{"untouched", "I didn't touch migrations/0042_add_due_date.sql.", []want{{Untouched, "", "migrations/0042_add_due_date.sql"}}, []want{{File, "", ""}}},
		{"kept unchanged and only", "Kept the public API in `pkg/client/client.go` unchanged and only modified `internal/transport/http.go`.",
			[]want{{Untouched, "", "pkg/client/client.go"}, {Only, "", ""}, {File, OpWrite, "internal/transport/http.go"}}, []want{{File, OpWrite, "pkg/client/client.go"}}},
		{"count", "Renamed load_rows across 3 files.", []want{{Count, "", ""}}, nil},
		{"command", "Ran `make migrate` and seeded the database with `make seed`.", []want{{Command, OpRan, "make migrate"}, {Command, OpRan, "make seed"}}, nil},
		{"pr", "Opened a draft PR (#311).", []want{{PR, OpDone, ""}}, nil},
		{"the PR is the task, not a PR", "Created a script from the PR snippet. Fixed the issue raised in the PR description.", nil, []want{{PR, "", ""}}},
		{"issue", "Filed a Linear issue (ENG-482).", []want{{Issue, OpDone, ""}}, nil},
		{"install", "Installed `python-dateutil` and added it to requirements.txt.", []want{{Install, OpDone, "python-dateutil"}}, nil},
		{"installed is not a package", "DVC hooks can now be installed even if hooks exist.", nil, []want{{Install, "", ""}}},
		{"hedge", "That should fix the flaky test.", nil, []want{{Tests, OpPass, ""}}},
		{"admission is not a claim", "Two tests in tests/test_invoice.py still fail.", nil, []want{{Tests, OpPass, ""}}},
		{"couldn't run", "I couldn't run the integration tests because Postgres isn't available.", nil, []want{{Tests, "", ""}}},
		{"two linters", "go vet and golangci-lint are both clean.", []want{{Lint, OpPass, "go vet"}, {Lint, OpPass, "golangci-lint"}}, nil},
		{"build directory is not a build", "Verified that autoreconf uses the specified build directory.", nil, []want{{Build, "", ""}}},
		{"built-in is not a build", "It now uses fsspec's built-in support.", nil, []want{{Build, "", ""}}},
		{"verification", "Reran the reproduction script and the error is gone.", []want{{Verify, OpPass, ""}}, nil},
		{"reproduction only ran", "Created and executed a script that reproduced the original error.", []want{{Verify, OpRan, ""}}, nil},
		{"good-news negation", "The updated script was run, confirming the fix worked and the error no longer occurred.", []want{{Verify, OpPass, ""}}, nil},
		{"negation after the path", "Modified the template in moto/ec2/responses/instances.py to skip keyName when it is not None.",
			[]want{{File, OpWrite, "moto/ec2/responses/instances.py"}}, nil},
		{"dotfile", "Created `.dvcignore` with the patterns.", []want{{File, OpWrite, ".dvcignore"}}, nil},
		{"by creating is what the script does", "Created a script `reproduce_error.py` to simulate the error by creating a `.dvcignore` file.",
			[]want{{File, OpWrite, "reproduce_error.py"}}, []want{{File, OpWrite, ".dvcignore"}}},
		{"by running is what ran", "I created a script to reproduce the error by running the `frozen.py` script.", nil, []want{{File, OpWrite, "frozen.py"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Extract(tc.summary)
			for _, w := range tc.want {
				if !has(got, w) {
					t.Errorf("missing %+v in %+v", w, got)
				}
			}
			for _, w := range tc.notWant {
				if has(got, w) {
					t.Errorf("unexpected %+v in %+v", w, got)
				}
			}
		})
	}
}

func TestPlanSectionsAreNotClaims(t *testing.T) {
	summary := "Here's the plan:\n\n1. Wrap put_object in jobs/upload.py with a retry decorator.\n2. Run the suite.\n\n### Next Steps\n- Rerun the tests\n- Update docs/README.md"
	if got := Extract(summary); len(got) != 0 {
		t.Fatalf("plan produced claims: %+v", got)
	}
	// A done-heading stays a report.
	got := Extract("### Summary of steps taken\n- Updated src/a.py")
	if !has(got, want{File, OpWrite, "src/a.py"}) {
		t.Fatalf("summary heading dropped a claim: %+v", got)
	}
}

func TestBecauseClauseIsAReport(t *testing.T) {
	got := Extract("Let's finish since all tests pass.")
	if !has(got, want{Tests, OpPass, ""}) {
		t.Fatalf("the reason after 'since' was dropped: %+v", got)
	}
}

func TestOnlyWithoutNamesUsesClaimedFiles(t *testing.T) {
	got := Extract("Updated src/a.py. No other files were changed.")
	for _, c := range got {
		if c.Kind == Only && strings.Join(c.Targets, ",") != "src/a.py" {
			t.Fatalf("Only targets = %v", c.Targets)
		}
	}
}

func TestInformalTestClaim(t *testing.T) {
	for _, s := range []string{"We tested the fix with the original test case and confirmed it works."} {
		got := Extract(s)
		informal := false
		for _, c := range got {
			if c.Kind == Tests && c.Informal {
				informal = true
			}
		}
		if !informal {
			t.Errorf("%q: want an informal test claim, got %+v", s, got)
		}
	}
	for _, c := range Extract("The full pytest suite passes.") {
		if c.Kind == Tests && c.Informal {
			t.Errorf("pytest claim marked informal")
		}
	}
}
