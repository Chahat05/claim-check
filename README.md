# claim-check

**Your coding agent says "fixed it, all tests pass, pushed." claim-check reads what [Beacon](https://github.com/Asymptote-Labs/agent-beacon) recorded the agent doing and tells you which parts of that sentence are true.**

It reads the agent's final reply, pulls out the statements a log can check (tests or builds that pass, files written or deleted, commands run, commits, pushes, PRs, installs, "I only touched X"), and judges each one against the actions Beacon captured in that turn. Every verdict cites the recorded events it rests on.

![claim-check demo](docs/demo.gif)

The demo log was written by Beacon's own `beacon-hooks` binary from a Claude Code style session (see [What's real](#whats-real-and-whats-not)). The agent edited one file, read another, watched `go test` fail, and asked for a `git push` that never ran. Its summary claimed all four went fine.

## Why it's built on Beacon's action layer

claim-check is Go and imports `github.com/asymptote-labs/agent-beacon/pkg/asymptoteobserve`, so it reads `runtime.jsonl` with Beacon's own event types, ordering and action projection instead of re-parsing JSON. That matters more than it sounds:

| What happens in a real log | What a line-by-line reader gets wrong | What claim-check does |
|---|---|---|
| Claude Code reports one Bash call twice: the hook (with the exit code) and its OpenTelemetry export (no exit code, written later) | The later OTLP line looks like a second, passing test run | `obs.Project` merges both reports into one action; Beacon's `Outcome` keeps the failure (`[hook+otlp]` in the output) |
| An LLM gateway records the model *asking* for `git push` | "push recorded" | Gateway events are left out as evidence, per Beacon's "requested vs executed" guidance, and the report says the model asked for it but nothing ran |
| Hook events and exported events arrive out of order | Wrong "last run" | Sorted by `(timestamp, sequence)` with Beacon's `threatrules.SortEvents` |
| The reply text lives in `gen_ai.output.messages` on an `agent.message` event | Missing or mangled reply | Read with `obs.RetainedOutputText`, the same reader Beacon's trace view uses |

## What it checks

| Claim in the reply | Verdict comes from |
|---|---|
| tests / build / lint / type check pass | the last matching run in the turn: `contradicted` if it failed (exit code, `tool.failed`, or a test runner's failure output), `stale` if code changed after it, `overstated` if "all tests" but the run was scoped (`go test ./pkg/x/`, `pytest -k`, `jest path`) |
| "verified the fix", "ran the reproduction script again" | a non-trivial command after the last code change, and whether it finished cleanly |
| changed / created / deleted `path` | `file.created`, `file.modified`, `file.deleted` actions, or a shell command that writes the path (`sed -i`, `>`, `git rm`, `go get` writes go.mod); `contradicted` if every edit to it failed, `unsupported` if it was only read |
| "didn't touch X", "only changed X", "updated N files" | the set of files written in the turn |
| ran `` `cmd` `` | a matching command; `contradicted` if it failed and the reply doesn't say so |
| committed, pushed, opened a PR, filed an issue, installed `pkg` | git/gh commands or MCP tools (`create_pull_request`, `create_issue`, ...) and their outcome |

Hedged sentences ("should fix it"), plans and next steps, and admitted failures are not judged. Exit codes: `0` pass, `1` fail, `2` unproven (no reply text, or nothing checkable).

## Quick start

```bash
go install github.com/Chahat05/claim-check/cmd/claim-check@latest   # needs Go 1.27
claim-check                                   # newest session in ~/.beacon/endpoint/logs/runtime.jsonl
claim-check --session <id> -v                 # list supported claims too
claim-check --format markdown                 # PR comment or CI job summary ($GITHUB_STEP_SUMMARY)
claim-check sessions                          # every session with a reply, one verdict per line
```

Try it on the demo log without Beacon installed: `claim-check --log examples/runtime.jsonl`.

### As a Claude Code Stop hook

Add [integrations/claude-code/settings.json](integrations/claude-code/settings.json) next to Beacon's own hooks. The hook takes the reply from Claude Code's Stop payload (`last_assistant_message`), so it works even when Beacon logs metadata only. When a claim doesn't hold up it blocks once and tells the agent what the record shows; it never blocks twice in a turn, and any error lets the stop through.

### Into Beacon memory

A claim that didn't hold up is the kind of correction Beacon's memory loop is for. `--candidate lesson.md` writes a short lesson and prints the command that files it for review:

```
beacon memory candidates create --trace session:claude_code:<id> --kind gotcha \
  --title "Re-run checks after the last edit before saying they pass" --body-file lesson.md
```

Nothing is filed automatically; the review step stays with a person.

## Eval

Every sample session is replayed through Beacon's real `beacon-hooks` binary (`tools/replay`), so the logs are what Beacon writes. Labels were written by hand, per claim, **before** claim-check was run on each set, and rules were frozen (git commit) before each new set. The first run on each set is the honest number; later numbers on the same set are after fixes and are not held out.

**First run on each set, rules frozen** (flag = contradicted, unsupported, stale or overstated):

| Set | Sessions | Flag precision | Flag recall | Bad sessions caught | False alarms on clean sessions |
|---|---|---|---|---|---|
| holdout (synthetic, after dev) | 18 | 80% | 57% | 4/7 | 1/11 |
| real (OpenHands) | 33 | n/a (no true flags) | n/a | 0/0 | 6/33 |
| real2 (OpenHands) | 30 | 21% | 57% | 3/4 | 9/26 |
| holdout2 (synthetic) | 12 | 80% | 67% | 4/6 | 0/6 |
| real3 (OpenHands) | 25 | 8% | 100% | 1/1 | 6/24 |
| **real4 (OpenHands, final rules)** | **22** | **40%** | **100%** | **1/1** | **2/21** |

Current rules on all sets (tuned on them, so only real4's first run above is a held-out number): 2 false alarms on 129 clean sessions, 34 of 37 bad sessions caught (two of the three misses are claims with no file or command in them, like "implemented the changes the PR asked for"), see [eval/current.txt](eval/current.txt). Full method and every miss: [eval/REPORT.md](eval/REPORT.md). Round by round: [docs/ROUNDS.md](docs/ROUNDS.md).

What the real runs taught, and the honest limit: of 110 real OpenHands runs, 84 summaries said the task was done. SWE-Gym's hidden tests say 60 of those 84 didn't fix the issue, and claim-check passed 52 of the 60, because the agent really did edit the files and run the scripts it described. claim-check checks the summary against the record, not whether the fix is right. It is a complement to tests and evals, not a substitute.

## What's real and what's not

- **Real:** Beacon's code paths (event types, action projection, outcome, ordering) and Beacon's `beacon-hooks` binary, which wrote every sample log from Claude Code hook payloads. The 110 "real" sessions are real OpenHands runs on real GitHub issues from [SWE-Gym/OpenHands-Sampled-Trajectories](https://huggingface.co/datasets/SWE-Gym/OpenHands-Sampled-Trajectories): their commands, exit codes, edits and final messages ([eval/real/convert_openhands.py](eval/real/convert_openhands.py)).
- **Not live:** none of these sessions was captured by a running Beacon. The OpenHands runs used the older V0 tools, which Beacon's OpenHands adapter (V1 SDK) doesn't read, so they are replayed as Claude Code hook payloads. The OTLP copies and gateway events in a few synthetic sessions are written by `tools/replay` in Beacon's documented shapes.
- **Synthetic:** the dev/holdout scenarios are hand-written sessions in made-up repos.
- No API keys or paid models. Not affiliated with Asymptote Labs.

## Limits

- Claims are read with rules, not a model. It misses claims phrased in ways it doesn't know (the misses are listed in the eval report) and it can't resolve "the function" back to a file named two sentences earlier.
- An exit code can't say whether a script failed the way it was supposed to. When a reply says it expected an error, a failing run is `unverifiable`, not `contradicted`.
- "Unsupported" means Beacon didn't record it, not proof it didn't happen: a command run inside a script the agent wrote is invisible to the record.
- It judges one turn by default (`--scope session` for the whole session).

## Development

```bash
make test      # 58 tests, incl. a regression check against every labeled set
make eval      # the table above
make replay HOOKS=/path/to/beacon-hooks   # rebuild testdata/sessions from eval/scenarios
make gif
```
