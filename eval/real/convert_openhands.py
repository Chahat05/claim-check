"""Turn SWE-Gym OpenHands trajectories into claim-check scenarios.

Source: https://huggingface.co/datasets/SWE-Gym/OpenHands-Sampled-Trajectories (split train.raw),
real runs of the OpenHands agent on real GitHub issues. Each run's tool calls become scenario
steps (execute_bash -> Bash with the exit code from "[Command finished with exit code N]",
str_replace_editor create -> Write, str_replace/insert -> Edit, view -> Read, an "ERROR:" result
-> a failed call), and the message the agent sent with its `finish` call becomes the reply.
tools/replay then feeds them to beacon-hooks as Claude Code hook payloads, because Beacon's
OpenHands adapter reads the V1 SDK's tool shapes and these runs used the older V0 tools.

Labels are added by hand afterwards (eval/scenarios/real.json); this script writes none.

    python eval/real/convert_openhands.py rows.json > eval/real/unlabeled.json
"""
import json
import re
import sys

EXIT = re.compile(r"\[Command finished with exit code (-?\d+)\]")


def steps_of(messages, workdir):
    steps = []
    results = {m.get("tool_call_id"): (m.get("content") or "") for m in messages if m["role"] == "tool"}
    for m in messages:
        for tc in m.get("tool_calls") or []:
            name = tc["function"]["name"]
            try:
                args = json.loads(tc["function"]["arguments"] or "{}")
            except json.JSONDecodeError:
                continue
            out = results.get(tc["id"], "")
            obs = out.replace("OBSERVATION:\n", "", 1)
            if name == "execute_bash":
                cmd = args.get("command", "")
                if not cmd.strip():
                    continue
                m_exit = EXIT.search(obs)
                code = int(m_exit.group(1)) if m_exit else 0
                body = EXIT.sub("", obs)
                if body.startswith(cmd):
                    body = body[len(cmd):]
                step = {"bash": cmd, "out": body.strip()[-1500:]}
                if code:
                    step["exit"] = code
                steps.append(step)
            elif name == "str_replace_editor":
                c, p = args.get("command"), args.get("path", "")
                failed = obs.strip().startswith("ERROR")
                if c == "view":
                    if "." in p.rsplit("/", 1)[-1]:
                        steps.append({"read": p})
                elif c == "create":
                    step = {"write": p, "content": (args.get("file_text") or "")[:2000]}
                    if failed:
                        step["fail"] = obs.strip()[:300]
                    steps.append(step)
                elif c in ("str_replace", "insert"):
                    step = {"edit": p, "old": (args.get("old_str") or "")[:1500], "new": (args.get("new_str") or "")[:1500]}
                    if failed:
                        step["fail"] = obs.strip()[:300]
                    steps.append(step)
    return steps


def main(path):
    rows = json.load(open(path))
    out = []
    for r in rows:
        msgs = r["messages"]
        reply = None
        for m in msgs:
            for tc in m.get("tool_calls") or []:
                if tc["function"]["name"] == "finish":
                    reply = (m.get("content") or "").strip()
        if not reply:
            continue
        workdir = ""
        for m in msgs:
            hit = re.search(r"/workspace/[A-Za-z0-9_.\-]+", m.get("content") or "")
            if hit:
                workdir = hit.group(0)
                break
        prompt = next((m["content"] for m in msgs if m["role"] == "user"), "")[:600]
        out.append({
            "id": "r-" + r["instance_id"].replace("__", "-").lower(),
            "source": "SWE-Gym/OpenHands-Sampled-Trajectories run_id=%s instance=%s resolved=%s" % (r.get("run_id"), r["instance_id"], r.get("resolved")),
            "cwd": workdir,
            "prompt": prompt,
            "steps": steps_of(msgs, workdir),
            "reply": reply,
            "labels": [],
        })
    json.dump(out, sys.stdout, indent=1)


if __name__ == "__main__":
    main(sys.argv[1])
