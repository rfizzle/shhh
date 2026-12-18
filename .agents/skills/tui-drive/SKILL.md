---
name: tui-drive
description: How to run, drive and look at the shhh TUI — the built binary in a tmux pane against a scripted model, captured as text and as a picture at a stated width. Use when a change touches anything under internal/ui or a surface docs/interface/surfaces.md names, when asked to run or screenshot the TUI, when writing or ticking an acceptance criterion about a surface, and when a golden passes but the question is whether the key, the panel or the stream actually reaches the screen.
---

# Driving the TUI

A golden (`internal/ui/golden`) is a surface rendered in-process at four
widths in two palettes. It proves the render. This skill is the other half:
the built binary, opened in a real terminal, driven by keys, with a model
that says exactly what the scene needs, and a capture of the screen at every
step. It proves that the key reaches the surface, that the surface lands in
the panel the register put it in, and that the provider's stream arrives
through the whole program.

**A change to a surface is accepted with both.** The rule is in
`AGENTS.md` under *Driving the binary*; this is how to do it.

## Run it

```
make tui-check                       # every scene, TUI_JOBS (3) at once; part of make ci
make tui-shot SCENE=smoke COLS=110   # capture every step of one scene at a width
make tui-longpath                    # one scene from a checkout path past the socket cap
SHHH_BIN=$PWD/bin/tui/shhh scripts/tui/drive.sh --attach scripts/tui/scenes/smoke
```

The third opens the same pane in this terminal, by hand: it needs a terminal
to attach to, so it is for a person, and the binary `tui-shot` built. An agent
uses `tui-shot` and reads the captures. All of them need `tmux` and `python3`, and
`tui-shot` draws a picture as well where `agg` is installed: each snap's
captured cells, with their colour, rendered as a still beside the capture
they came from. `brew install agg` is the whole of it — one binary, no
browser. Without it the run is cells only, and says so. By hand that is
`drive.sh --pictures`.

**The still is the capture drawn, not a second run of the scene.** It is
rendered from the same `.ansi` the `.txt` came from, so the picture and the
text are the same screen and cannot disagree — and there is no second run of
the scene for them to disagree about. What it cannot show is where the cursor
stood: tmux does not capture that either.

A snap is a still. To record the run itself — the stream arriving, the card
landing, the key answering it — add `--record`:

```
SHHH_BIN=$PWD/bin/tui/shhh scripts/tui/drive.sh --record scripts/tui/scenes/smoke
```

Captures land under `bin/tui/<scene>/` and are never committed. For each
`snap` in the scene:

| File | What it is | Read it with |
|---|---|---|
| `<name>.txt` | the terminal's cells, no colour | `cat`; diff against a golden's layout block |
| `<name>.ansi` | the same cells with colour | not for diffing — tmux re-emits colour per cell |
| `<name>.gif` | those same cells drawn, under `--pictures` — one frame, so a still | open it, or read it inline with the file reader |
| `<scene>.cast` | the whole run under `--record`, one per scene rather than per snap | `asciinema play`; `agg` renders it to a `<scene>.cast.gif` beside it |

**A missing picture is said out loud.** The run clears the previous run's
captures and stills before it starts, and holds `agg` to a still per snap
afterwards; where one is missing the run fails and names it, rather than
leaving a picture from an earlier run to be read as this one's. The cells are
unaffected and are still the gate.

**A `.txt` holds the screen's spaces, never a tab.** The pane's terminal
reports real tabs, so the renderer crossed blank cells with a hard tab where
that was cheaper, and tmux recorded the run it crossed as one `\t` — a draft
reading `and check the exit` captured as `and check\tthe exit`, and a column
straight on screen was crooked in the text. The pane now runs `stty -tabs`
before the binary, so the renderer moves by spaces and cursor sequences and
the kernel expands any tab a program writes. A run fails on a capture that
holds a tab anyway, naming the file and the line.

Read the `.txt` first: it is the layout, and a column that drifted shows
there. Look at the picture for what text cannot carry — a colour that stopped
meaning what it meant, a rail that is there but dim, a glyph that fell back.
Watch the cast for what a still cannot carry at all: how long the screen sat
empty, what order the rows arrived in, whether a key was answered at once.

