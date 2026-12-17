# shhh

[![CI](https://github.com/rfizzle/shhh/actions/workflows/test.yml/badge.svg)](https://github.com/rfizzle/shhh/actions/workflows/test.yml)
[![Release](https://img.shields.io/github/v/release/rfizzle/shhh?display_name=tag&sort=semver)](https://github.com/rfizzle/shhh/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/rfizzle/shhh.svg)](https://pkg.go.dev/github.com/rfizzle/shhh)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

shhh turns what you meant into something your machine can run, and it does
that at four different sizes. The largest is a supervised coding agent that
edits the repository, runs the tests and tells you what it changed; the
smallest is a command you could have written yourself if you remembered the
flags. Every size is the same bargain: you say what you want in your own
words, and shhh puts the result in front of you *before* anything happens, in
enough detail to say no.

![A shhh code session recorded against a scripted model: a request typed in, the search it runs on its own, the edit card and the command card answered, the reply streaming in, the turn's close and the commit it offers](docs/readme/readme-hero.cast.gif)

## Install

```sh
$ brew install --cask rfizzle/tap/shhh                 # macOS; the release also generates its Linux install
$ sudo dpkg -i shhh_<version>_linux_<amd64|arm64>.deb  # Debian, Ubuntu
$ sudo rpm -i shhh_<version>_linux_<amd64|arm64>.rpm   # Fedora, RHEL, SUSE
$ go install github.com/rfizzle/shhh/cmd/shhh@latest
```

The `.deb` and `.rpm` are on [GitHub Releases](https://github.com/rfizzle/shhh/releases)
beside the archives. On macOS the cask's
binary is signed and notarized; the release also generates the cask's Linux
install from the Linux archive. A
copy installed from the old formula is replaced with `brew uninstall shhh`
and then the cask.

On Windows, containment is the disposable container of `shhh code --sandbox`
only: bubblewrap is Linux's and Seatbelt is macOS's, so a command that runs
with nothing containing it is labelled uncontained.

A `go install …@vX.Y.Z` build reads its version from the module, so update
checks work; its sandbox image is then named by that tag
(`ghcr.io/rfizzle/shhh-sandbox:vX.Y.Z`), which is not digest-pinned, so
`shhh doctor` shows it and `sandbox.container_image` needs the digest.

On Windows, WSL is the better way to run shhh: it is the Linux build there,
with bubblewrap containing every command. For a native install, download the
release archive for your architecture from
[GitHub Releases](https://github.com/rfizzle/shhh/releases) and put
`shhh.exe` on `PATH`. From source, `make build` in a clone.

## Use

```sh
$ export SHHH_API_KEY="sk-..."
$ shhh doctor
$ shhh code "fix the failing tests"
$ shhh code -p "summarise what changed on this branch"
$ shhh chat
```

shhh speaks to Anthropic, OpenAI, Gemini, OpenRouter, any OpenAI-compatible
endpoint, and gateway profiles in front of them. With nothing set it uses
OpenAI's Responses API (`openai-responses`); `--provider`, `SHHH_PROVIDER` or
`provider.default` in the settings file chooses another. A key is read from
`--api-key`, then the environment (`SHHH_API_KEY`, or the vendor's own
variable), then the settings file, which names a variable to read it from.
The shortest path for each family:

```sh
$ export OPENAI_API_KEY="sk-..."         # OpenAI, the default: no --provider needed
$ export ANTHROPIC_API_KEY="..."         # Anthropic
$ shhh code --provider anthropic
$ export GEMINI_API_KEY="..."            # Gemini
$ shhh code --provider gemini
$ export OPENROUTER_API_KEY="..."        # OpenRouter
$ shhh code --provider openrouter
$ shhh providers login chatgpt           # a ChatGPT plan, no key: opens the browser to sign in
```

`shhh providers` lists every provider, whether its key is found and which
variables it looks for. With no key set, `shhh code` opens a setup card
instead of a chat: it offers the setup wizard, pasting a key, and
continuing with ChatGPT. In a session,
`ctrl+c` stops a running turn, and pressed twice on an empty prompt it quits.

### Configuration

Settings live in `~/.config/shhh/config.toml` (or under `$XDG_CONFIG_HOME`),
and a trusted checkout may layer its own `config.toml`, kept in the `.shhh`
directory of your project, over them.

```sh
$ shhh config init --global     # write your settings file at its defaults
$ shhh config init --update     # add the keys a file lacks, move renamed ones, keep every value
$ shhh config set behavior.default_mode accept-edits
$ shhh config                   # the editor, with where each value came from
$ shhh init --project           # a project.md in your project's .shhh directory that the agent reads
$ shhh trust                    # let this checkout's skills, suites, hooks and servers load
$ shhh keys                     # the keyboard in force, marked where your keymap moved it
$ shhh doctor                   # check this machine's setup
```

## What it does

Four sizes, each one a command. Every item links to the page that says why it
works the way it does.

- **Code — `shhh code`.** The supervised agent: it reads, edits, runs and
  checks its work, tells you what it changed at the end of every turn, and
  `/undo` puts a turn's edits back from the session's own records, whether or
  not the repository is clean. It has a headless run for scripts and CI
  (`shhh code -p`), a JSON-RPC session another program drives (`shhh serve`)
  and a backlog runner. See [the coding agent](docs/capabilities/coding-agent.md)
  and [headless runs](docs/capabilities/headless.md).
- **Careful by construction.** Reads run without asking; commands and writes
  need an answer, under five modes, with a deny list read first and a
  classifier that fails closed. An approved command runs contained by the
  operating system, and `~/.ssh`, `~/.aws` and the other credential stores are
  unreachable always. Fetches are asked about by host. See
  [approvals and safety](docs/capabilities/approvals-and-safety.md) and
  [containment](docs/capabilities/containment.md).

  ![A command card, recorded against a scripted model: a command waiting for an answer, with what it touches, how to undo it, the network and the containment in force](docs/readme/readme-hero-03-command-card.gif)

- **Children that start from your tree.** A writer works in an isolated copy
  seeded with your uncommitted work, so what comes back is the child's work
  alone; from 130 columns an inspector rail opens beside the transcript and
  names every child and what it is doing. See
  [sub-agents](docs/capabilities/subagents.md).

  ![Three writers in three states at 130 columns, recorded against a scripted model: one waiting on you with its command card open, one part way through its steps, one done with its report folded, and the rail's map of agents beside them](docs/readme/readme-fanout-05-three-states.gif)

- **A turn checks itself as it closes.** A project names a suite of checks in
  its quality file; a failing verdict is handed back once. See
  [testing](docs/capabilities/testing.md).

  ![A turn's close, recorded against a scripted model: the steps, the answer, and the row saying one file changed](docs/readme/readme-hero-04-close.gif)

- **A backlog it works through.** Items are Markdown files in the `todo`
  folder of your project's `.shhh` directory, and `shhh todo run` works one
  through research, implementation, checks, review and commit; `--all` works
  the ready list as a sprint and `--parallel N` works several at once. See
  [the backlog](docs/capabilities/todo.md).

  ![The backlog screen's sprint tab, recorded against a scripted model: three items worked at once, each at its own stage](docs/readme/readme-sprint-03-sprint-tab.gif)

- **A record that holds no content.** A session records which tools ran, what
  the policy decided and how each turn ended, never a prompt, an output, a
  path or a command; `shhh observe compare` splits a window of sessions on
  something they ran under and draws the two cohorts side by side as rates.
  What was read is kept on `/sources`. See
  [sessions and memory](docs/capabilities/sessions-and-memory.md).
- **Keys that move, and a checkout that declares what it runs.** Keys are
  remapped in `keybindings.toml` beside the settings, applied whole or refused
  whole; a clone's skills, agent profiles, quality suites, hooks, MCP servers,
  settings and prompts load only once you have run `shhh trust` in it. See
  [configuration](docs/capabilities/configuration.md).
- **Command — `shhh cmd <prompt>`.** One prompt, one command, one decision:
  you get the command and a line of what it does, and nothing runs until you
  say so. With no terminal on the other end it writes the bare command to
  stdout, so it composes. See [generation](docs/capabilities/generation.md).

  ![A one-shot result, recorded against a scripted model: the generated command, the line saying what it does, its safety reading and the row of keys](docs/readme/readme-one-shot-01-result.gif)

  ```sh
  $ shhh cmd "find every process listening on a port above 8000"
  $ echo "list open ports" | shhh cmd | sh
  ```

- **Inline — a hotkey in your own shell.** `Ctrl+K` replaces the half-written
  line in your buffer with the finished command; there is no shhh screen at
  all.

  ```sh
  eval "$(shhh init zsh)"    # in ~/.zshrc
  eval "$(shhh init bash)"   # in ~/.bashrc
  shhh init fish | source    # in ~/.config/fish/config.fish
  ```

- **Chat — `shhh chat`.** A conversation: the assistant reads whatever it
  needs to answer, in the working scope and on the web, and cannot run or edit
  anything. It can hand a question to a named colleague, a read-only sub-agent
  with a persona you wrote. See [chat](docs/capabilities/chat.md).

## Read more

- [What shhh is](docs/product.md), and what it will not add.
- [Compatibility](docs/compatibility.md): what shhh promises not to break
  within 1.x, and what it does not.
- [Capabilities](docs/capabilities/README.md): one document per capability,
  and why each exists.
- [AGENTS.md](AGENTS.md): where the code is, for contributors and coding
  agents.

The pictures on this page are drawn from the TUI harness's own scenes by
`scripts/tui/readme-pictures.sh`, never by hand.

## Development

```sh
$ make build
$ make test vet lint fmt-check docs-check   # the quality gate
$ make ci                                   # the gate, a cross-platform vet, the host-list age check and the driven TUI scenes
```

### Releasing

Before tagging, move the `## Unreleased` section of `CHANGELOG.md` under a
dated version heading (`## v0.24.0 - 2026-11-01`) and add a fresh empty
Unreleased above it. The release workflow publishes that section as the
release notes (`scripts/changelognotes` extracts it) and fails, naming the
heading, when the tag has none.

## License

[MIT](LICENSE)
