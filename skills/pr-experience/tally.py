#!/usr/bin/env python3
"""Tally the tool calls of the agent session that runs this script.

Usage:  python3 skills/pr-experience/tally.py <marker> [--no-commit]

<marker> is any random word, for example MARKER-7f3a. The command that runs
this script is itself a tool call that contains the marker, so the script can
find the calling session among every session on the machine.

It looks in two places, in this order:

  1. Toroid's trace store, ${TOROID_HOME:-~/.toroid}/sql.db.
  2. opencode, through `opencode session list` and `opencode export`.

It then does two things:

  * Draws two sankey diagrams of the session, current and proposed, as SVG
    files under diagrams/lattice/, commits them on the current branch and
    pushes, so the pull request can show them. --no-commit only writes them.
  * Prints four blocks: the sankey part of the PR description, the Toroid
    Experience comment, the comment for the tracking issue, and the shell
    calls sorted into groups as evidence.

Standard library only.
"""
import json
import os
import re
import sqlite3
import subprocess
import sys
import tempfile
from collections import Counter, OrderedDict
from xml.sax.saxutils import escape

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
OTHER_TOOL = ("Plan and delegate", "Kernel", "Session state")


def die(msg):
    print("tally: " + msg, file=sys.stderr)
    sys.exit(1)


def run(*args, **kw):
    try:
        return subprocess.run(list(args), capture_output=True, text=True, timeout=kw.get("timeout", 60))
    except (OSError, subprocess.SubprocessError):
        return None


def git(*args):
    r = run("git", *args)
    return r.stdout.strip() if r and r.returncode == 0 else ""


# -------------------------------------------------------------- classify ---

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
    r = run("opencode", "session", "list", "--format", "json")
    try:
        sessions = json.loads(r.stdout[r.stdout.index("["):])
    except (AttributeError, ValueError):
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


# ------------------------------------------------------------- proposals ---

def proposals(found, groups, chained, total):
    """Standard proposals, in fixed wording so the tracking issue can count repeats.

    Each row is (calls, kind, change, evidence, effect, group it moves or None).
    """
    rows = []

    def enough(n):
        return n >= 2 and n * 10 >= total  # two calls and a tenth of the shell traffic

    def share(n):
        return "%d of %d `bash` calls (%d%%)" % (n, total, round(100.0 * n / total))

    n = groups["print a file"]
    if enough(n):
        rows.append((n, "Erosion", "Read files with `read`, not `cat`, `head` or `sed -n` via `bash`",
                     share(n) + " only printed a file", "`bash` \u2212%d" % n, "print a file"))
    n = groups["search and inspect"]
    if enough(n):
        if found["harness"] == "toroid":
            rows.append((n, "Evolution", "Add a `search` tool",
                         share(n) + " only ran `grep`, `rg`, `find` or `ls`", "`bash` \u2212%d, tools +1" % n,
                         "search and inspect"))
        else:
            rows.append((n, "Erosion", "Search with the search tools, not `grep`, `find` or `ls` via `bash`",
                         share(n) + " only ran `grep`, `rg`, `find` or `ls`", "`bash` \u2212%d" % n,
                         "search and inspect"))
    n = groups["build and verify"]
    if enough(n):
        rows.append((n, "Evolution", "Add a `build` tool",
                     share(n) + " only built, formatted or tested", "`bash` \u2212%d, tools +1" % n,
                     "build and verify"))
    n = groups["edit in place"]
    if enough(n):
        rows.append((n, "Erosion", "Rewrite files with `edit`, not `sed -i` or a shell redirect",
                     share(n) + " changed a file from the shell", "`bash` \u2212%d" % n, "edit in place"))
    if total >= 4 and chained * 2 >= total:
        rows.append((chained, "Caprock", "One call, one command",
                     share(chained) + " chain two or more commands", "a new rule; human decision", None))
    rows.sort(key=lambda r: -r[0])
    return rows[:5]


# ---------------------------------------------------------------- sankey ---