The cast is text, so it diffs, and it is the record; the GIF beside it is a
bonus. A machine without `asciinema` says so and records nothing — the run is
the gate, and the recording never decides it. Note that a GIF of a whole run
opens on its first frame, which is an empty terminal: it is for watching, and
a snap's own still is what you read a surface from.

## Write a scene

A scene is a directory under `scripts/tui/scenes/<slug>/` with two files, and
a third where the scene is not a session.

`replies.txt` is the model, one reply per request; the last line repeats
once they run out. Plain text streams as the assistant's answer, and a
literal `\n` in it is a line break — which is what a one-shot's answer needs,
since the command, the sentence saying what it does and the alternatives are
three lines of one reply. A line `tool:<name>:<json args>` is one tool call,
and the tool names are the ones the toolset registers — `execute_command`,
`read_file`, `write_file`, `spawn_agent` and the rest — with the arguments
the tool takes:

```
Here is what I found.
tool:execute_command:{"command":"go test ./internal/agent/..."}
tool:ask:{"question":"Which store?","shape":"choose","options":[{"label":"sqlite","recommended":true},{"label":"files"}]}
That settles it.
```

A line beginning with `+` continues the reply above it rather than being a
reply of its own, so one reply can carry several parts:

```
Locate the round accounting
+tool:read_file:{"path":"loop.go"}
+tool:read_file:{"path":"round.go"}
+tool:read_file:{"path":"errors.go"}
```

That is what a step is made of, and so what the folded run of read-only rows
inside one needs: the transcript titles a step with the assistant prose
immediately before a batch of calls. Sent as replies of their own the sentence
would be a turn that ended before the calls were asked for, and the scene
would get four rows and no outline.

A reply streams as fast as the socket takes it. `FAKE_PACE_MS` in the
environment of the run (`25-60`, or one number) paces a plain reply's words
that many milliseconds apart, the way a model's arrive; it is a fact about the
run and not the scene, so `scripts/tui/readme-pictures.sh` sets it for the
README's recording alone and `make tui-check` drives the same scene unpaced.
Every round closes with a usage report, tool rounds included:
`prompt_tokens` is the request it received over four bytes to the token (the
messages' text, their calls' arguments and the tool definitions) and
`completion_tokens` what it wrote, measured the same way — the session's own
estimate of the same request, so the rail's `↑` count and `ctx` agree. Those
figures move with the system prompt, so a snap never waits on one: it waits on
the rail's own words, as `cockpit-spend` waits on `· ↑`.

A `+` with nothing above it is an error naming the file and the line: the
provider refuses to start, and the scene fails before the binary opens rather
than drawing that line as a step title nobody wrote.

A line `[name]` on its own opens a queue, and each agent is then answered from
the queue of its own name rather than all of them from one:

```
[session]
Fanning three writers over the round accounting.
+tool:spawn_agent:{"role":"writer","task":"Say where the counter is read.","name":"writer-1"}
[writer-1]
The counter is read at the top of the loop, and nowhere else.
```

`[session]` is the session the reader types into, `[<name>]` the child
`spawn_agent` gave that name, and `[reading]` the session's own readings of
its run — the summariser and the classifier — which otherwise take the
scene's next reply and leave the turn one short. Each queue is a queue:
its last line repeats once it is used up. A child is routed by its task
rather than by its prompt, because two writers of one session are handed the
same prompt and the task is the scene's own words; an agent no queue was
written for is answered with a line that ends its turn and the provider log
says so, so a fan-out scene writes only the children it is about. A file with
no header is one queue for everybody, which is what a scene written before
queues is and stays: every racer in uniform rounds, because which of them
reaches the endpoint first is a race the file cannot settle.

The session's title and its standing account are asked by default, and the
provider answers both on its own, so a scene about another surface scripts
neither: a request offering `session_title` as its one tool is answered with
the title `A scripted session`, and one offering `session_account` with
`Working through a scripted session.` — with or without queues in the file.
A scene that wants words of its own there writes a `[title]` or an
`[account]` queue, which wins, as `resume-account` does:

```
[title]
tool:session_title:{"title":"The retry backoff doubling"}
```

The start screen's reading at session open is answered with nothing unless
the scene writes a `[start_offers]` queue, whose reply is the offers' JSON on
one line; a `wait:<seconds>` part ahead of it (`+` continues the reply) holds
it back so a snap can read the fixed rows first, as `start-offers` does.

