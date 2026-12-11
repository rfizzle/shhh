---
name: testing
description: Use this skill when adding, changing, debugging, or running shhh tests and quality gates, especially when a test needs HTTP, a subprocess, a clipboard, a listener, an operating-system sandbox, or a constrained agent session. It chooses the hermetic, contract, or integration tier and the fixture pattern that keeps results repeatable. Do not use it for product documentation or visual TUI inspection alone; use the documentation or tui-drive skill for those.
---

# Testing shhh

Start by classifying the evidence the change needs. A test belongs to exactly
one execution tier; do not make a session gate discover a host prerequisite by
failing after it starts.

| Tier | Purpose | Where it runs |
|---|---|---|
| Hermetic | Ordinary behaviour and failure handling | Default package tests and contained quality suites |
| Contract | A real loopback service or host executable boundary | `make test-contract` on a listener-capable host |
| Integration | The operating-system containment mechanism itself | `make test-integration` on its supported runner |

## Hermetic tests

Keep the default suite inside the session boundary. Use `t.TempDir` for files,
`t.Setenv` for process configuration, and a controllable command or transport
at the seam instead of a host service.

- For an HTTP peer that is only a test fixture, use `internal/testhttp`; do not
  start an `httptest` server or bind a TCP port.
- Pass its client through the existing client seam. A test must not replace the
  production dialer merely to reach a fake endpoint.
- For a host command such as the clipboard helper, substitute the command at
  the package's test seam and restore it with `t.Cleanup`.
- A contained quality suite declares `require_containment`. It must not depend
  on a listener, clipboard, container engine, host daemon, outside network, or
  a writable shared build cache.

The quality runner gives Go checks a private build cache and invokes `make
test`, which clears provider, palette, and executable Git-hook environment
state. Every Make check runs under that one environment, so vet, lint,
formatting, and documentation generation inherit the same environment and
private tool-cache location whether a person or the gate runs them. When driving Go directly in a restricted shell, point
`GOCACHE` at a fresh writable
directory and pass `-mod=readonly`; do not weaken containment just to reuse a
host cache or permit a module-cache write.

Point `TMPDIR` at a scratch directory outside the checkout. Git looks for a
repository by walking up from where it runs, so a test that runs git in a
bare `t.TempDir()` and expects "not a repository" finds the checkout when the
temp root sits inside it, and a test that commits there commits to your
branch. `make` sets `GIT_CEILING_DIRECTORIES` to the temp root, in both its
plain and link-resolved spelling, and a bare `go test` gets the same from a
blank import of `internal/hostgit/hostgittest`. A test package that runs git
has to carry that import in one of its test files; a test in `hostgittest`
fails for a package that does not. A scratch directory kept in the checkout
(`.tmp/`) is ignored by `.gitignore`.

A test never resolves the person's data directory. A contained shhh session
gives the commands it runs a `TMPDIR` under `<data directory>/tmp/<pid>`, and
shhh's readers refuse every path under the data directory, so a test binary
that takes the real one sees every `t.TempDir()` path refused (or, where a
caller swallows the refusal, silently skipped). `make` pins `XDG_DATA_HOME`
to `$TMPDIR/shhh-test-data`, and a bare `go test` gets the same from a blank
import of `internal/storage/datadir/datadirtest`, which leaves alone an
`XDG_DATA_HOME` that is not an ancestor of the temp root. A package whose
tests hand a temp path to a reader carries that import in one test file; a
test that pins its own with `t.Setenv` still wins. Which packages need it
cannot be scanned for, so reproduce a session without one: `D=$(mktemp -d);
mkdir -p $D/shhh/tmp/1; XDG_DATA_HOME=$D TMPDIR=$D/shhh/tmp/1 go test ./...`
and every package that fails with "is under shhh's own data directory" wants
the import.

## Contract and integration tests

Use a contract test only when the fact being proved is the real boundary:
binary-to-provider traffic, telemetry export, fixture-site fetching, report
serving, loopback behaviour, or an OS service. Put it in a file with
the `contract` build tag — the tag, not an environment variable, so the file
is not compiled into the hermetic tier at all — and fail clearly when the
selected host cannot provide the prerequisite. Run it through `make
test-contract`; it is intentionally not evidence from a contained session.
`make vet` reads the tag, so the file still has to compile in the gate.

Put containment-specific checks behind the `integration` build tag and run
them with `make test-integration`. A missing supported mechanism fails that
selected runner. A platform where the mechanism cannot exist may skip, but the
skip is never a green substitute for the selected runner.

Continuous integration runs the contract and integration targets in dedicated
jobs. Do not add either target to a contained suite or use a prepared CI host
as a reason to relax the session boundary.

## Sibling modules

The provider plumbing lives in `github.com/rfizzle/llm` and the generic agent
packages in `github.com/rfizzle/agentcore`, siblings at `../llm` and
`../agentcore`. While a change spans one of them, an untracked `go.work` at the
checkout or worktree root (`go 1.26.12`, `use .`, then `use` the absolute path
of each sibling) joins them; the path is absolute because a worktree under
`.claude/worktrees/` sits at a different depth. Never commit it.

An item that changes a sibling commits and tags it there; the person pushes the
sibling and its tag before pushing shhh. Without `go.work` the build resolves
the pinned tag, so a symptom that a sibling's new symbol is missing means the
workspace file is absent.

## Before finishing

1. Run the narrow package test with a private `GOCACHE` when the shell is
   constrained.
2. Run `make docs-check` after changing testing guidance.
3. Run the relevant contract or integration target only when the host can
   satisfy its declared prerequisite.
4. Keep a fixture migration and its production seam in the same reviewable
   change; do not silently hide a real-boundary test in the default suite.
