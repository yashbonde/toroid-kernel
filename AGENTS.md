# Agent instructions

## Commits and pull requests

Before you commit or open a pull request, read
[skills/pr-experience/SKILL.md](skills/pr-experience/SKILL.md) in full and
follow it. Every pull request produces three things:

1. A PR description with `## Summary`, `## Lattice diff` (node table, wiring and
   two sankeys of how the work ran, current and proposed) and `## Validation`.
2. A comment on the PR that starts with `## Toroid Experience`: what your own
   tool traffic says Toroid should change, with counts from the trace.
3. A comment on the
   [tracking issue](https://github.com/yashbonde/toroid-kernel/issues/20) that
   links to that PR comment.

Commit subjects use Conventional Commits (`feat(cli): ...`). Never commit to
`master`.

Run `make install-skills` once to make the skill discoverable as
`pr-experience` in `~/.agents/skills`.