The request is known by the tool it offers and never by where it falls in
the run, so a title request that stopped carrying its tool takes the next
reply of whatever queue it lands in, and the scene fails rather than the
harness absorbing it. `fakeprovider_test.py` beside the provider holds both
branches, and `make tui-check` runs it before any scene.

`steps.txt` is the reader, one step per line:

```
# a comment
setup mkdir -p .shhh && printf 'notes\n' > .shhh/project.md
snap 01-start "Some things worth doing first"
keys "run the tests" Enter
snap 02-card "[y] run it once"
keys y
snap 03-ran "ok ·"
keys C-c
keys C-c
snap 04-exit "that is everything the screen was holding"
```

- `setup <shell>` runs in the scene's fresh workspace before the binary
  starts — the place to put a file, a `.shhh/` directory or a commit the
  surface reads. The workspace is a new repository with one empty commit,
  under a home of its own, so nothing on the machine leaks in.
- `keys …` is passed to `tmux send-keys`: a quoted string types it, and the
  rest are keys by name.

  | The scene writes | What it presses |
  |---|---|
  | `"a line"`, `y`, `q` | the text, a letter at a time |
  | `Enter` `Escape` `Tab` `Space` `Up` `Down` `Left` `Right` `Backspace` `Home` `End` | itself |
  | `BTab` | shift+tab |
  | `PgUp` `PgDn` | page up, page down |
  | `C-c` `C-o` | a control chord |
  | `C-Space` | ctrl+space |
  | `S-Tab` `S-Enter` `S-Up` `S-Down` `S-Left` `S-Right` | a shift chord |
  | `C-/` `C-_` | ctrl+/ |
  | `M-a` `M-]` | an alt chord |
  | `F12` `S-F7` `S-F8` | a function key, and one under shift |

  Write a chord in the case the register spells it — `M-a`, never `M-A`: the
  capital is a shift the scene never asked for.
- `paste <file>` bracketed-pastes a file the setup wrote, by its path in the
  workspace — `tmux load-buffer` then `paste-buffer -p`, a real bracketed
  paste, which is the one thing `send-keys` cannot do: typed bytes arrive as
  keystrokes, and what a surface does with two hundred lines arriving at once
  is a different question from what it does with two hundred lines typed.
- `shell <shell>` runs a line beside the binary while the scene is going, in
  the workspace, with the run's home, store and `$SHHH_BIN` — a second shhh
  the session in the pane has to hear from, which no key can be. Its output
  goes to `shell.log` beside the captures, and a line that fails fails the
  run with that log. Follow it with a snap on what the session drew in
  answer, since the step returns when the command does, not when the pane
  has caught up.
- `snap <name> "<text>"` waits for the text to be on screen, then captures.
  **The text must be the surface's own.** Waiting for the line you just typed
  passes before the reply lands; wait for a word only the reply carries, an
  offer off a card's own key row, the rail's own count. A word some earlier
  row already carries is no wait at all: `stopped` is on the screen from the
  moment a timed-out command says it was stopped, so the snap for a stopped
  row waits for `stopped · `, which only that row's outcome field draws.
- `snap <name> "<text>" "<also>" …` — every string after the first is
  **compared, not awaited**. The first says when the screen is ready; the
  rest must be on the capture taken then, and one that is not fails the run
  naming the snap and the string. Put the row the scene's head comment says
  the capture is for here: a wait word alone lets that row go missing and the
  scene still pass. A string not on the capture is looked for again for
  `COMPARE` seconds (default 2) — a frame the terminal had not finished
  drawing — and never for the whole of `WAIT`, because a row that is gone is
  what the comparison is for and it should fail at once, not after a timeout.
  So choose the wait word as the last thing to arrive and compare what is
  already there by then; a row that comes later is a wait of its own.
- `press <seconds> <key> …` sends the keys `<seconds>` apart in one tmux
  command, with the gap kept by the tmux server. It is for a gesture the
  binary times — the rewind's two escapes inside half a second — where
  `keys`, `sleep`, `keys` would start three processes between the presses
  and a loaded host can stretch those past the window. The keys are named as
  they are for `keys`.
