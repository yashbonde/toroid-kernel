#!/usr/bin/env python3
"""Tally the tool calls of the agent session that runs this script.

Usage:  python3 skills/pr-experience/tally.py <marker>

<marker> is any random word, for example MARKER-7f3a. The command that runs
this script is itself a tool call that contains the marker, so the script can
find the calling session among every session on the machine.

It looks in two places, in this order:

  1. Toroid's trace store, ${TOROID_HOME:-~/.toroid}/sql.db.
  2. opencode, through `opencode session list` and `opencode export`.

It prints four blocks: the traffic sankey for the PR description, the Toroid
Experience comment, the comment for the tracking issue, and the shell calls
sorted into groups as evidence. Standard library only.
"""
import json
import os
import re
import sqlite3
import subprocess
import sys
import tempfile
from collections import Counter, OrderedDict

# First program of a shell segment -> group. Order of GROUPS is the print order.
GROUPS = OrderedDict([
    ("print a file", {"cat", "head", "tail", "wc", "nl", "less", "more", "bat"}),
    ("search and inspect", {"grep", "rg", "find", "ls", "tree", "fd", "pwd", "which", "stat", "file", "du"}),
    ("build and verify", {"go", "gofmt", "make", "swift", "npm", "npx", "node", "cargo", "pytest", "golangci-lint"}),
    ("edit in place", {"tee", "mv", "cp", "rm", "mkdir", "touch", "chmod", "patch"}),
    ("git and gh", {"git", "gh"}),
    ("trace and report", {"sqlite3", "opencode"}),
])
SKIP_WORDS = {"cd", "echo", "printf", "true", "export", "set", "sleep", "date", "test", "["}


# The lattice: intent -> tool -> runs in -> touches. A bash call takes its
# intent and what it touches from its group; every other tool from its name.
BASH_LATTICE = {
    "print a file": ("Read files", "Workspace files"),
    "search and inspect": ("Search and inspect", "Workspace files"),
    "build and verify": ("Build and verify", "Build toolchain"),
    "edit in place": ("Change files", "Workspace files"),
    "git and gh": ("Version control", "Repository and GitHub"),
    "trace and report": ("Trace and report", "Trace store"),
    "mixed": ("Mixed shell", "Workspace files"),
    "other": ("Other shell", "Workspace files"),
}
TOOL_LATTICE = {
    "read": ("Read files", "File tools", "Workspace files"),
    "edit": ("Change files", "File tools", "Workspace files"),
    "multiedit": ("Change files", "File tools", "Workspace files"),
    "write": ("Change files", "File tools", "Workspace files"),
    "apply_patch": ("Change files", "File tools", "Workspace files"),
    "grep": ("Search and inspect", "File tools", "Workspace files"),
    "glob": ("Search and inspect", "File tools", "Workspace files"),
    "list": ("Search and inspect", "File tools", "Workspace files"),
}


def lattice(calls):
    """Mermaid sankey of the calls: intent -> tool -> runs in -> touches."""
    a, b, c = Counter(), Counter(), Counter()
    for call in calls:
        tool = call["tool"]
        if tool == "bash":
            intent, touches = BASH_LATTICE[classify(call["command"])[0]]
            runs = "Shell process"
        else:
            intent, runs, touches = TOOL_LATTICE.get(tool, ("Plan and delegate", "Kernel", "Session state"))
        a[(intent, tool)] += 1
        b[(tool, runs)] += 1
        c[(runs, touches)] += 1
    lines = ["```mermaid", "---", "config:", "  sankey:", "    showValues: true", "---", "sankey-beta", ""]
    for flows in (a, b, c):
        for (src, dst), n in sorted(flows.items(), key=lambda kv: (-kv[1], kv[0])):
            lines.append("%s,%s,%d" % (src, dst, n))
        lines.append("")
    lines[-1] = "```"
    return "\n".join(lines)


def proposals(found, per_tool, groups, chained, total):
    """Standard proposals, in fixed wording so the tracking issue can count repeats."""
    rows = []

    def enough(n):
        return n >= 2 and n * 10 >= total  # two calls and a tenth of the shell traffic

    def share(n):
        return "%d of %d `bash` calls (%d%%)" % (n, total, round(100.0 * n / total))

    n = groups["print a file"]
    if enough(n):
        rows.append((n, "Erosion", "Read files with `read`, not `cat`, `head` or `sed -n` via `bash`",
                     share(n) + " only printed a file", "`bash` \u2212%d" % n))
    n = groups["search and inspect"]
    if enough(n):
        if found["harness"] == "toroid":
            rows.append((n, "Evolution", "Add a `search` tool",
                         share(n) + " only ran `grep`, `rg`, `find` or `ls`", "`bash` \u2212%d, tools +1" % n))
        else:
            rows.append((n, "Erosion", "Search with the search tools, not `grep`, `find` or `ls` via `bash`",
                         share(n) + " only ran `grep`, `rg`, `find` or `ls`", "`bash` \u2212%d" % n))
    n = groups["build and verify"]
    if enough(n):
        rows.append((n, "Evolution", "Add a `build` tool",
                     share(n) + " only built, formatted or tested", "`bash` \u2212%d, tools +1" % n))
    n = groups["edit in place"]
    if enough(n):
        rows.append((n, "Erosion", "Rewrite files with `edit`, not `sed -i` or a shell redirect",
                     share(n) + " changed a file from the shell", "`bash` \u2212%d" % n))
    if total >= 4 and chained * 2 >= total:
        rows.append((chained, "Caprock", "One call, one command",
                     share(chained) + " chain two or more commands", "a new rule; human decision"))
    rows.sort(key=lambda r: -r[0])
    return rows[:5]


