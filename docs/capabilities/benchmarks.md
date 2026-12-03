# Benchmarks

The eval suite ([`evals.md`](evals.md)) judges a change to shhh against shhh's
own cases. It cannot say how shhh compares with another coding agent, because
nobody else runs those cases. A public benchmark can: the same tasks, the
same verifiers, scores other harnesses publish.

## Terminal-Bench is the one shhh runs

Terminal-Bench 2.1 is 89 tasks, each a container image, an instruction and a
verifier script that decides pass or fail from what the container holds when
the agent stops. It is run by Harbor, a framework that starts each task's
container, hands an agent the instruction, and then runs the verifier in the
same container. Claude Code and Codex CLI publish their scores on it, which
is the comparison a person deciding whether to use shhh asks for.

shhh takes part as a Harbor "installed agent": the adapter copies a linux
shhh built from the checkout into the task container and runs the headless
coding agent there ([`headless.md`](headless.md)). The other shape Harbor
offers, an agent loop on the host driving the container from outside, would
measure a different program from the one people run.

## How a run is reproduced

The procedure, the inputs and the exact command are
[`bench/terminal-bench/README.md`](../../bench/terminal-bench/README.md). In
short: build the binaries, name a provider (a gateway profile file or a
built-in provider), the model and the host variable holding the key, and run
`harbor run` with the adapter on the tasks wanted. A collector turns the
finished job into one row per task.

## The settings a run is held to

- **Unattended and answered by flags.** Print mode with `--yes`: edits and
  commands are approved, and what the safety rules refuse in every mode is
  still refused and recorded. Nobody can answer a card in a trial, and a
  classifier per call would put a second model's cost and refusals into the
  measurement ([`approvals-and-safety.md`](approvals-and-safety.md)).
- **The shipped round cap**, stated explicitly, so a capped task reads as
  capped rather than failed.
- **The container is the containment.** Task images carry no bubblewrap, and
  a sandbox inside the container would need a container engine there; shhh's
  doctor reports the run as uncontained, which is the truth of it
  ([`containment.md`](containment.md#what-is-reported-is-what-is-in-force)).
- **The container is said to be disposable.** The adapter passes
  `--disposable` by default, so a task that deletes a build tree, changes a
  file outside its working directory or edits with `sed -i` is not refused
  what only a person could approve. A force push, `shhh trust`, the targets
  no session destroys, the deny mask, shhh's own files and what trust covers
  stay refused, and the setting is in each trial's record
  ([`headless.md`](headless.md#a-throwaway-machine-can-be-said-so)). A run
  without it is `--ak disposable=false`.
- **A spend cap per task.** Each trial is a fresh session with its own
  `provider.cost_cap_cents`, and a model the cap cannot price is refused
  before the run starts ([`providers.md`](providers.md#spend-can-warn-and-stop)).
- **The key travels by name.** It is read from the host's environment when
  the trial runs and given to the one process that runs shhh; a profile that
  holds a key, or a key variable the command mask would not hide
  ([`secrets.md`](secrets.md#the-names-that-do-not-travel)), is refused.

## What is not measured yet

- **No score.** Only the plumbing has run: a task with no key, a task driven
  by a scripted model, and the cap stopping a scripted run. No paid task has
  been run, so there is no pass rate, no cost per task and no round count to
  report.
- **One trial per task.** A score worth publishing needs several attempts per
  task; one run is a sample.
- **Emulated images.** The task images are `linux/amd64` only; on Apple
  silicon they run under emulation, which slows the verifiers, and would slow
  the agent's own builds and tests, so wall time on such a host is not
  comparable to a native one.
- **What the disposable setting buys.** How many tasks the refusals it lifts
  were costing, against a run with `--ak disposable=false`, is unmeasured.

## Where the facts about the harness came from

Read on 2 December 2026, against Harbor 0.27.0:

- https://docs.harborframework.com/agents/custom-agents.md: installed and
  external agents, and that a custom agent is named by import path.
- https://docs.harborframework.com/jobs/environment-variables.md: which
  variables reach the agent phase and which the verifier.
- https://docs.harborframework.com/jobs/run-a-job.md and `harbor run --help`:
  selecting a dataset and tasks by name.
- Harbor's own installed-agent base class and error classification, in the
  installed package: a non-zero exit is matched against error patterns and
  some classes skip grading or retry, which is why the adapter's exec always
  exits 0 and records shhh's status itself.
- `harbor dataset list`: the dataset is `terminal-bench/terminal-bench-2-1`,
  task names are `terminal-bench/<task>`.
- The registry manifests of the task images: each is a single `linux/amd64`
  image, with no arm64 variant.

## Related

- [`evals.md`](evals.md) — shhh's own cases, for judging a change
- [`headless.md`](headless.md) — the exit codes and the stream a trial records
- [`providers.md`](providers.md#a-gateway-is-a-provider-with-addresses-inside-it) — the gateway profile a run can take