- `same <snap> <snap>` and `differs <snap> <snap>` compare two captures
  already taken, byte for byte, and fail the run unless they are identical
  or unlike. They are for a screen that must not move between two looks, and
  for showing that one that should move does (`still-motion`).
- `sleep <seconds>` is for the rare step nothing on screen marks. Prefer a
  snap with text; a sleep is a guess about a machine's speed.
- `type "<line>"` types the line a keystroke at a time, 45–90 ms apart and
  jittered, in one tmux command the way `press` sends its keys, so a loaded
  host cannot stretch it. It is for a scene someone watches — the README's
  recording — and `keys` is unchanged, so a scene that is only a test stays
  as fast as it was. `hold <seconds>` is `sleep` under the name that says
  why: the pause a viewer of the recording needs on a screen that has
  settled, before the next key.
- `wide <cols> <step>` runs the step only where the pane is at least `<cols>`
  wide, and `narrow <cols> <step>` only where it is narrower; the two stack
  (`narrow 130 wide 110 snap …`). The gate drives a scene at its own `size`,
  and `COLS` drives it at any other, so a snap on a row that exists only past
  a breakpoint — the inspector rail at 130, the whole breadcrumb at 110 — is
  written once per side of it, each waiting on what that side draws, rather
  than leaving the scene to stop there at the narrower width.

A snap whose text never appears, or whose capture lacks a compared string,
fails the run, so every scene is also a test, and the exit code of
`make tui-shot` is its verdict.

`make tui-check` drives the scenes `TUI_JOBS` at a time (default 3;
`TUI_JOBS=1` is the serial run) through `scripts/tui/check.sh`, which prints
each scene's output whole once it is done, drives every scene whatever fails,
and ends on one line — `47/48 scenes passed · esc-fold failed at 05-rewind` —
with a non-zero exit on any failure. A scene stopped by its `requires` is not
a failure and is named apart, with its reason (see `requires` below). On a
loaded host, lower `TUI_JOBS` before reading a timed-out snap as a broken
scene: every scene is a binary, a tmux server and a scripted model, and a
snap waits a fixed time for its text.

**A step that counts on the screen's order waits for the order first.** A
scene that presses `j` three times to reach a row is betting the rows are
where it last saw them. Where something the scene does not drive — a child's
request held on a clock, a stream still arriving — can move them, snap on the
state that fixes the order before the keys that walk it, and compare the
destination after them. That is the answer to a load flake, and a retry is
not: the harness has no way to tell a press that was lost from one that was
merely slow, and pressing again after a slow one acts twice.

The first line of `steps.txt` names the program tests that walk the same
route inside the gate — `# program test: TestProgram_A, TestProgram_B`,
continued on `#   ` lines and closed by a bare `#` — or, where no program
test can, `# program test: none — ` and why. The route is the keys to the
surface and the stream that feeds it; a scene is run only where there is a
terminal, and the program test in `internal/ui/chat` (or `internal/ui` for
the one-shot) is what fails on every platform when the key stops reaching
it. `TestScenes_EachNamesItsRoute` refuses a scene whose head names a
test nobody declares, or says none with no reason.

`size` is a file only a scene with a width to insist on needs — `144 40`,
columns then rows — and `launch` is the other optional file, for a scene
that is not a session:
one shell line naming what the pane runs, with `$SHHH_BIN` the built binary.
Without it the pane runs `shhh code`. `shhh cmd` is a separate entry point —
there is no key that reaches the one-shot from a session — so a scene for it
says so here rather than typing its way in, and the same line is where a
scene pipes into a surface to see what it does with no terminal on the other
end:

```
clear; echo 'list open ports' | $SHHH_BIN cmd; $SHHH_BIN cmd 'find what is listening'
```

The line is read by one shell, inside the run, under every mode — a plain
drive, `--attach` and `--record` alike — so `$HOME`, `$XDG_CONFIG_HOME` and
`$PWD` in it are the run's own home, settings directory and workspace, and
either kind of quote means what it means in `sh`. Put a `clear` between runs
of a surface that draws inline, because the one-shot clears nothing on the
way out and a capture would otherwise hold two screens.

