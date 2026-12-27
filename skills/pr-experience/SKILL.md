---
name: pr-experience
description: Use when committing, opening or updating a pull request in toroid-kernel. Gives the commit format, the PR description with its lattice diff, the "Toroid Experience" PR comment, and the comment to drop on the tracking issue.
---

# Commits, pull requests and experience reports

Every pull request in this repository produces three things, in this order:

1. A **PR description** that contains the *lattice diff*: what this PR adds to,
   changes in or removes from the structure of the code.
2. A **comment on the PR** titled `Toroid Experience`: what your own tool
   traffic during this work says Toroid should change.
3. A **comment on the tracking issue**,
   [#20](https://github.com/yashbonde/toroid-kernel/issues/20), that lists those
   proposals and links to the comment from step 2.

The lattice diff describes the change. The experience describes the tools you
used to make it. Keep them apart: nothing about your tool calls goes in the PR
description, and nothing about the change goes in the experience.

Follow the five steps in order. Do not finish until all three outputs exist.

## 1. Commit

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
- Never commit to `master`. Create a branch, commit there, push it.

## 2. Write the PR description

Title: the same format as a commit subject.

The body has exactly these three sections, in this order:

````markdown
## Summary

Two or three sentences: what the change is and why.

## Lattice diff

<files> files, +<added> / −<removed>.

| Node | Kind | Where | What it is |
|---|---|---|---|
| `Truncate` | New function | `tools/path.go` | 12 lines: cuts a tool result at a rune boundary |
| `read` | Changed | `tools/read.go` | Calls `Truncate` instead of slicing bytes |

```mermaid
flowchart LR
    READ[read tool]:::comp --> TRUNC[Truncate]:::newcomp
    BASH[bash tool]:::comp --> TRUNC
    classDef newcomp fill:#efe6ff,stroke:#7a4cd9,color:#3d1f7a;
    classDef comp fill:#f6f6f8,stroke:#6e6e73,color:#1d1d1f;
```

**Does not change:** the 12,000-character cap, the tool schemas, the event log.

## Validation

- `go build ./...` passes.
- `go vet ./...` passes.
- `go test ./...` passes.
````

Rules for the lattice diff:

- A **node** is a named part of the code that a reader can point at: a
  function, a type, a tool, a flag, a package, a build target, a store table.
  A file is not a node unless the whole file is the unit (a new package, a new
  doc).
- `Kind` is one of: `New <thing>`, `Changed`, `Renamed`, `Removed`. For `New`,
  name the thing: `New function`, `New tool`, `New flag`, `New build target`.
- One row per node this PR touches. A small PR has one to three rows. Tests are
  not nodes; mention them in Validation.
- The first line is taken from `git diff --stat origin/master...HEAD`. Do not
  count by hand.
- The diagram shows how the new and changed nodes connect to what already
  exists. Use the two classes from the template: `newcomp` (purple) for new
  nodes, `comp` for existing ones. Three to eight nodes. If the PR adds no
  connection (a doc, a constant), write `No new wiring.` and leave the diagram
  out.
- `Does not change` names two or three nearby things a reviewer might worry
  about and that you checked are untouched.

Create the PR with `gh pr create --base master --title "..." --body-file <file>`.
Write the body to a file first: a body passed on the command line loses its
backticks and newlines to the shell.

## 3. Collect the evidence

Tally the tool calls of the session that produced this work. Use real counts
from a trace. Never estimate, and never write a number you did not read from a
query.

### Under Toroid

The trace store is `${TOROID_HOME:-$HOME/.toroid}/sql.db`. It holds every
session on the machine, so first find your own. Run this command exactly, with
a random word of your own in place of `MARKER-7f3a`:

```bash
sqlite3 "${TOROID_HOME:-$HOME/.toroid}/sql.db" "SELECT DISTINCT trace_id FROM events WHERE kind='PreToolUse' AND data LIKE '%MARKER-7f3a%'"
```

The command is itself a tool call that contains the marker, so the one row it
returns is your trace id. Then, with that id in place of `<trace-id>`:

```bash
sqlite3 "${TOROID_HOME:-$HOME/.toroid}/sql.db" "SELECT json_extract(data,'$.payload.name') AS tool, count(*) FROM events WHERE kind='PreToolUse' AND trace_id='<trace-id>' GROUP BY tool ORDER BY 2 DESC"
```

```bash
sqlite3 "${TOROID_HOME:-$HOME/.toroid}/sql.db" "SELECT json_extract(json_extract(data,'$.payload.args'),'$.command') FROM events WHERE kind='PreToolUse' AND trace_id='<trace-id>' AND json_extract(data,'$.payload.name')='bash'"
```

The first gives calls per tool. The second lists every `bash` command; read it
and put each command in one group: *print a file*, *search and inspect*, *build
and verify*, *edit in place*, *git and gh*, *other*.

### Under another harness

Use the trace that harness keeps (its session export or its log) and name the
source in the report. If you cannot read a trace, count your tool calls from the
conversation, and write `counted from the conversation` as the source.

### What to look for

- A general tool doing one narrow job many times (`bash` that only runs `grep`).
- A dedicated tool that exists but was bypassed (`cat` instead of `read`).
- Two tools that take the same arguments or do the same job.
- A tool that failed, and the error it returned.
- A default you had to override (a timeout, a limit).
- Something the tools let you do that they should have refused.

## 4. Post the `Toroid Experience` comment on the PR

Write the comment to a file and post it with
`gh pr comment <number> --body-file <file>`. It has this shape:

```markdown
## Toroid Experience

<N> tool calls, 1 session, harness `<toroid | opencode | ...>`, model `<model>`,
source `<trace store | session export | counted from the conversation>`.

| Tool | Calls | Failed |
|---|---:|---:|
| `bash` | 14 | 0 |
| `read` | 6 | 0 |
| `edit` | 2 | 1 |

| # | Kind | Change | Evidence | Effect |
|---|---|---|---|---|
| P1 | Erosion | Print files with `read`, not `cat` via `bash` | 5 of 14 `bash` calls (36%) only printed a file | `bash` −5 |
| P2 | Evolution | Add a `search` tool | 4 of 14 `bash` calls (29%) only ran `grep` or `ls` | `bash` −4, tools +1 |

None of these are in this PR.
```

Rules:

- The first line of the comment is exactly `## Toroid Experience`.
- `Kind` is one of three words.
  - **Evolution**: add something that is missing (a new tool, a new argument).
  - **Erosion**: remove or fold something that is redundant or bypassed.
  - **Caprock**: a hard rule the system should enforce. It needs a human
    decision before anyone builds it.
- `Change` is one imperative phrase about Toroid's tools, prompts or rules. It
  must make sense to a reader who has not seen this PR. It is never about the
  feature this PR adds.
- `Evidence` is a count with its denominator, from the trace.
- `Effect` is what moves: calls taken off a tool, tools added or removed.
- At most five rows, strongest evidence first. Number them `P1`, `P2`, ...
- Do not implement the proposals. Report them only.
- A proposal needs at least two calls behind it. If nothing reaches that, keep
  the header line and the tool table, and write `No experience to report.` in
  place of the proposals table. Do not invent a row to fill the table.

## 5. Drop a comment on the tracking issue

Post one comment on issue 20 with
`gh issue comment 20 --body-file <file>`:

```markdown
### From #<PR number>: <N> tool calls, 1 session (`<branch>`, `<short commit>`)

Toroid Experience: <URL of the comment from step 4>

- [ ] **<Change>** (<kind>): <Evidence>
- [ ] **<Change>** (<kind>): <Evidence>
```

- One checkbox per row of your proposals table, same wording.
- `gh pr comment` prints the URL of the comment it created. Use that URL.
- Add a comment. Do not edit the issue body: two agents that edit the body at
  the same time overwrite each other.
- When there is no experience to report, still post the heading line and the
  link, followed by `No experience to report.`
- Do not open a separate issue for each proposal.

## Before you stop

Check each line. Fix what is missing.

- [ ] The work is on a branch, not `master`, and the branch is pushed.
- [ ] The PR body has `## Summary`, `## Lattice diff`, `## Validation`, and
      nothing about your tool calls.
- [ ] The PR has a comment that starts with `## Toroid Experience`.
- [ ] Issue 20 has a comment that links to that PR comment.
- [ ] Every number in the experience came from a query or a count you made.
