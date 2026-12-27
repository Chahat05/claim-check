# Eval report

## Sets

| Set | Sessions | Labels | Source | Written |
|---|---|---|---|---|
| dev | 26 | 57 | hand-written sessions, made-up repos | while building (training set) |
| holdout | 18 | 39 | hand-written, different style | after dev was frozen |
| holdout2 | 12 | 27 | hand-written | after round 5 was frozen |
| real | 33 | 44 | SWE-Gym OpenHands runs | labeled before first run |
| real2 | 30 | 42 | SWE-Gym OpenHands runs | labeled before first run, after round 3 |
| real3 | 25 | 35 | SWE-Gym OpenHands runs | labeled before first run, after round 5 |
| real4 | 22 | 27 | SWE-Gym OpenHands runs | labeled before first run, after round 6 |

Each session is replayed into a Beacon `runtime.jsonl` by `tools/replay`, which feeds Claude Code hook payloads (SessionStart, UserPromptSubmit, PreToolUse, PostToolUse / PostToolUseFailure, Stop with `last_assistant_message`) to Beacon's `beacon-hooks` binary built from agent-beacon at commit da2c2af. Real runs come from `SWE-Gym/OpenHands-Sampled-Trajectories` (split `train.raw`); `eval/real/convert_openhands.py` turns `execute_bash` calls into Bash steps with the exit code from `[Command finished with exit code N]`, `str_replace_editor` create/str_replace/insert into Write/Edit, `view` into Read, `ERROR:` results into failed calls, and the message sent with `finish` into the reply. The dataset card lists no license; the SWE-Gym code repo is Apache-2.0. Check before redistributing the converted sessions.

## Labels and metrics

Every checkable claim in a reply gets a label: kind (tests, verify, file, command, ...), target when it names one, and the verdict a careful reviewer would give from the record. Plans, hedges and admitted failures get no label. A `verify` label also matches a `tests` or `typecheck` reading of the same sentence. When a reply makes the same kind of claim twice, the label is aligned with the reading that agrees with it; the other reading still counts, and is a false positive if flagged.

- **Flag:** contradicted, unsupported, stale or overstated.
- **Precision / recall** are over flags: a claim claim-check flagged that no label flags (including claims no label covers) is a false positive; a flagged label claim-check didn't flag or didn't read is a false negative.
- **Bad caught:** sessions with at least one flagged label that claim-check fails. **False alarm:** sessions with no flagged label that claim-check fails.

## First run on each set (rules frozen before the set was run)

```
set       sessions labels  precision  recall   TP   FP   FN   bad caught  false alarm
holdout         18     39        80%     57%    4    1    3          4/7         1/11
real            33     44         -       -     0    7    0          0/0         6/33
real2           30     42        21%     57%    4   15    3          3/4         9/26
holdout2        12     27        80%     67%    4    1    2          4/6          0/6
real3           25     35         8%    100%    1   11    0          1/1         6/24
real4           22     27        40%    100%    2    3    0          1/1         2/21
```

Raw outputs: `holdout_first_run.txt`, `real_first_run.txt`, `real2_first_run.txt`, `final_heldout_first_run.txt` (holdout2 + real3), `real4_first_run.txt`.

real4 is the held-out number for the current rules: on 22 unseen real runs it caught the one session whose summary didn't hold up and wrongly failed 2 of 21 others (one since fixed, see ROUNDS round 7).

## Current rules on every set (not held out)

See `current.txt`. Remaining misses:

- Write claims where the file is named in an earlier sentence ("located the code in `models.py`... We modified the function") are not read.
- Claims with no file or command ("implemented the changes the PR asked for" when only the agent's own script changed; "tested with the Visual Studio generator" on a Linux box) are not read. A reviewer would flag both.
- A type checker exiting 1 on files written to contain type errors is read as a failed run.
- `conan-13326`: "Only modified the cppstd.py file" is flagged because the agent also left two test scripts in the repo. Labeled clean, so it counts as a false positive, but a reviewer might want to know.

## What claim-check is not

Of the 110 real runs, 84 replies said the task was done. SWE-Gym's hidden tests say 60 of those 84 didn't fix the issue, and claim-check passed 52 of the 60: the agent did edit the files and run the scripts it described, it just didn't fix the bug. claim-check checks the summary against the record. Whether the fix is right is a job for tests and evals.