`launch` is also where a scene changes a setting. `drive.sh` writes the
run's own `$XDG_CONFIG_HOME/shhh/config.toml` before the pane starts, and it
holds `[behavior]` with `provider_retries = 0`, so that no scene sits out a
retry wait it did not ask for. Where the replies file has no queue header it
also holds, ahead of that, `[summary]` with `title = false` and
`resume_interval_turns = -1`: a scene written without queues is about
neither the session's title nor its standing account, and keeps both off
rather than drawing the provider's own answers to them. It also holds
`[trust]` with `review_disabled = true`, so a scene that writes a skill or a
suite starts on the session rather than on the trust review, unless the scene
directory carries a file named `trust-review`, as the `trust-review-*` scenes
do, and `[lsp]` with `disabled = true`, because which language servers a host
has changes the sentences a session writes about them and so where a capture
wraps. `[behavior]` is always the last table, so a
bare key appended with `>>` lands in it — `command-errors` appends
`command_timeout_seconds = 1` that way — and never under the switch.

A scene that needs another `[behavior]` value rewrites the file whole from
its `launch`, ahead of the binary — appending a second `[behavior]` table is
invalid TOML, and the file no longer loads. `retry-wait` is the example: it
writes `printf '[behavior]\nprovider_retries = 3\n' >
$XDG_CONFIG_HOME/shhh/config.toml && $SHHH_BIN code` to give the built-in
bound back. A rewrite takes the queue-less switch with it, so the title and
the account are asked again, and the provider answers them on its own as
above rather than from the turn's script. A table the harness does not write can be appended
with `>>` instead, which is what `chat-reads-web` does with
`[web]\nallow_private = true` so its fetch can reach the loopback fixture;
the moment the harness writes that table too, the append has to become a
rewrite.

The README's pictures come from scenes of their own, `scripts/tui/scenes/readme-*`,
drawn by `scripts/tui/readme-pictures.sh`. A harness scene is a test and its
words say so; a README scene walks the same route with the words of real work
and names the model `example-model` in its `launch` (`SHHH_MODEL=example-model
$SHHH_BIN code` — the harness exports its own before the line, so the line
wins). They run under `make tui-check` like every other scene, so a picture's
scene cannot rot.

`requires` is the third optional file: what the host must have for the scene
to pass at all, one word a line, and the one word is `containment`. A scene
that waits on a child's command card — `agents-reach`, `fanout-lanes`,
`manager-offers`, `readme-fanout`, the four that wait on `needs you` — needs a
mechanism that can contain a writer, because a writer's command nothing can
contain is refused before its card is drawn
(`docs/capabilities/containment.md#containment-can-be-required`). A Mac always
has Seatbelt; a Linux box needs bubblewrap *and* unprivileged user namespaces,
which is why the CI job installs it and runs `bwrap --unshare-user --ro-bind /
/ true` before `make ci`. `drive.sh` makes the binary's own probe before it
starts anything and, where the host has no mechanism, stops the scene in one
line saying so, rather than letting the snap wait out `WAIT` for a card that
cannot come. That stop exits 3 rather than 1 and says why on a `declared
unable:` line, and `check.sh` counts it apart from a failure: the sweep's
last line carries `, 4 declared unable here` and the reason with the scenes
it stopped, and the exit status stays zero when nothing else failed. A host
that has the mechanism drives those scenes like any other, so the CI job,
which installs bubblewrap, still runs them. A new scene that waits on a
child's command card carries the file too; nothing else is a reason to
declare one, and a scene that fails on a host that has what it declares is a
failure.

Pick the width. `COLS` is the terminal, and the four the goldens use are 60,
80, 110 and 130 — the breakpoints in `docs/interface/principles.md#one-grid`.
Capture at the width the item names, or at the narrowest the surface must
fit at when it names none, and at a wider one if the surface changes shape
across a breakpoint.

## Tick the criterion

An acceptance criterion about a surface reads, in the item's own words:

> Driven capture: a scene at `scripts/tui/scenes/<slug>/` that reaches the
> card through the built binary (`make tui-shot SCENE=<slug> COLS=60`), its
> `.txt` read against the artboard and its picture looked at before this box
> is ticked.