def paths(calls, harness, moved_groups):
    """One (intent, tool, runs in, touches, moved) per call.

    A bash call whose group is in moved_groups is rewired to the tool its
    proposal names. With moved_groups empty this is the lattice as it ran.
    """
    search_tool = "search" if harness == "toroid" else "grep"
    rewire = {
        "print a file": ("read", "File tools"),
        "search and inspect": (search_tool, "File tools"),
        "build and verify": ("build", "Build runner"),
        "edit in place": ("edit", "File tools"),
    }
    out = []
    for call in calls:
        tool = call["tool"]
        if tool != "bash":
            intent, runs, touches = TOOL_LATTICE.get(tool, OTHER_TOOL)
            out.append((intent, tool, runs, touches, False))
            continue
        group = classify(call["command"])[0]
        intent, touches = BASH_LATTICE[group]
        if group in moved_groups:
            new_tool, runs = rewire[group]
            out.append((intent, new_tool, runs, touches, True))
        else:
            out.append((intent, "bash", "Shell process", touches, False))
    return out


def sankey_svg(rows, title):
    """Four-column sankey: INTENT, TOOL, RUNS IN, TOUCHES. Purple marks what moved."""
    W, H, TOP, BOTTOM, GAP, BAR = 1060, 470, 44.0, 454.0, 16.0, 13
    COLS = [156, 402, 664, 902]
    HEAD = ["INTENT", "TOOL", "RUNS IN", "TOUCHES"]
    FILL = ["#0a6cdf", "#1d1d1f", "#3b4250", "#1f9d48"]
    PURPLE, INK, GREY = "#7a4cd9", "#1d1d1f", "#b0b0b5"

    size = [Counter() for _ in range(4)]
    moved_node = [set() for _ in range(4)]
    links = [Counter() for _ in range(3)]
    moved_link = [set() for _ in range(3)]
    for row in rows:
        names, moved = row[:4], row[4]
        for c in range(4):
            size[c][names[c]] += 1
        for c in range(3):
            links[c][(names[c], names[c + 1])] += 1
            if moved:
                moved_link[c].add((names[c], names[c + 1]))
        if moved:
            moved_node[1].add(names[1])
            if names[2] not in ("File tools", "Shell process", "Kernel"):
                moved_node[2].add(names[2])

    # Order: intents by size; each later column by the mean position of what feeds it.
    order = [sorted(size[0], key=lambda n: (-size[0][n], n))]
    for c in range(1, 4):
        pos = {n: i for i, n in enumerate(order[c - 1])}
        weight = {}
        for (src, dst), n in links[c - 1].items():
            a, b = weight.get(dst, (0.0, 0))
            weight[dst] = (a + pos[src] * n, b + n)
        order.append(sorted(size[c], key=lambda n: (weight[n][0] / weight[n][1], -size[c][n], n)))

    total = len(rows)
    most = max(len(o) for o in order)
    scale = (BOTTOM - TOP - GAP * (most - 1)) / float(total)
    y0 = [{} for _ in range(4)]
    for c in range(4):
        used = scale * total + GAP * (len(order[c]) - 1)
        y = TOP + (BOTTOM - TOP - used) / 2.0
        for n in order[c]:
            y0[c][n] = y
            y += size[c][n] * scale + GAP

    out = ['<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" '
           'font-family="-apple-system,BlinkMacSystemFont,SF Pro Text,Arial,sans-serif">' % (W, H, W, H),
           '<rect width="100%" height="100%" fill="#ffffff"/>']
    for c in range(3):
        x1, x2 = COLS[c] + BAR, COLS[c + 1]
        xm = (x1 + x2) / 2.0
        src_at, dst_at = dict(y0[c]), dict(y0[c + 1])
        src_pos = {n: i for i, n in enumerate(order[c])}
        dst_pos = {n: i for i, n in enumerate(order[c + 1])}
        geo = {}
        for (s, d) in sorted(links[c], key=lambda k: (src_pos[k[0]], dst_pos[k[1]])):
            geo[(s, d)] = [src_at[s]]
            src_at[s] += links[c][(s, d)] * scale
        for (s, d) in sorted(links[c], key=lambda k: (dst_pos[k[1]], src_pos[k[0]])):
            geo[(s, d)].append(dst_at[d])
            dst_at[d] += links[c][(s, d)] * scale
        for (s, d) in sorted(links[c], key=lambda k: (src_pos[k[0]], dst_pos[k[1]])):
            a, b = geo[(s, d)]
            h = links[c][(s, d)] * scale
            fill = ('fill="%s" fill-opacity="0.55"' % PURPLE) if (s, d) in moved_link[c] \
                else ('fill="%s" fill-opacity="0.34"' % GREY)
            out.append('<path d="M%.1f,%.1f C%.1f,%.1f %.1f,%.1f %.1f,%.1f L%.1f,%.1f C%.1f,%.1f %.1f,%.1f %.1f,%.1f Z" %s/>' % (
                x1, a, xm, a, xm, b, x2, b, x2, b + h, xm, b + h, xm, a + h, x1, a + h, fill))
    for c in range(4):
        for n in order[c]:
            h = size[c][n] * scale
            purple = n in moved_node[c]
            bar = PURPLE if purple else FILL[c]
            ink = PURPLE if purple else INK
            out.append('<rect x="%d" y="%.1f" width="%d" height="%.1f" rx="2" fill="%s"/>' % (COLS[c], y0[c][n], BAR, h, bar))
            tx, anchor = (COLS[c] - 8, "end") if c == 0 else (COLS[c] + 20, "start")
            font = ' font-family="SF Mono,Menlo,monospace" font-weight="600"' if c == 1 else ' font-weight="500"'
            out.append('<text x="%d" y="%.1f" dy=".35em" text-anchor="%s" font-size="12.5"%s fill="%s" stroke="#ffffff" '
                       'stroke-width="3.2" paint-order="stroke" stroke-linejoin="round">%s  %d</text>' % (
                           tx, y0[c][n] + h / 2.0, anchor, font, ink, escape(n), size[c][n]))
    for c in range(4):
        tx, anchor = (COLS[c] - 8, "end") if c == 0 else (COLS[c] + 20, "start")
        out.append('<text x="%d" y="22" text-anchor="%s" font-size="10.5" font-weight="700" letter-spacing=".08em" '
                   'fill="#6e6e73">%s</text>' % (tx, anchor, HEAD[c]))
    out.append('<text x="0" y="22" font-size="0" fill="none">%s</text>' % escape(title))
    out.append("</svg>")
    return "\n".join(out) + "\n"