def die(msg):
    print("tally: " + msg, file=sys.stderr)
    sys.exit(1)


def segment_group(seg):
    """Group of one shell segment (no && or ; inside), or None when it is filler."""
    seg = seg.strip()
    words = seg.split()
    while words and re.match(r"^[A-Za-z_][A-Za-z0-9_]*=", words[0]):
        words = words[1:]  # leading VAR=value
    if not words:
        return None
    prog = os.path.basename(words[0])
    if "tally.py" in seg:
        return "trace and report"
    if prog == "sed":
        return "edit in place" if re.search(r"\s-i\b|\s--in-place", seg) else "print a file"
    if prog in ("perl", "python", "python3", "awk", "ruby"):
        return "edit in place" if re.search(r"\s-p?i\b|open\(.*['\"]w", seg) else "other"
    if prog in ("cat", "echo", "printf") and re.search(r"(?<![0-9&])>{1,2}\s*[^&\s]", seg):
        return "edit in place"  # writes a file through a redirect
    if prog in SKIP_WORDS:
        return None
    for name, progs in GROUPS.items():
        if prog in progs:
            return name
    return "other"


def classify(command):
    """One group for a whole bash command, plus whether it chains commands."""
    body = re.sub(r"<<-?\s*['\"]?(\w+)['\"]?.*?\n\1\b", " ", command, flags=re.S)  # drop heredoc bodies
    parts = [p for p in re.split(r"&&|\|\||;|\n", body) if p.strip()]
    groups = []
    for part in parts:
        g = segment_group(part.split("|")[0])
        if g:
            groups.append(g)
    chained = len(groups) > 1  # `cd x && go test` is one command: cd and echo are filler
    if not groups:
        return "other", chained
    uniq = set(groups)
    if "trace and report" in uniq:
        return "trace and report", chained
    if len(uniq) == 1:
        return groups[0], chained
    return "mixed", chained


# ---------------------------------------------------------------- Toroid ---

def from_toroid(marker):
    home = os.environ.get("TOROID_HOME") or os.path.expanduser("~/.toroid")
    path = os.path.join(home, "sql.db")
    if not os.path.exists(path):
        return None
    db = sqlite3.connect("file:" + path + "?mode=ro", uri=True, timeout=10)
    rows = db.execute(
        "SELECT trace_id, max(ts) FROM events WHERE kind='PreToolUse' AND data LIKE ? GROUP BY trace_id ORDER BY 2 DESC",
        ("%" + marker + "%",)).fetchall()
    if not rows:
        return None
    trace = rows[0][0]
    calls = OrderedDict()
    for kind, data in db.execute(
            "SELECT kind, data FROM events WHERE trace_id=? AND kind IN ('PreToolUse','PostToolUse') ORDER BY ts, seq",
            (trace,)):
        p = json.loads(data).get("payload", {})
        cid = p.get("call_id")
        if kind == "PreToolUse":
            try:
                args = json.loads(p.get("args") or "{}")
            except ValueError:
                args = {}
            calls[cid] = {"tool": p.get("name", "?"), "command": args.get("command", ""), "failed": False}
        elif cid in calls:
            result = p.get("result")
            text = result if isinstance(result, str) else json.dumps(result)
            calls[cid]["failed"] = bool(re.search(r"(^|\n)Error: ", text or ""))
    models = [m for (m,) in db.execute("SELECT DISTINCT model FROM spans WHERE trace_id=? AND model!=''", (trace,))]
    return {"harness": "toroid", "session": trace, "model": ", ".join(models) or "unknown",
            "source": "trace store", "calls": list(calls.values())}


# -------------------------------------------------------------- opencode ---