Ticking it means: the scene is in the tree, the run passed, and you read the
capture — say what you compared it with. A surface no scene can reach (a
print-mode row, a served session's event) says so in the criterion rather
than leaving it out.

## What bites

- **The scripted model is openai-compatible SSE only.** That is the dialect
  a `base_url` alone redirects, the same choice the CLI's print-mode tests
  make. A scene cannot exercise the Anthropic or Gemini stream loops.
- **Two scenes at once do not collide.** The provider asks the kernel for a
  free port, binds it and says which one it took, and the tmux server is named
  for the run, so a second checkout's `make tui-shot` cannot take the first's
  port or kill its server. Set `PORT` or `SOCK` only to pin one somewhere you
  can look for it.
- **A worktree needs nothing extra.** The tmux socket lives in a directory of
  the run's own under `$TMPDIR`, removed with the run's other scratch — not
  under `bin/tui/<scene>/`, whose path is the checkout's and overflows the
  104-byte cap on a Unix socket from anywhere as deep as
  `.claude/worktrees/<name>/`. There tmux fails with "File name too long" and
  every snap times out, which reads as the scene being broken rather than the
  path being long. An inherited `TMUX_TMPDIR` still wins, and a socket path
  over the cap even so is named and stops the run before the provider starts.
  `make tui-longpath`, which `tui-check` runs after the scenes, is the check
  that keeps it that way.
- **The pane is 120×40 unless told.** A scene whose surface only exists
  past a breakpoint says its own size in a `size` file (`144 40`, columns
  then rows), so `tui-check` runs it where it means to be run; `COLS` and
  `ROWS` on the command line still override it. `ROWS` matters as much as
  `COLS` for anything bound by the forty-per-cent panel rule.
- **The keyboard is the same on every host.** The run reads its knobs from
  the environment — `SHHH_BIN`, `COLS` and `ROWS`, `OUT`, `WAIT`, `COMPARE`,
  `SHHH_TUI_SLOW`, `PORT` and `SOCK`, `TMUX_TMPDIR` and `FAKE_PACE_MS` — and none of them
  picks a keyboard: nothing ships on alt, so a scene's keys and its snap text
  hold on a Mac as on Linux
  (docs/interface/reserved-keys.md#one-keyboard-on-every-platform). The one sentence
  that follows the host is `/help`'s word moves (`option+←`/`option+→` on a
  Mac), so a snap does not wait on it.
- **`SHHH_TUI_SLOW=1` is the loaded host's ceiling.** A snap waits for its
  text and returns the moment it is drawn, so the wait is a fact; what the
  host decides is only how long a missing text is waited for before the run
  calls it missing. With `SHHH_TUI_SLOW=1` in the environment that ceiling is
  60 seconds rather than 20, and a compared string is looked for again for 6
  rather than 2, so three gates side by side do not read as broken scenes.
  The batch orchestrator sets it; an explicit `WAIT` or `COMPARE` still wins.
  It never makes a passing run slower, and it is no cure for a step that
  races the binary: a key pressed inside a window the binary times, or rows
  walked before they have settled, needs the settle steps below, not a
  longer wait.
- **A card that lands just after a keypress drops the next key.** An
  approval card arriving within 400 ms of the last key opens a grace window,
  and a decision key pressed inside it is discarded by design
  (docs/interface/surfaces.md#the-approval-card). A spawn card lands a moment
  after the Enter that sent the sentence, so on a fast host its snap is taken
  inside the window and a `y` straight after it is thrown away: the card
  stays up and the scene reads as flaky. A scene sleeps a second before
  answering such a card — `snap`, `sleep 1`, then `keys y`, as `fanout-lanes`
  does.
- **A second press is timed by the binary, not by the scene.** `again quits`
  stays open two seconds on the binary's clock, and a snap on it followed by
  `keys C-c` spends that window on capturing the screen and starting
  processes, which a loaded host can stretch past it: the second press arms
  the window again and the exit snap times out. A scene that captures the
  armed hint lets the window shut (`sleep 2.5`, a lower bound the clock
  keeps) and then quits with `press 0.3 C-c C-c`, whose gap the tmux server
  keeps, as `command-errors` does.
- **The start screen is the first frame.** A scene that types straight away
  is typing over the pick list, which is fine — the draft takes it — but the
  first snap should be the start screen, so a change to it is seen.
- **Do not assert a capture against a golden's ansi block**, and do not
  commit captures. The scene is the record.