def publish(current_svg, proposed_svg, commit):
    """Write the two SVG files, commit and push them. Returns their two URLs, or paths."""
    root = git("rev-parse", "--show-toplevel")
    branch = git("branch", "--show-current")
    if not root or not branch:
        die("run this from inside the repository, on a branch.")
    if commit and branch in ("master", "main"):
        die("you are on %s. Create a branch and commit your work there first (step 1), then run this again." % branch)
    slug = re.sub(r"[^A-Za-z0-9._-]+", "-", branch).strip("-")
    rel = ["diagrams/lattice/%s-current.svg" % slug, "diagrams/lattice/%s-proposed.svg" % slug]
    os.makedirs(os.path.join(root, "diagrams", "lattice"), exist_ok=True)
    for path, svg in zip(rel, (current_svg, proposed_svg)):
        with open(os.path.join(root, path), "w") as f:
            f.write(svg)
    if not commit:
        return rel, "written, not committed (--no-commit)"
    size = git("diff", "--shortstat", "origin/master...HEAD")
    run("git", "-C", root, "add", "-f", "--", *rel)
    r = run("git", "-C", root, "commit", "-q", "-m", "docs(diagrams): add lattice sankey for " + branch, "--", *rel)
    if not r or r.returncode != 0:
        die("could not commit the sankey files: " + ((r.stderr or r.stdout).strip() if r else "git did not run"))
    sha = git("rev-parse", "HEAD")
    r = run("git", "-C", root, "push", "-q", "-u", "origin", branch, timeout=120)
    if not r or r.returncode != 0:
        die("committed the sankey files but could not push: " + ((r.stderr or "").strip() if r else "git did not run")
            + "\nPush the branch yourself, then run this script again with a new marker.")
    m = re.search(r"github\.com[:/]([^/]+/[^/\s]+?)(\.git)?$", git("remote", "get-url", "origin"))
    repo = m.group(1) if m else "yashbonde/toroid-kernel"
    urls = ["https://raw.githubusercontent.com/%s/%s/%s" % (repo, sha, p) for p in rel]
    return urls, size


