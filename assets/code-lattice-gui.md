# Code Lattice: the GUI restructure

A Code Lattice diff for the work that moved `examples/webui` to `examples/gui`,
added the macOS client and embedded the web assets. It follows the
[Toroid case study](https://yashbonde.com/pages/code-lattice-toroid.html):
the structure this PR adds, then the traffic it generated, then what that
traffic suggests, then the lattice drawn before and after.

Every number below is read from Toroid's own trace store, `~/.toroid/sql.db`.
The window is every tool call whose arguments name `examples/gui`,
`examples/webui` or `Toroid.app`: 2 sessions between 26 Nov and 23 Dec 2026,
recorded on `drop-anthropic-add-background-bash` at `85787a6`.

Only counts are reproduced here. No prompts, file contents or command text.

## 1. What this PR adds

48 files, +3,428 / −737: 26 renames, 17 additions, 3 modifications, 2 deletions.
Most of the diff is movement. The lattice gains two nodes and rewires one.

| Node | Kind | Where | What it is |
|---|---|---|---|
| `ToroidCore` | New component | `examples/gui/macos/Sources/ToroidCore/` | 332 lines: `Client.swift` speaks the existing `/api/*` JSON + NDJSON surface, `Models.swift` mirrors the backend's Codable shapes. Moved no server code. |
| `ToroidApp` | New component | `examples/gui/macos/Sources/ToroidApp/` | 696 lines: `Backend.swift` spawns the Go binary on a free port and parses the launch line, `Chat.swift` / `Sidebar.swift` / `AgentBuilder.swift` / `ToroidApp.swift` are SwiftUI. |
| `web` | New component | `examples/gui/web/embed.go` | 7 lines: `//go:embed *.html *.js *.css *.svg *.txt`. Replaces the `embed` + `io/fs` pair that lived in `main.go`. |
| `backend` | Renamed | `examples/webui/main.go` → `examples/gui/backend/main.go` | Same handler set; imports `web.Files` instead of a local `fs.Sub`. |
| `gui` | Renamed | `examples/webui/` → `examples/gui/` | `*.go` → `backend/`, `static/` → `web/`; `frontend/` keeps its name. |
| `macos` | New build target | `Makefile` | Builds the Swift app and bundles the Go backend inside `Toroid.app`. |

What the new wiring looks like. The macOS client does not reuse the browser
client; both talk to the same loopback API, so `ToroidCore` is a second
consumer of `backend`, not a wrapper around `web`:

```mermaid
flowchart LR
    APP[ToroidApp<br/>SwiftUI]:::newcomp --> CORE[ToroidCore<br/>Client + Models]:::newcomp
    CORE -->|/api/* JSON + NDJSON| BE[gui/backend]:::comp
    BROW[Browser]:::comp -->|GET /| WEB[gui/web<br/>embedded assets]:::comp
    BE --> WEB
    BE --> DB[(~/.toroid/sql.db)]:::res
    BE --> LOOP[Toroid step loop]:::comp

    classDef newcomp fill:#efe6ff,stroke:#7a4cd9,color:#3d1f7a;
    classDef comp fill:#f6f6f8,stroke:#6e6e73,color:#1d1d1f;
    classDef res fill:#e7f6ec,stroke:#2f7d4a,color:#173d26;
```

`Backend.swift` is the only new coupling: it runs the built binary with
`-port 0`, reads the `Open Toroid  http://127.0.0.1:<port>/#<key>` line off
stdout, and passes host and launch key to `Client`. Quitting the app terminates
the child (`stop()` and `deinit`).

Three things this does not change: no new API route (`main.go`'s handler list is
byte-identical apart from the `web.Files` swap), no new store table (the
`webui_*` schema is untouched), and no change to `tools/`, the step loop, or
`ResolvePath`. That is why the five proposals in section 3 still apply to
`master`.

The one content change worth naming: `frontend/package.json` gains
`dompurify`, `katex`, `markdown-it-texmath` and `mermaid`, and
`frontend/package-lock.json` is regenerated (705 → 1,874 lines). The vendored
`web/editor.js` bundle is that same build.

## 2. What the traffic says

| | |
|---|---|
| Tool calls | 248 |
| Sessions | 2 |
| Model turns | 280 |
| Models | 2 (`glm-5p3`, one gateway route on `deepseek-v4p1-flash`) |
| Tools with traffic | 5 of 8 |
| Guard interventions | 8 (inspection 4, validation 2, completion 2) |
| Failed tool calls | 2 (0.8%) |

Calls per tool:

| Tool | Calls | Failed |
|---|---:|---:|
| `bash` | 194 | 0 |
| `multiedit` | 15 | 2 |
| `edit` | 15 | 0 |
| `read` | 13 | 0 |
| `write` | 11 | 0 |

`bash` carries 78% of the calls. That is the shape to change.

What `bash` ran, each call in one group (first match wins):

| Group | Calls | Share |
|---|---:|---:|
| Print file ranges (`sed -n`, `cat`, `head`, `tail`, `wc`) | 93 | 48% |
| Build and verify (`swift build`, `go build`, `go test`, `npm`) | 63 | 32% |
| Search and inspect (`rg`, `grep`, `ls`, `find`, `git`) | 21 | 11% |
| `sed -i` in-place edit | 10 | 5% |
| Other | 7 | 4% |

Two groups account for most of it, and the first two proposals move them.

## 3. The proposals

Each row is one pull request the erosion and evolution loop would open against
the eight tools. None of them is in this PR.

| # | Kind | Change | Evidence from traffic | Effect |
|---|---|---|---|---|
| P1 | Evolution | Add a `build` tool that runs the build and returns its diagnostics | 63 of 194 `bash` calls (32%) build or verify. 54 were `swift build`, 49 of them distinct, 31 piped through `tail`, 17 passing a 300 s timeout because the 120 s default is too short | `bash` −63, tools +1 |
| P2 | Erosion | Print file ranges with `read`, not `sed -n`, `cat`, `head` or `tail` | 93 `bash` calls (48%) only print part of a file. `read` already takes `offset`/`limit` and caps output at 12,000 characters | `bash` −93 |
| P3 | Erosion | Rewrite files with `edit`, not `sed -i` | 10 `bash` calls edited a file in place — the `//go:embed` pattern, `Package.swift`'s platform, a dropped import — with no exact-match check | `bash` −10 |
| P4 | Erosion | Fold `multiedit` into `edit`, one argument schema | Both failures in the window were `multiedit` returning `oldString not found`. `edit` takes `oldText` (`tools/edit.go`), `multiedit` takes `oldString` (`tools/multiedit.go`) | tools −1; argument schemas 2 → 1 |
| P5 | Caprock | One call, one command | 157 of 194 `bash` calls (81%) chain two or more commands with `&&` or `;` | a new rule; human decision |

Effects are projections: each moved `bash` call becomes one call to the
receiving tool. Together P1–P3 move 166 of 194 shell calls; P4 removes a tool
and P5 adds a rule, so the tool count stands still.

### P1 — Add a `build` tool

Today the model hand-writes the same pipeline and overrides the timeout:

```text
bash { command: "cd examples/gui/macos && swift build 2>&1 | tail -30", timeout: 300 }
```

Proposed:

```text
build { target: "gui/macos" }
→ the diagnostics block, capped like read
```

Rule: work the models repeat gets a typed tool with a bounded result and its
own events. Stays the same: the 12,000-character cap, the event log, the work
directory. The 17 explicit timeouts are evidence the `bash` default is wrong
for builds, not that this tool is unnecessary.

### P2 — Stop printing files through the shell

```text
bash { command: "sed -n 1,60p examples/gui/frontend/build.mjs; echo ---; ls examples/gui/web" }
```

```text
read { path: "examples/gui/frontend/build.mjs", offset: 1, limit: 60 }
```

No new structure: `read` exists. Reads through the shell skip its binary check
and its output cap, and look like any other command in the event log.

### P3 — `sed -i` is not an editor

```text
bash { command: "sed -i '' '/^\t\"io\\/fs\"$/d' examples/gui/backend/main.go && go build ./..." }
```

```text
edit { path: "examples/gui/backend/main.go", oldText: "\t\"io/fs\"\n", newText: "" }
```

Rule: one intent, one tool. `edit` refuses a replacement that does not match
exactly; `sed -i` silently does nothing, or matches somewhere else.

### P4 — Fold `multiedit` into `edit`

```text
edit      { path, oldText, newText }
multiedit { path, edits: [{ oldString, newString, replaceAll }] }
```

```text
edit { path, edits: [{ oldText, newText, replaceAll }] }
// one replacement = a list of one
```

Both failures in this window came back as `oldString not found` — the argument
name of the other tool. Stays the same: exact-match replacement, `replaceAll`,
a missing match still refused.

### P5 — One call, one command

```text
bash { command: "rg -n 'shift|send|enter' examples/webui/README.md; echo ---; sed -n 880,895p examples/webui/static/app.js" }
```

```text
→ refused, or split into one call per command
```

81% of shell calls carry more than one command. The schema describes the first
program; the output cap applies to the joined result; a guard that reasons
about tools sees one `bash`. This is a rule to place, not structure to remove,
so it is left to a person.

## 4. The lattice, before and after

Read left to right: what the model was trying to do, the tool it used, the part
of Toroid that ran it, and what it touched. The intents on the left and the
resources on the right do not change; only the wiring in the middle does.
Purple is what moves.

Current — [`diagrams/toroid-gui-lattice-current.mmd`](../diagrams/toroid-gui-lattice-current.mmd):

```mermaid
flowchart LR
    I_READ[Read files]:::intent --> T_BASH[bash 194]:::tool
    I_BUILD[Build and verify]:::intent --> T_BASH
    I_CHANGE[Change files]:::intent --> T_BASH
    I_SEARCH[Search and inspect]:::intent --> T_BASH
    I_CHANGE --> T_EDIT[edit 15]:::tool
    I_CHANGE --> T_MULTI[multiedit 15]:::tool
    I_READ --> T_READ[read 13]:::tool
    I_CHANGE --> T_WRITE[write 11]:::tool

    T_BASH --> C_SHELL[Shell process]:::comp
    T_EDIT --> C_FILES[File tools]:::comp
    T_MULTI --> C_FILES
    T_READ --> C_FILES
    T_WRITE --> C_FILES

    C_SHELL --> R_TOOL[Build toolchain]:::res
    C_SHELL --> R_WS[Workspace files]:::res
    C_FILES --> R_WS

    classDef intent fill:#e8f0fe,stroke:#315ea8,color:#172b4d;
    classDef tool fill:#f6f6f8,stroke:#6e6e73,color:#1d1d1f;
    classDef comp fill:#ececf0,stroke:#3b4250,color:#1d1d1f;
    classDef res fill:#e7f6ec,stroke:#2f7d4a,color:#173d26;
```

Proposed — [`diagrams/toroid-gui-lattice-proposed.mmd`](../diagrams/toroid-gui-lattice-proposed.mmd):

```mermaid
flowchart LR
    I_READ[Read files]:::intent --> T_READ[read 106]:::newtool
    I_BUILD[Build and verify]:::intent --> T_BUILD[build 63]:::newtool
    I_CHANGE[Change files]:::intent --> T_EDIT[edit 40]:::newtool
    I_SEARCH[Search and inspect]:::intent --> T_BASH[bash 28]:::tool
    I_CHANGE --> T_WRITE[write 11]:::tool

    T_READ --> C_FILES[File tools]:::comp
    T_EDIT --> C_FILES
    T_WRITE --> C_FILES
    T_BUILD --> C_BUILD[Build runner]:::newcomp
    T_BASH --> C_SHELL[Shell process]:::comp

    C_FILES --> R_WS[Workspace files]:::res
    C_BUILD --> R_TOOL[Build toolchain]:::res
    C_BUILD --> R_WS
    C_SHELL --> R_TOOL

    classDef intent fill:#e8f0fe,stroke:#315ea8,color:#172b4d;
    classDef tool fill:#f6f6f8,stroke:#6e6e73,color:#1d1d1f;
    classDef newtool fill:#efe6ff,stroke:#7a4cd9,color:#3d1f7a;
    classDef comp fill:#ececf0,stroke:#3b4250,color:#1d1d1f;
    classDef newcomp fill:#efe6ff,stroke:#7a4cd9,color:#3d1f7a;
    classDef res fill:#e7f6ec,stroke:#2f7d4a,color:#173d26;
```

What moves, and what does not:

| | Today | After |
|---|---:|---:|
| Tools | 8 | 8 |
| Tools with traffic | 5 | 5 |
| `bash` calls | 194 | 28 |
| Calls through a dedicated tool | 54 | 220 |
| Edit argument schemas | 2 | 1 |
| Guards | 5 | 6 (P5 adds one) |
| Store tables | 5 | 5 |
| Event kinds | 18 | 18 |

## 5. Caprock: what no proposal moves

Toroid's step loop already holds the shape. Every proposal above leaves these
as they are.

| Rule | Held in | Triggered here |
|---|---|---|
| Inspection guard: 8 turns without an edit | `steploop.go` | 4 |
| Validation guard: validation twice with no edit between | `steploop.go` | 2 |
| Completion guard: files changed without validation | `steploop.go` | 2 |
| Output cap: 12,000 characters per tool result | `tools/path.go` | shared |
| Work directory: relative paths resolve inside the session | `tools/path.go` | shared |

The store under the caprock, unchanged:

| Table | Holds |
|---|---|
| `traces` | one row per session |
| `spans` | one row per kernel; subagents share the trace |
| `events` | the append-only event log |
| `costs` | per-turn spend |
| `memories` | span-scoped notes |

One gap remains, and it is the same one the Toroid case study records:
`ResolvePath` expands `~/` and passes absolute paths through, so no rule bounds
where `write` may write. That case study's P5 covers it; it is not a change
here.

## 6. Why the proposals are docs only

The traffic was recorded on `drop-anthropic-add-background-bash` at `85787a6`.
That commit changed `examples/` and the `Makefile`; it did not change `tools/`,
the guards, or `ResolvePath`. `master` registers the same eight tools and the
same `ResolvePath`, so every proposal above applies to `master` unmodified.

A person accepts or rejects each one.
