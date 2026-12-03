# Terminal-Bench with shhh

How to run Terminal-Bench 2.1 against shhh's headless coding agent, from this
checkout. Why it exists and what it does not yet measure is
[`docs/capabilities/benchmarks.md`](../../docs/capabilities/benchmarks.md).

| File | What it is |
|---|---|
| `build.sh` | Builds `shhh-linux-amd64` and `shhh-linux-arm64` from this checkout into `.cache/terminal-bench/bin/`, with the release's flags |
| `shhh_agent.py` | The Harbor adapter: an installed agent that copies the binary into the task container and runs `shhh code -p` there |
| `shhh_collect.py` | One row per trial of a finished job: pass or fail, wall time, shhh's exit, rounds, tokens, cost, transcript path |
| `scripted-replies.txt` | A scripted model's replies for a run that costs nothing |
| `scripted-priced.toml` | A profile pointing that scripted model at a high price, to watch the spend cap stop a run at no cost |

## What you need

- Docker, `uv`, Go. Harbor itself: `uv tool install harbor` (read with
  Harbor 0.27.0).
- The task images are `linux/amd64` only. On Apple silicon they run under
  emulation (Rosetta through Docker Desktop or OrbStack); the agent half of a
  trial is unaffected, but a verifier that installs its test dependencies is
  slow (about three minutes for one task here).

## Procedure

```sh
bench/terminal-bench/build.sh                     # the binaries the containers run
uv tool install harbor                            # once
docker pull --platform linux/amd64 alexgshaw/fix-git:20260403   # one per task, so a slow pull is seen
```

A run is `harbor run` with this directory on `PYTHONPATH` and the adapter
named by import path. Every input the adapter takes is an `--ak name=value`:

| `--ak` | Default | What it does |
|---|---|---|
| `profile` | none | Host path of a gateway profile (the `providers.toml` form). Copied into the container's shhh config at run time. Refused if any block holds a literal `api_key` or a credential header |
| `provider` | the profile's name, when it holds one | `--provider` and `provider.default` |
| `key_env` | every `api_key_env` the profile names | Name of the host variable holding the key. Its value is read when the trial runs and given to the one process that runs shhh; it is never written to a file |
| `max_rounds` | 150 | `--max-rounds` |
| `disposable` | true | `--disposable`: the container is the containment, so flagged commands are answered by `--yes` and the scope is the whole filesystem (see below) |
| `cost_cap_cents` | 500 | `provider.cost_cap_cents` in the container's config; must be above 0 |
| `cost_warning_cents` | 400 | `provider.cost_warning_cents` |
| `add_dirs` | none | Comma-separated `--add-dir` values |
| `grace_sec` | 90 | shhh is interrupted this many seconds before the task's agent timeout, so it saves its conversation and its record is exported |
| `scripted_replies` | none | Run against `scripts/tui/fakeprovider.py` inside the container instead of a provider |
| `bin_dir` | `.cache/terminal-bench/bin` | Where `build.sh` wrote the binaries |

`-m` is the model. With a profile, the model must be declared in it with a
price: the adapter asks the container's own shhh (`shhh providers --json`)
and refuses a model the spend cap could not stop.

A five-task run through a gateway profile, the key in `GATEWAY_API_KEY` on
the host (any name ending in `_KEY`, `_SECRET` or `_TOKEN`):

```sh
PYTHONPATH=bench/terminal-bench harbor run \
  -d terminal-bench/terminal-bench-2-1 \
  -i terminal-bench/fix-git -i terminal-bench/cobol-modernization \
  -i terminal-bench/overfull-hbox -i terminal-bench/openssl-selfsigned-cert \
  -i terminal-bench/nginx-request-logging \
  -a shhh_agent:ShhhAgent -m "$MODEL" \
  --ak profile="$HOME/.config/shhh/providers.toml" --ak cost_cap_cents=500 \
  -k 1 --max-retries 0 -n 1 -o .cache/terminal-bench/jobs --job-name smoke -y
python3 bench/terminal-bench/shhh_collect.py .cache/terminal-bench/jobs/smoke
```

Jobs, downloaded tasks and binaries all live under `.cache/terminal-bench/`,
which git ignores. `harbor view .cache/terminal-bench/jobs` browses them.

### The five smoke tasks and why

All five are CPU-only, need no GPU, and have images of 160 MB or less; four
are the dataset's "easy" tasks or its shortest "medium" ones, chosen to cover
different kinds of terminal work: `fix-git` (recover lost commits, easy),
`cobol-modernization` (port a program, easy), `overfull-hbox` (fix a LaTeX
build, easy), `openssl-selfsigned-cert` (produce a certificate, medium) and
`nginx-request-logging` (configure and start a service, medium). The fourth
easy task, `prove-plus-comm`, was left out for its 490 MB image.

## The flags, one by one

The run inside the container is

```sh
shhh code -p --output jsonl --max-rounds 150 --yes --provider P --model M --disposable < instruction
```