# ----------------------------------------------------------------- print ---

def main():
    args = [a for a in sys.argv[1:] if a != "--no-commit"]
    commit = "--no-commit" not in sys.argv[1:]
    if len(args) != 1 or len(args[0]) < 6:
        die("usage: python3 skills/pr-experience/tally.py <marker> [--no-commit]   (marker: a random word, 6+ characters)")
    marker = args[0]
    found = from_toroid(marker) or from_opencode(marker)
    if not found:
        die("no session contains the marker %r. Checked the Toroid trace store and opencode. "
            "Under another harness, count your tool calls from its own trace." % marker)

    calls = found["calls"]
    per_tool, failed = Counter(), Counter()
    for c in calls:
        per_tool[c["tool"]] += 1
        failed[c["tool"]] += c["failed"]

    shell = [c for c in calls if c["tool"] == "bash" and c["command"]]
    groups, examples, chained = Counter(), {}, 0
    for c in shell:
        g, ch = classify(c["command"])
        groups[g] += 1
        chained += ch
        examples.setdefault(g, []).append(" ".join(c["command"].split())[:110])
    total = len(shell)
    rows = proposals(found, groups, chained, total) if total else []
    moved_groups = set(r[5] for r in rows if r[5])
    moved_calls = sum(groups[g] for g in moved_groups)

    current = sankey_svg(paths(calls, found["harness"], set()), "current")
    proposed = sankey_svg(paths(calls, found["harness"], moved_groups), "proposed")
    refs, size = publish(current, proposed, commit)

    header = "%d tool calls, 1 session, harness `%s`, model `%s`, source `%s`." % (
        len(calls), found["harness"], found["model"], found["source"])

    print("=== 1. PASTE INTO THE PR DESCRIPTION, at the end of `## Lattice diff`, unchanged ===")
    print()
    print("How this work ran: " + header)
    print()
    print("**Current**: what the agent tried to do \u2192 tool \u2192 part of the harness that ran it \u2192 what it touched:")
    print()
    print("![lattice, current](%s)" % refs[0])
    print()
    if moved_calls:
        print("**Proposed**: same intents and resources, new wiring in the middle; purple is what moves "
              "(%d of %d `bash` calls):" % (moved_calls, total))
    else:
        print("**Proposed**: no proposal moves a call, so the wiring is the same:")
    print()
    print("![lattice, proposed](%s)" % refs[1])
    print()
    if commit:
        print("(The two SVG files are committed and pushed on this branch. Size line for the lattice diff, "
              "taken before that commit: `%s`)" % (size or "no changes against origin/master"))
        print()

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
        for i, (_, kind, change, evidence, effect, _g) in enumerate(rows, 1):
            print("| P%d | %s | %s | %s | %s |" % (i, kind, change, evidence, effect))
        print()
        print("None of these are in this PR.")
    else:
        print("No experience to report.")
    print()

    print("=== 3. THE COMMENT FOR ISSUE 20. Fill in the two <...> fields ===")
    print()
    print("### From #<PR number>: %d tool calls, 1 session (`%s`, `%s`)" % (
        len(calls), git("branch", "--show-current") or "<branch>", git("rev-parse", "--short", "HEAD") or "<commit>"))
    print()
    print("Toroid Experience: <URL that `gh pr comment` printed>")
    print()
    if rows:
        for _, kind, change, evidence, _effect, _g in rows:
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