def from_opencode(marker):
    try:
        out = subprocess.run(["opencode", "session", "list", "--format", "json"],
                             capture_output=True, text=True, timeout=60).stdout
        sessions = json.loads(out[out.index("["):])
    except (OSError, ValueError, subprocess.SubprocessError):
        return None
    cwd = os.path.realpath(os.getcwd())
    sessions.sort(key=lambda s: s.get("updated", 0), reverse=True)
    here = [s for s in sessions if os.path.realpath(s.get("directory", "")) == cwd]
    for s in here[:3] + [x for x in sessions if x not in here][:5]:
        try:
            # opencode truncates a long export written to a pipe, so export to a file.
            with tempfile.TemporaryFile("w+") as tmp:
                subprocess.run(["opencode", "export", s["id"]], stdout=tmp, stderr=subprocess.DEVNULL, timeout=60)
                tmp.seek(0)
                raw = tmp.read()
            data = json.loads(raw[raw.index("{"):])
        except (OSError, ValueError, subprocess.SubprocessError):
            continue
        if marker not in raw:
            continue
        calls, models = [], []
        for msg in data.get("messages", []):
            info = msg.get("info", {})
            if info.get("modelID") and info["modelID"] not in models:
                models.append(info["modelID"])
            for part in msg.get("parts", []):
                if part.get("type") != "tool":
                    continue
                state = part.get("state", {})
                meta = state.get("metadata") or {}
                failed = state.get("status") == "error" or meta.get("exit") not in (None, 0)
                calls.append({"tool": part.get("tool", "?"),
                              "command": (state.get("input") or {}).get("command", ""), "failed": failed})
        return {"harness": "opencode", "session": s["id"], "model": ", ".join(models) or "unknown",
                "source": "session export", "calls": calls}
    return None


# ----------------------------------------------------------------- print ---

def main():
    if len(sys.argv) != 2 or len(sys.argv[1]) < 6:
        die("usage: python3 skills/pr-experience/tally.py <marker>   (a random word, 6+ characters)")
    marker = sys.argv[1]
    found = from_toroid(marker) or from_opencode(marker)
    if not found:
        die("no session contains the marker %r. Checked the Toroid trace store and opencode. "
            "Under another harness, count your tool calls from its own trace." % marker)

    calls = found["calls"]
    per_tool, failed = Counter(), Counter()
    for c in calls:
        per_tool[c["tool"]] += 1
        failed[c["tool"]] += c["failed"]

    header = "%d tool calls, 1 session, harness `%s`, model `%s`, source `%s`." % (
        len(calls), found["harness"], found["model"], found["source"])

    print("=== 1. PASTE INTO THE PR DESCRIPTION, under `## Lattice diff`, unchanged ===")
    print()
    print("How this work ran: " + header[:-1] + ", read left to right as intent, tool, where it runs, what it touches.")
    print()
    print(lattice(calls))
    print()
    shell = [c for c in calls if c["tool"] == "bash" and c["command"]]
    groups, examples, chained = Counter(), {}, 0
    for c in shell:
        g, ch = classify(c["command"])
        groups[g] += 1
        chained += ch
        examples.setdefault(g, []).append(" ".join(c["command"].split())[:110])
    total = len(shell)
    rows = proposals(found, per_tool, groups, chained, total) if total else []

    print("=== 2. THE `Toroid Experience` COMMENT. Post it as it is; you may add rows of your own ===")
    print()
    print("## Toroid Experience")
    print()
    print(header)
    print()
    print("| Tool | Calls | Failed |")
    print("|---|---:|---:|")
    for tool, n in per_tool.most_common():
        print("| `%s` | %d | %d |" % (tool, n, failed[tool]))
    print()
    if rows:
        print("| # | Kind | Change | Evidence | Effect |")
        print("|---|---|---|---|---|")
        for i, (_, kind, change, evidence, effect) in enumerate(rows, 1):
            print("| P%d | %s | %s | %s | %s |" % (i, kind, change, evidence, effect))
        print()
        print("None of these are in this PR.")
    else:
        print("No experience to report.")
    print()

    def git(*args):
        try:
            return subprocess.run(["git"] + list(args), capture_output=True, text=True, timeout=20).stdout.strip()
        except (OSError, subprocess.SubprocessError):
            return ""

    print("=== 3. THE COMMENT FOR ISSUE 20. Fill in the two <...> fields ===")
    print()
    print("### From #<PR number>: %d tool calls, 1 session (`%s`, `%s`)" % (
        len(calls), git("branch", "--show-current") or "<branch>", git("rev-parse", "--short", "HEAD") or "<commit>"))
    print()
    print("Toroid Experience: <URL that `gh pr comment` printed>")
    print()
    if rows:
        for _, kind, change, evidence, _effect in rows:
            print("- [ ] **%s** (%s): %s" % (change, kind, evidence))
    else:
        print("No experience to report.")
    print()

    if total:
        print("=== 4. EVIDENCE. Read it, do not paste it ===")
        print()
        print("`bash` calls by group (%d in all, each call in one group):" % total)
        print()
        print("| Group | Calls | Share |")
        print("|---|---:|---:|")
        for g in list(GROUPS) + ["mixed", "other"]:
            if groups[g]:
                print("| %s | %d | %d%% |" % (g, groups[g], round(100.0 * groups[g] / total)))
        print()
        print("Failed calls: %s." % (", ".join("`%s` %d" % (t, n) for t, n in failed.items() if n) or "none"))
        print()
        print("Examples, at most three per group:")
        for g in list(GROUPS) + ["mixed", "other"]:
            for e in examples.get(g, [])[:3]:
                print("- %s: `%s`" % (g, e.replace("`", "'")))
    print()
    print("session `%s`. Calls made after this command are not counted." % found["session"])


if __name__ == "__main__":
    main()
