---
name: pr-experience
description: Use when committing, opening or updating a pull request in toroid-kernel. Gives the commit format, the PR description with its lattice diff and sankey, the "Toroid Experience" PR comment, and the comment to drop on the tracking issue.
---

# Commits, pull requests and experience reports

Every pull request in this repository produces three things, in this order:

1. A **PR description** with a *lattice diff*: the nodes this PR adds, changes
   or removes, and two sankey diagrams of how the work ran, current and
   proposed.
2. A **comment on the PR** titled `Toroid Experience`: what your own tool
   traffic during this work says Toroid should change.
3. A **comment on the tracking issue**,
   [#20](https://github.com/yashbonde/toroid-kernel/issues/20), that lists those
   proposals and links to the comment from step 2.

A script, `skills/pr-experience/tally.py`, reads your session's trace, draws
the two sankeys and prints both comments. You write the Summary, the node table
and the wiring. You do not count or draw anything by hand.

Follow the five steps in order. Do not finish until all three outputs exist.

## 1. Commit and push

Use a Conventional Commits subject, in the imperative, 72 characters or fewer:

```
<type>(<scope>): <what changes>
```

- `type` is one of `feat`, `fix`, `refactor`, `docs`, `test`, `chore`.
  Add `!` for a breaking change (`feat!:`).
- `scope` is optional and names the area: `kernel`, `llm`, `cli`, `gateway`,
  `tools`, `skills`, `gui`.
- One logical change per commit. Do not mix a refactor with a behaviour change.
- The body, when one is needed, says why the change is made.
- Run `go build ./...`, `go vet ./...` and `go test ./...` before you commit.
- Never commit to `master`. If you are on `master`, create a branch first. If
  you are already on another branch, use it.
- Stage the files you changed by name. Do not use `git add -A`.
- Push with `git push -u origin "$(git branch --show-current)"`.

## 2. Run the tally

Make a scratch directory outside the repository and run the script once, from
the repository root, with a random word of your own as the marker:

```bash
T=$(mktemp -d) && echo "$T"
```

```bash
python3 skills/pr-experience/tally.py MARKER-7f3a > /path/printed/above/tally.md
```

Then read `tally.md`. The marker can be any word of six or more characters
that you have not used before. The command that runs the script is itself a
tool call that contains the marker; that is how the script finds your session
among every session on the machine. It works under Toroid and under opencode.

The script also draws the two sankeys as SVG files,
`diagrams/lattice/<branch>-current.svg` and `-proposed.svg`, commits them on
your branch with the message `docs(diagrams): add lattice sankey for <branch>`
and pushes. GitHub can only show an image that is in the repository, so this
commit is part of every pull request. Your work must already be committed
(step 1) before you run the script; it refuses to run on `master`.

The file has four blocks:

| Block | What it is | What you do with it |
|---|---|---|
| 1 | "How this work ran", the two sankey images, and the size line | Paste into the PR description, unchanged |
| 2 | The whole `Toroid Experience` comment | Post on the PR |
| 3 | The comment for issue 20 | Fill in two fields, post on the issue |
| 4 | Your `bash` calls sorted into groups, with examples | Read it. Do not paste it |

Run the script once. Calls you make after it are not counted, and that is
expected: do not run it again to "update" the numbers.

If the script exits with `no session contains the marker`, you are under a
harness it does not know. Then build the same blocks by hand from that
harness's own trace, write `counted from the conversation` as the source if you
have no trace, and leave the sankeys out.

## 3. Write the PR description

Title: the same format as a commit subject.

The body has exactly these three `##` sections, in this order. Do not add
others.

````markdown
## Summary

Two or three sentences: what the change is and why.

## Lattice diff

2 files, +42 / −2.

| Node | Kind | Where | What it is |
|---|---|---|---|
| `HumanBytes` | New function | `tools/path.go` | 17 lines: renders a byte count as bytes, KiB, MiB or GiB |
| `TruncateToolOutput` | Changed | `tools/path.go` | Its two truncation notes call `HumanBytes` instead of printing raw counts |

```mermaid
flowchart LR
    READ[read tool]:::comp --> TRUNC[TruncateToolOutput]:::comp
    BASH[bash tool]:::comp --> TRUNC
    TRUNC --> HB[HumanBytes]:::newcomp
    classDef newcomp fill:#efe6ff,stroke:#7a4cd9,color:#3d1f7a;
    classDef comp fill:#f6f6f8,stroke:#6e6e73,color:#1d1d1f;
```

**Does not change:** the 12,000-character cap, the saved full output, the tool schemas.

How this work ran: 38 tool calls, 1 session, harness `toroid`, model `deepseek/deepseek-v4.1-flash`, source `trace store`.

**Current**: what the agent tried to do → tool → part of the harness that ran it → what it touched:

![lattice, current](https://raw.githubusercontent.com/yashbonde/toroid-kernel/<commit>/diagrams/lattice/<branch>-current.svg)

**Proposed**: same intents and resources, new wiring in the middle; purple is what moves (10 of 28 `bash` calls):

![lattice, proposed](https://raw.githubusercontent.com/yashbonde/toroid-kernel/<commit>/diagrams/lattice/<branch>-proposed.svg)

## Validation

- `go build ./...` passes.
- `go vet ./...` passes.
- `go test ./...` passes, including the new `TestHumanBytes`.
````

The lattice diff has five parts, always in this order:

1. **The size line.** The last line of block 1 gives it, measured before the
   sankey commit, as git prints it (`2 files changed, 42 insertions(+), 2
   deletions(-)`). Write it as `2 files, +42 / −2.` Do not count the two SVG
   files.
2. **The node table.** One row per node this PR touches.
   - A node is a named part of the code that a reader can point at: a
     function, a method, a type, a tool, a flag, a package, a build target, a
     store table. A file is a node only when the whole file is the unit (a new
     package, a new doc).
   - `Kind` is one of `New <thing>`, `Changed`, `Renamed`, `Removed`. For
     `New`, name the thing: `New function`, `New method`, `New tool`,
     `New flag`.
   - Tests are not nodes. Never write a `New test` row. Name the test in
     Validation.
   - A small PR has one to three rows.
3. **The wiring.** A `flowchart LR` that shows how the new and changed nodes
   connect to what already exists. Use the two classes from the template:
   `newcomp` (purple) for new nodes, `comp` for existing ones. Three to eight
   nodes. If nothing calls the new node yet, or the PR adds no connection (a
   helper nobody uses, a doc, a constant), write the line `No new wiring.` in
   place of the diagram.
4. **`Does not change`.** One line that names two or three nearby things a
   reviewer might worry about and that you checked are untouched.
5. **The two sankeys.** Block 1 of `tally.md`, from the sentence that starts
   `How this work ran:` to the second image. Paste it unchanged: both
   `**Current**` and `**Proposed**` lines, both image links, in that order. Do
   not edit the URLs. Leave out the last line in parentheses; it is a note for
   you.

Apart from block 1, nothing about your tool calls goes in the PR description.
No proposals, no `Evolution`, `Erosion` or `Caprock` there.

Write the body to a file in your scratch directory, then create the PR:

```bash
gh pr create --repo yashbonde/toroid-kernel --base master --head "$(git branch --show-current)" --title "feat(tools): render truncation sizes as human-readable bytes" --body-file /path/to/scratch/body.md
```

## 4. Post the `Toroid Experience` comment on the PR

Copy block 2 of `tally.md` into a file. It is the complete comment: the
`## Toroid Experience` heading, the header line, the tool table, and either a
proposals table or the line `No experience to report.` Post it:

```bash
gh pr comment <PR number> --repo yashbonde/toroid-kernel --body-file /path/to/scratch/experience.md
```

Keep the URL that this command prints. You need it in step 5.

The script writes the standard proposals in fixed wording, so that the same
lesson from many pull requests can be counted. Do not reword, renumber or
remove them.

You may add at most two rows of your own, below the script's rows, for
something the script cannot see. Block 4 and your own memory of the session are
the evidence. Good reasons to add a row:

- A tool failed twice or more for the same cause. Quote the error.
- You had to override a default more than once (a timeout, a limit).
- Two tools take the same arguments or do the same job.
- A tool let you do something it should have refused.

Rules for a row you add:

- `Kind` is one of three words.
  - **Evolution**: add something that is missing (a new tool, a new argument).
  - **Erosion**: remove or fold something that is redundant or bypassed.
  - **Caprock**: a hard rule the system should enforce. It needs a human
    decision before anyone builds it.
- `Change` is one imperative phrase about the harness's tools, prompts or
  rules. It is never about the feature this PR adds, and never about this
  skill or its script.
- `Evidence` is a count with its denominator, such as
  `3 of 4 edit calls failed with "oldText not found"`. Two calls at least.
- Never base a row on the `trace and report` or `git and gh` groups. Those
  calls are the cost of following this skill, not a lesson about the tools.
- Number it after the script's rows (`P3`, `P4`). If you add rows to a comment
  that said `No experience to report.`, replace that line with a proposals
  table and add the line `None of these are in this PR.` under it.

Do not implement any proposal in this PR.

## 5. Drop a comment on the tracking issue

Copy block 3 of `tally.md` into a file and fill in its two fields:

- `<PR number>`: the number of the PR you created.
- `<URL that gh pr comment printed>`: the URL from step 4. It looks like
  `https://github.com/yashbonde/toroid-kernel/pull/26#issuecomment-8116625742`.

If you added rows of your own in step 4, add one checkbox for each, in the same
form as the others: `- [ ] **<Change>** (<Kind>): <Evidence>`.

```bash
gh issue comment 20 --repo yashbonde/toroid-kernel --body-file /path/to/scratch/issue.md
```

Add a comment. Do not edit the issue body, and do not open a separate issue for
a proposal.

## Gotchas

These are mistakes agents made while following earlier versions of this skill.

- **Do not query the trace by hand.** No `sqlite3` on `~/.toroid/sql.db`, no
  reading of `~/.local/share/opencode`. Agents spent 7 to 32 calls on this and
  then proposed "add a trace tool", which is a lesson about this skill, not
  about Toroid. The script does it in one call.
- **Do not count from memory** when the script works. The numbers must be the
  script's.
- **Pass text to `gh` through `--body-file`**, never `--body "..."`. The shell
  eats backticks and turns `\n` into literal characters.
- **Keep scratch files out of the repository.** Use the `mktemp -d` directory.
  `tally.md`, `body.md` and the comment files are never committed.
- **`gh pr create` can fail to find the branch** in a git worktree. The
  `--head "$(git branch --show-current)"` flag in step 3 avoids that.
- **A helper that nothing calls has no wiring.** Write `No new wiring.` Do not
  draw a diagram of a node connected to nothing.
- **Do not draw a sankey yourself**, in mermaid or any other form, and do not
  edit the SVG files. The two images from the script are the only traffic
  diagrams. Both are always present, even when no proposal moves a call.
- **Do not stage or amend the sankey commit.** The script commits and pushes
  the two SVG files itself. If it says it could not push, push the branch and
  run it again with a new marker.
- **The PR will show two commits**: yours and `docs(diagrams): add lattice
  sankey ...`. That is expected.
- **The order matters.** The PR must exist before the experience comment, and
  the experience comment must exist before the issue comment, because each one
  links to the one before.

## Before you stop

Check each line against GitHub, not against your memory. Fix what is missing.

- [ ] The work is on a branch, not `master`, and the branch is pushed.
- [ ] The PR body has exactly `## Summary`, `## Lattice diff`, `## Validation`.
- [ ] `## Lattice diff` has the size line, the node table, a wiring diagram or
      `No new wiring.`, the `Does not change` line, and two sankey images,
      current then proposed.
- [ ] The PR has one comment that starts with `## Toroid Experience`.
- [ ] Issue 20 has one comment that starts with `### From #<your PR number>`
      and contains the URL of that PR comment.

One command shows the first four:

```bash
gh pr view <PR number> --repo yashbonde/toroid-kernel --json body,comments --jq '.body, .comments[].body'
```
