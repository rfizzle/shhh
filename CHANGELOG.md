# Changelog

Every release is listed here, newest first, in terms of what changes for the
person using shhh. Sections follow [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).
Releases before v0.23.6 are in the GitHub release notes.

## Unreleased

## v0.28.0 - 2026-12-18

### Security

- Text typed into a program you started is judged as a command. A line typed
  into a shell or an interpreter used to pass every rule; it now meets the
  deny list, the path refusals and the safety table, a control character in
  it is always put to you, and a line typed across several calls is read
  whole. A run nobody is watching refuses what it cannot read.
- A started program is judged together with the environment it is given.
  Variables that make a tool load or run something else, such as
  `LD_PRELOAD`, `GIT_CONFIG_*`, `EDITOR` and `PAGER`, are refused on a start,
  and the card shows the rest.
- A command continued with a backslash at a line end is read as a shell
  joins it. `tou\` followed by `ch X` on the next line passed a deny list
  for `touch`; it is now read both as written and joined, in a session, in a
  one-shot `shhh cmd` and for a sub-agent, and its card carries the warnings
  of the joined line.
- A path named after a `cd` that may not have run is read from every
  directory the shell could be in: behind `||` or `&&`, in a subshell, a
  pipe, a background job, an `if` or `while` body, a function, after `cd -`
  or `popd`, or with a target shhh cannot know. A line that could be in more
  than thirty-two directories is refused and asks for absolute paths.
- A command that writes a git hook, the repository's configuration or a path
  git runs a program from is refused in every mode, as the file tools
  already refused it.
- A command shhh contains can no longer connect to a socket shhh itself
  listens on, under every containment mechanism.
- **Breaking:** over `shhh serve`, an approval or a question is answered only
  by a client it was put to; an answer from another connection fails with
  code `-32008`. Session, approval and question ids are now random tokens:
  treat them as opaque strings. A client that reconnects calls
  `session/resume`, `session/fork` or `turn/start` and is re-sent what is
  waiting.
- A search in a checkout you have not trusted no longer runs the checkout's
  code: the structural search starts outside the checkout with its own
  project file, and the file search reads no configuration file.
- A language server starts only in a checkout you trust.

### Added

- The process tool has a `signal` action: `interrupt` or `terminate` to a
  program the session started, without ending it as `stop` does. An
  interrupt is refused under bubblewrap and the container mechanism, where
  it would end the sandbox's wrapper and the program with it, and on Windows.
- `shhh doctor` warns when the store was written by a newer shhh.
- The documentation states what 1.x keeps stable (flags, config keys, the
  store and exit codes) and what it does not; `shhh serve` is marked
  experimental in its help.
- A config key that was renamed is still read under its old spelling, with a
  notice naming the new one.

### Changed

- **Breaking:** an unattended run (`-p`) whose model ends with no text and
  no tool call is asked once to continue, and a second empty turn ends the
  run with outcome `empty` and exit code 10. A script that read exit 0 as
  "finished with an answer" now sees 10 for an empty run.

### Fixed

- A redirect to `/dev/null` or another standard stream no longer counts as
  writing outside the working scope, so an unattended run stops refusing
  ordinary commands for it.
- A remote MCP server that asks for sign-in fails with a sentence saying
  what to do, in place of a bare `Unauthorized`.
- A pipe after an escaped `>` is read as a pipe, so the command after it is
  judged.

## v0.27.0 - 2026-12-11

### Security

- A command on the read-only list is refused when it spells a banned flag
  short. `sort --out=FILE` was run without asking where `sort --output=FILE`
  was refused, because GNU tools take any unambiguous prefix of a long flag;
  the same went for `sort --compress-prog`, `file --comp` and `date --se`.
- A `git` you did not approve no longer starts a program the checkout's own
  configuration names. Every command a session runs is now given git's file
  watcher off, signature display off, a submodule's diff in its short form,
  merges shown separately, optional locks off and `cat` as the pager. On a
  checkout you have not trusted, `git diff`, `show`, `log`, `blame` and
  `stash list` are refused when its configuration names a diff driver, unless
  the line carries `--no-textconv --no-ext-diff`, and `git log` and `show` are
  refused outright when it defines a format that verifies signatures; the
  refusal tells the model why. `--textconv`, `--show-signature`,
  `--remerge-diff`, `--diff-merges`, `--submodule`, `git describe --dirty`,
  `file -z` and `tree -R` are no longer read-only and ask like any other
  command. A checkout you trust runs these as typed.
- A writer sub-agent's patch that changes a file outside the paths it claimed
  says so on its card, and a run nobody is watching declines it instead of
  applying it. A rename counts at both ends, and a claim reaches only what is
  under it: a claim on one directory no longer covers a sibling whose name
  merely begins the same way.
- Go 1.26.12 and `golang.org/x/net` v0.64.0, for advisories in form and
  media-type parsing and in IDNA processing.

### Added

- `appearance.full_rail` brings back the full inspector rail (see Changed).
- A sub-agent can end as `no report`. A sub-agent that stopped on a progress
  note used to be handed back as `done`, with the note as its report. It is
  now told once to carry on and finish; if it stops the same way again it
  ends `no report`, the session is told that nothing it said is a finding,
  and it still takes a follow-up. A writer that ends this way keeps its
  change for you to review, as a failed writer does.

### Changed

- The screen is quieter about agents and background work. Under the
  transcript you see what is holding the turn (a command, a wait, a retry), a
  row for each agent that needs you, failed or ended with no report, a row
  for a process that died, and one line counting the agents that are simply
  working. The rail is the map of agents and one line with the context and
  the spend; the summary, alerts and tools blocks appear when they have
  something to say (an off-target reading, a standing alert, a tool that is
  down). The line under the input counts agents and processes in words and
  leaves context and spend to the rail while the rail is on screen. Per-agent
  tokens, tools and spend are in the agents manager; the bill and the context
  detail are in `/stats`; `/rail` still opens every block.
- Inside a sub-agent's view: its brief is headed as the orchestrator's and
  folds past six rows, a steer says who sent it, the frame names the agent's
  own state (`done`, `failed`, `no report`) and how much else is working, and
  the header names the agent and its model.
- A summary that has fallen more than three rounds behind says how far and
  no longer shows its verdict as current. The summary is told which
  sub-agents exist, and a sub-agent starting or finishing brings a new one.
- A command still running at the time limit is moved to the background even
  if it has printed nothing. A pipeline ending in `tail` or `grep -c` prints
  nothing until it ends, and used to be killed for that.
- The quality gate says `blocked`, and names the host, when a check failed
  because the session's network policy refused it; that is no longer
  reported as a failing check.
- The notice that the tree moved names a process the session itself started
  instead of calling its changes somebody else's. A gate run and a git write
  count as the session's own doing too.
- On macOS, the tools can read and write the session's own scratch
  directory, so a file a command leaves in `$TMPDIR` can be read back.
  Everything else under shhh's data directory is still refused.

### Fixed

- A transcript you scrolled up stays where you left it when a round lands or
  another agent moves; only your own act returns it to the end.
- On macOS, a contained `git` no longer prints a file-watcher error before
  its output.

## v0.26.0 - 2026-12-09

### Security

- A gateway profile's model listing no longer follows a redirect. The
  profile's headers were sent again to whatever address the redirect named,
  so a header that carries a token could reach a host you did not configure.
  The listing now fails and names where the redirect pointed.

### Changed

- The provider library no longer uses any vendor's SDK: every provider is
  spoken to over plain HTTP. What that changes for you:
  - A provider request does not follow a redirect. A gateway that answers
    with one now fails, and the failure names the address it pointed at; set
    the base URL to that address.
  - A request is sent once. Anthropic's SDK used to retry twice by itself; a
    busy or rate-limited answer now reaches shhh at once and is retried by
    the session's own count (`behavior.provider_retries`), waiting as long
    as the provider asked. A one-shot `shhh cmd` (and `--raw`) waits the
    same way before it shows anything, saying so on stderr, and the
    auto-mode classifier waits up to five seconds between attempts instead
    of asking again at once.
  - Replies that used to end quietly now fail and say why: a reply that is
    not a stream, an error sent part-way through one, a dropped connection.
  - A 429 that names a wait is a rate limit and is waited out, whatever its
    wording. A wait longer than a minute is not waited out at all: the
    failure is shown at once with the wait the provider named, and
    `shhh code -p` ends it as a rejected request.
  - `ANTHROPIC_BASE_URL` and `GOOGLE_GEMINI_BASE_URL` now win over
    `provider.base_url`, and Gemini uses a configured base URL at all.
  - Gemini's thinking tokens are counted as output, so its costs read
    higher than before. The earlier figure was too low.
  - A key a provider echoes in its error shows as `[redacted]`.
  - A reply the provider declined (a refusal, a blocked prompt, a content
    filter) ends the turn in a failure that says so, on every provider. It
    used to end as an empty or half-finished reply. The chat keeps the words
    that streamed before it as a cut reply, no longer offers to continue
    them, never retries it, and does not run tool calls the reply had
    completed; `shhh code -p` ends it as a rejected request.

### Fixed

- A model a gateway profile does not declare now says so, naming the model and
  the profile and pointing at `shhh providers`. It used to print the setup
  survey, "no model provider configured", with the profile ticked as ready.

## v0.25.1 - 2026-12-09

A security release. Every entry under Security needed a checkout you had
already trusted; if you have accepted a trust review for a repository you do
not control, update. Four keys a checkout's settings file could set are no
longer read from it: `provider.base_url`, `otel.endpoint`,
`secrets.env_mask` and `mcp.env_mask`.

### Changed

- A key a checkout's own settings file may not set no longer stops every
  command. The session starts on your own value for it, and the trust review,
  the start screen, `/status`, `shhh doctor` and a line on stderr before a
  headless run each name the key as not read and say why; a sensitive
  directory in `behavior.scope_dirs` is dropped and named while its ordinary
  neighbours are still granted. The `[sandbox]` table,
  `agents.require_sandbox`, `secrets.env_mask` and `mcp.env_mask` stop the
  load, and `shhh config set` still refuses every one of these keys without
  `--global`.

### Fixed

- The palette's list scrolls to every match, and `more commands` shows the
  commands it counts, with the pointer on the first of them, instead of
  leaving the rest to be found by typing.

### Security

- A checkout's settings file could get past the keys it may not set by
  writing one with a capital letter (`[Sandbox]`, `API_KEY`), and the same
  spelling on a list it may only add to (`Command_Denylist`, `Deny_Hosts`)
  replaced your list where it should have extended it. Both needed a
  checkout you had already trusted, and the trust review showed the key with
  no warning. Keys are now matched in the spelling the settings declare,
  whatever case the file uses.
- A checkout's settings file could set `provider.base_url` and so choose the
  server your provider key is sent to. It is now one of the keys a checkout
  may not set: the session starts on your own value, the trust review and
  `shhh doctor` name it as not read, and `shhh config set` refuses it without
  `--global`. A project that needs its own gateway sets it in your file.
- A checkout's settings file could set `secrets.env_mask` or `mcp.env_mask` to
  `false` and so hand the credentials in your environment to the commands the
  assistant runs and to the stdio servers it starts. Both needed a checkout
  you had already trusted. Both are now keys a checkout may not set, and a
  file that names either stops the load with the line to move to your own
  file; `shhh config set` refuses them without `--global`.
- A checkout's settings file could set `otel.endpoint`, and the collector token
  in your `OTEL_EXPORTER_OTLP_HEADERS` was then sent to the machine it named
  when a session ended. It needed a checkout you had already trusted. It is
  now one of the keys a checkout may not set: the session starts on your own
  value, the trust review and `shhh doctor` name it as not read, and `shhh
  config set` refuses it without `--global`.
- A checkout's settings file could set `provider.default` to another vendor,
  and the key in your own provider settings, written for the vendor you chose,
  was sent to that vendor's endpoint. It needed a checkout you had already
  trusted. A provider that only the checkout chose is no longer offered that
  key, whether it is in your settings or exported as `SHHH_API_KEY`, and is not
  sent your `provider.base_url` either: it uses its own variable or `--api-key`
  if you have one, and otherwise the failure says the checkout chose the
  provider, that your key was not sent, and which variable to set. A provider
  you named yourself, with `--provider`, `SHHH_PROVIDER` or your own file, is
  unchanged.
- The `shhh config` screen opened a checkout's settings file to say whether it
  was behind the table before you had answered the trust review, and parsed it
  twice to do so. It now reads the file only where a session would, and says
  nothing about it until then.

## v0.25.0 - 2026-12-09

Five chords that shipped bound no longer are: see the keyboard entry under
Changed for what each became and the one line that puts one back.

### Added

- Motion can be stilled: `appearance.still`, or `/ui still on` for the
  session, draws nothing that moves unless something happened. A spinner is
  one `▸` beside its word, labels do not arrive or glint, counters land at
  once, and an elapsed time is redrawn with its row or every ten seconds.
- A key of your own: `f2` on a palette row asks for a chord and gives the
  screen, command or act that chord, saying first what it would replace or
  why the keymap rules refuse it; it writes `keybindings.toml` and works at
  once, and `f2` again takes it out. A file's new `[commands]` table binds a
  chord to a command line (`"f5" = "/context"`), `shhh keys` and the key
  list mark these `yours`, and `[]` now unbinds an act that ships with a key.

### Changed

- The trust review opens on one question and one row per kind saying what
  that kind does; `→` or `l` on a kind shows its files. Where nothing warns,
  enter accepts it all in one press; where something does, enter opens the
  warning first. Esc still asks again next session.
- The palette (ctrl+/) reaches everything by name or by what it does: the
  rail's screens head it as `SCREENS`, one short row per screen that also
  stands for the command opening it, every act of the draft's own keys
  without a command (reading mode, hold, history search, the queue, the
  editor, the agent walk, suspend, redraw and the rest) is a row drawn with
  its chord, and a query like `cost` or `files changed` finds rows by their
  description and a few synonyms. The foot and the start screen name
  `[ctrl+/] find`.
- The shipped keyboard gives up five chords the palette covers. `f12` (the
  agent manager) is `/agents`, `ctrl+f` (the backlog) is `/todo`, `ctrl+x`
  (the mouse toggle) is `/ui mouse on|off` or the palette's `mouse` row,
  `ctrl+]` (the key list) is `/help`, and `ctrl+t` (the reasoning level) is
  `/reasoning`; each is a row in the palette too. The
  foot no longer ends in `[ctrl+]] keys`, and the key list shows the five as
  `unbound`. The acts keep their names, so a keymap file written before this
  still loads, and a line in `keybindings.toml` puts one back, for example
  `agents = "f12"` under `[draft]`. Attach (`ctrl+v`) keeps its key.
- A compaction's summary is asked for the files that were changed and the
  files worth reading again, by path, and the model continuing from it is
  told that what it read before is out of view and to read a file again
  before changing it. The session's own list of the files it changed (and its
  working steps, where it keeps them) is put under the summary on every
  surface, so the model is not left to the summary's memory of what it touched.

## v0.24.1 - 2026-12-04

v0.24.0 was tagged and never published: its release build stopped on a
dependency's license file. v0.24.1 is the same code with that build fixed.

### Added

- `shhh code -p --yes --disposable` says the run is inside a throwaway
  container that is itself the containment: the whole filesystem is in scope,
  commands the safety rules flag are answered by `--yes` or `--mode auto`,
  and `sed -i` runs the first time. A force push, `shhh trust`, the
  filesystem root, your home directory, the workspace root, git stores, the
  deny mask, shhh's own files and what trust covers stay refused. The flag is
  refused where a containment mechanism is available, with `--sandbox` or
  `--require-sandbox`, and from a session's own command; the Terminal-Bench
  adapter passes it by default.
- A gateway profile can declare a model's long-context price with
  `cost = { ..., long = { from = 200000, input = 6, output = 22.5 } }`, and
  `shhh providers` warns when a flat price you declared removes a step the
  built-in table has for that model.
- `bench/terminal-bench/` runs Terminal-Bench 2.1 against shhh through
  Harbor: it builds the linux binaries from your checkout, runs `shhh code
  -p` in each task's container under a per-task spend cap, and writes one
  row per task with the verdict, rounds, tokens and cost.
- A session in a checkout you have not trusted, or one whose files changed
  since you did, opens on a review of every file it declares and what each
  would run; accepting loads them in that session, carrying on without is
  remembered until the files change, and esc asks again next time.
  `shhh trust` shows the same review in a terminal, `shhh trust --yes`
  accepts without it, and `trust.review_disabled` turns the review off.
- The file on a read, write or edit row and on a diff heading is a link in a
  terminal that takes one, so a cmd-click opens it; `/ui window off` turns
  the links off with the tab title.
- `/ui theme` with no name opens a picker that repaints the screen in each
  colour table as the cursor reaches it; enter keeps one and esc puts the old
  one back.
- Sign in with a ChatGPT plan: `shhh providers login chatgpt` opens the
  browser on a loopback address, keeps the sign-in fresh, and
  `shhh providers logout chatgpt` revokes it. The first-run card and an
  authentication failure offer Continue with ChatGPT beside the key, the
  header says ChatGPT plan while it pays, and spend counts plan requests
  without pricing them. `/logout chatgpt` signs out inside a session.
- A flow (a backlog run, a grooming reading, a sprint plan) runs under its own
  permission policy and no longer changes the session's mode and puts it
  back. A read-only or plan session refuses a run whose steps write.
- The in-process readers refuse a path under the sandbox's fixed deny mask and
  under the person's own extra deny list, in every mode, and a write or edit
  preview under the mask is refused too.
- The evaluation suite can run a case as a scripted person, grades declared
  assertions on the session's event stream, measures chat and one-shot
  commands as well as code runs, and takes `--fail-on-regression` to fail a
  pipeline on a baseline regression.

### Changed

- A headless run that stops on `provider.cost_cap_cents` now exits 9 with
  `error_class` `cost cap`, where it exited 4 like a provider outage, so a
  script can tell it from a stall it should retry. This adds an exit code to
  the documented set. The cap now also refuses a request whose prompt alone
  would carry the spend past it, instead of letting that request finish.
- `--output json` and the `jsonl` close line carry a `spend` object: the run's
  cost per model and the calls no price covered, with the bounded calls on an
  unpriced model named on stderr at the start of a capped run. The cap is still
  per process, so a resumed run starts again from zero.
- A model whose price steps up with a long prompt now shows both prices and
  where the second begins in `shhh providers` (and as `long_context` in
  `--json`). A session with a request billed at the higher rate says
  `long-context rate` on the rail and counts those requests on `/stats`, and a
  turn's cost now uses the rate its request was billed at.
- After you accept a checkout's change from `/trust`, one key (`R`) restarts
  the session in place on the same conversation, so the accepted files load
  without quitting and resuming by hand. It is offered only with an empty
  draft and nothing running; a restart keeps the conversation and a held turn
  and drops settings taken for the session and every grant given in it.
- `/trust` with nothing after it opens the trust review inside a session
  where a checkout is untrusted or held, with the same two-key accept; an
  accept takes effect from the next session, and the line it ends on says how
  to pick the conversation up. The start screen names `/trust` as the way in.
- `/help` and the command palette open on ten commands a first week needs
  and one row that opens the rest (`/help all`, or `more commands` in the
  palette). Nothing is renamed or removed: every command still completes on
  tab and runs when typed, and the palette's search finds all of them.
- A yes on a `/patterns` skill proposal counts as accepting that one skill
  file, so your next session is not held by it; a checkout that is not trusted
  or is held refuses the save and says why.
- `/context`, `/sources`, `/steps`, `/readings`, `/turns`, `/alerts`,
  `/stats`, `/gate flakes` and `/safety` open one reading screen on their own
  tab; tab and shift+tab move between them, and esc leaves from any of them.
- Esc has one of three spellings on every screen. The acts that were on esc
  moved off it, and esc asks before it drops a draft. A retrying turn stops
  with ctrl+c, and the foot says so.
- Every state is drawn from one table of glyph, colour and word, and each glyph
  has one meaning.
- Help output follows the terminal's light or dark ground.
- The README puts install and use before the feature tour.
- A baseline row records which version of its case it measured, and a baseline
  refresh that could not measure a case is refused.
- A trusted checkout whose covered files changed since you trusted it is held:
  nothing it declares loads until `/trust` or `shhh trust` accepts the change,
  and the start screen names the files. Your own settings writes and your yes
  on an edit card for one of those files count as accepting it. A checkout
  trusted by an older version asks once.
- Trusting a checkout now keeps a copy of each file it covers, as you accepted
  it, in shhh's local store (256 KiB a file, 2 MiB a checkout), so a later
  change can be shown against it. An MCP server list with values written in
  `env` is copied with them; the store stays unreadable to the model, and
  `shhh trust off` deletes the copy.
- The built-in price table is refreshed (it dated from October) and now knows
  which models charge more past a context size; a request on such a model is
  costed at the rate it was billed. Standard prices moved for gpt-5.6 and the
  Gemini `-latest` aliases.
- A YAML file `query` cannot parse is reported at the line and column of the
  error, where it used to name the line its enclosing construct started on.
- The prompt fits one more word on a line before it wraps.
- The trust review says what a link, a special file or a directory past the
  walk's bound now does: a link into another covered path says it loads there,
  and anything else says its kind does not load.

### Fixed

- `--add-dir /` now puts the whole filesystem in the working scope instead of
  being accepted and ignored, and a command that destroys a path behind the
  containment deny mask is refused wherever that path is, not only under the
  home directory. A checkout's `behavior.scope_dirs` cannot name a sensitive
  directory such as `/`; that grant stays yours.
- The evaluation harness reports each run's cost as the session billed it,
  request by request, so a run past a model's long-context threshold is no
  longer reported at the standard rate; a run with no billed cost is shown as
  unpriced, and the baseline's recorded costs are not re-costed.
- `shhh metrics` now sums the cost each one-shot was billed, request by
  request at the tier it fell in, instead of re-pricing token totals at the
  standard rate; requests recorded before this are still costed at standard
  rates and the report says how many.
- Opening a card by click no longer jumps the transcript to its end when you
  were scrolled to the bottom: the row you pressed stays where it was, and the
  pane scrolls only as far as the opened body needs. Coming back from a call's
  own view and folding rows with esc also keep your place.
- A fold that would hide a single line now shows that line instead of a
  "1 more line" marker, which cost the same row.
- Saving an agent profile into an untrusted or held checkout is refused and
  says to trust it first; in a trusted one the save no longer holds your next
  session, and neither does accepting a `/patterns` allowlist proposal.
- A turn the person starts while a run fans out (a skill, a compaction or an
  MCP prompt) is judged under the session's mode, not the run's policy.
- A cancelled container command on macOS stops when its input closes, instead
  of running until the second exec.
- A gateway filter's empty reply, or a reply with no text and no tool call, is
  read as a refusal by the approval classifier: one request, no retry, and
  auto mode asks.
- Scoped quality checks keep the changed files when the workspace is reached
  through a symlink, such as a macOS temporary directory.
- A profile named like a built-in provider is refused with the collision named,
  instead of replacing the provider.
- The plan's allowance is never priced, in a child session or after a switch
  of provider.
- A card drops its right column before it clips a word,
  and stacked rows are counted by the lines they draw.

### Security

- A command that names a path behind the deny mask or one of shhh's own files,
  such as `cat ~/.ssh/id_rsa`, `sqlite3` on the session store or `sh -c` around
  either, is now refused in every mode and under every flag, on every host,
  with the sentence the read tools give; it used to run in an unattended run
  and as an inspection command in a session. A path the command only computes
  is still left to containment.
- A command's redirect to a path under your home directory, written
  `> ~/…`, `> $HOME/…` or `> ${HOME}/…`, used to run unseen in an unattended
  run even outside the working scope or under the deny mask; it is now read
  as that path, so it is refused there as the same path spelled out always
  was. A redirect to any other path the shell builds is shown as unresolved
  on the approval card. A command that starts `shhh code --disposable` is
  always a flagged command.
- A trusted checkout no longer loads what trust never read: a link under its
  skills, profiles, suites or other declared files that points out of what
  trust covers or passes outside the checkout, a pipe or other special file,
  or a directory past 4,096 files keeps that one kind from loading, and the
  start screen, `/status` and `shhh doctor` name the path and why. A skills
  directory below the checkout root is not loaded and is named.
  `.claude/skills` linked to `.agents/skills` still loads.
- A checkout's agent profile can no longer take its prompt from a file outside
  what trust covers: a `prompt_file` that is not a regular file inside
  `.shhh/agents` or another path trust covers stops the session
  naming the profile, and the trust review says whether each one is covered.
  Your own profiles still point anywhere.
- `shhh todo run` runs its quality checks inside the sandbox, in each lane's
  own copy and at a checkpoint, held to your allowed hosts like the run's
  commands; a host without a sandbox runs them as before.
- A served session no longer takes a checkout's settings file again at a turn
  once it changed since you trusted it: the turn keeps the content you
  accepted, and your own settings file still takes effect.
- The file tools and the language-server tools refuse a model-named path into
  shhh's own credential and configuration files, including through a hard link
  and through the write tools.
- The ChatGPT sign-in token is hidden from every session's output, and a
  rotated token is kept when a write fails.
- Dependencies moved past reachable advisories: golang.org/x/net, x/crypto,
  x/sys, x/mod and gorilla/websocket.
- A model write to a file that trust covers (the checkout's settings, hooks,
  MCP server list, quality suites, toolchain, skills, agent profiles or
  wordings) is always asked, in every mode and under every grant, and the
  classifier and `--yes` never answer it. A command a session runs cannot
  record trust.
- The file readers open the path they checked, without following a link in the
  last component, so a link swapped into the deny mask after the check is not
  read; a single file named to `search` is read the same way.
- In auto mode a contained command reaches only the hosts you allowed
  (`sandbox.allow_hosts`, `web.allow_hosts` and this session's host grants),
  unless you set `sandbox.profile`. A refused host is named, and the card for
  the same command's next run offers to grant it for the session. Manual and
  accept-edits keep the open network.
- `edit_file`, `write_file` and the language-server tools open the path they
  checked too, so a link swapped into the deny mask after the check is not
  written through or read.

## v0.23.6 - 2026-10-12

### Fixed

- The macOS release waits at most 20 minutes for the notarization verdict.
  Apple rejects authentication tokens that live longer, so the earlier
  45-minute bound failed the release at once.
