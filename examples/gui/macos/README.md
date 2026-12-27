# Toroid macOS native app

A native macOS client (SwiftUI, no webview) for the Toroid GUI backend.
It spawns the Go backend from `examples/gui/backend` as a child process on a
free port and talks to its JSON + NDJSON API directly.

## Layout

- `Sources/ToroidCore` — API client and Codable models mirroring
  `examples/gui/backend` (chats, turns, streaming frames).
- `Sources/ToroidApp` — the SwiftUI app: sidebar, chat transcript with
  streaming, composer, backend process supervision.

## Build and run

```sh
# 1. build the Go backend next to the app binary
CGO_ENABLED=0 go build -trimpath -o examples/gui/macos/.build/release/toroid-backend ./examples/gui/backend

# 2. build and run the app
cd examples/gui/macos
swift build -c release
.build/release/ToroidApp
```

The app looks for `toroid-backend` beside its own executable, launches it with
`-port 0`, parses the printed `Open Toroid  http://127.0.0.1:<port>/…` line,
and connects. It shares `~/.toroid/sql.db` (honoring `TOROID_HOME`) with the
web client, so chats created in either UI appear in both.

## Status / scope

Phase 1 native client:

- chat list (pins, streaming indicator, unseen-replies dot)
- transcript with streamed replies, tool calls and their output, passage comments
- composer with send/stop, Cmd+N new chat
- backend lifecycle: spawned with the app, terminated on quit

Not yet ported from the web client: split panes, agent builder, attachment
previews, fork/rename UI, spend/context bars, reconnect-to-running-reply on
relaunch (a reopened chat refetches history instead of rejoining the stream).