- **`-p`**: print mode, the headless run whose exit code is the contract
  (`docs/capabilities/headless.md`). Nobody is watching a trial.
- **The instruction on stdin, not in argv.** A task that runs `pkill -f` on a
  name from its own instruction cannot match the run.
- **`--output jsonl`**: one event per line as it happens, so a trial that hits
  Harbor's timeout still leaves the transcript up to that point; the JSON
  transcript shape is written only at the end. The stream carries rounds,
  running token totals, every call, every decision, and a close line with the
  exit status.
- **`--max-rounds 150`**: the shipped default (`behavior.max_tool_rounds`),
  stated so the measurement does not move if the default does. Exit 2 says a
  task ran out of rounds rather than failing.
- **`--yes`**: no person is present, so every gated call is answered from the
  flags. Without it the default is a refusal of every edit and command;
  `--mode auto` adds a classifier request per call, which costs money and
  refuses whatever it cannot approve. `--yes` approves edits and commands and
  still refuses what the safety rules refuse in every mode; each refusal is a
  `decision` line in the stream with its reason, so what the run was denied
  is recorded.
- **`--disposable`**: the task container is a throwaway machine that is itself
  the containment, and the flag says so
  (`docs/capabilities/headless.md`, "A throwaway machine can be said so"). The
  working scope becomes the whole filesystem, a command the safety rules flag
  is answered by `--yes` and recorded as `headless-disposable`, and an edit
  made with `sed -i` runs the first time. It never lifts a force push,
  `shhh trust`, the targets no session destroys (the filesystem root, the home
  directory, the task's directory itself, a git store), the deny mask, shhh's
  own files or what trust covers. The run's first stderr line names it, and
  the exported record carries `disposable`. `--ak disposable=false` runs
  without it. shhh refuses the flag where a containment mechanism is
  available, so it cannot be carried to a desktop by habit.
- **No sandbox flag, and `sandbox.require = false`.** The task container is
  the containment. Its images carry no bubblewrap, and shhh's doctor inside
  one says `no containment mechanism … [uncontained]`, so approved commands
  run as the container's user (root in these images), which is what the
  benchmark expects of an agent. `--sandbox` would
  need a container engine inside the container.
- **Trust.** A task directory has nothing of shhh's in it; the doctor's trust
  row reads `declares nothing that runs`. Print mode never asks about trust.
- **Provider, model and key.** `--provider` and `--model` name them on the
  command line as well as in the written config, so the transcript and the
  record say what ran. The key variable is passed by name from the host at
  run time. shhh's environment mask takes variables ending in `_KEY`,
  `_SECRET` or `_TOKEN` out of every command the model runs
  (`docs/capabilities/secrets.md`), which is why the adapter refuses any
  other name.

## The spend bound

`provider.cost_cap_cents = 500` is written into each container's config. Each
trial is a fresh container and so a fresh shhh session, and the cap covers
every request the session makes, its small-model calls and children
included. After priced spend reaches the cap the next request is refused, and
a request whose own prompt would carry the spend past it is not sent. What
is left is one request's output, plus any bounded call running beside it, so
one task can pass 500 cents by about that much
(`docs/capabilities/headless.md#what-the-cap-does-not-bound`). Five tasks,
`-k 1`, `--max-retries 0`: at most five sessions, so the run's total is at
most 2,500 cents plus five such overshoots. The adapter refuses to start a
model the cap cannot price.

The scripted check shows the cap working without a provider:

```sh
PYTHONPATH=bench/terminal-bench harbor run -d terminal-bench/terminal-bench-2-1 \
  -i terminal-bench/fix-git -a shhh_agent:ShhhAgent -m scripted-priced \
  --ak scripted_replies=bench/terminal-bench/scripted-replies.txt \
  --ak profile=bench/terminal-bench/scripted-priced.toml \
  -o .cache/terminal-bench/jobs --job-name cap-check -y --disable-verification
```

Its first request is priced at $14.31, the second is refused with
`LLM cost cap of $5.00 reached (spent $14.31)`, and shhh exits 9 with
`error_class` `cost cap`.

## What a trial leaves

In each trial's `agent/` directory: `shhh.jsonl` (the stream),
`shhh.stderr.txt` (activity and notices), `shhh.exit` (shhh's own status;
the Harbor exec always exits 0 so a refusal or a capped run is still graded
and never retried by Harbor's error patterns), `shhh-observe.json` (`shhh
observe export`: tokens and `est_cost` in US dollars per session; the
collector takes a run's cost from the close line of the stream and falls
back to this) and
`shhh.wall`. Harbor's `result.json` beside it has the verifier's reward and
the timings; `shhh_collect.py` joins the two.

## Without a key

With no key in the environment the run is the plumbing alone: the image
starts, the binary is installed, `shhh code -p` exits 1 naming the missing
key, the verifier runs and records a failure, and the collector writes the
row. `--ak scripted_replies=bench/terminal-bench/scripted-replies.txt` with
no profile drives real tool calls in the container against the scripted
model, at no cost.
