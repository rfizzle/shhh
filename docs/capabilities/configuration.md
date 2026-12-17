# Configuration

## Two files, one resolution order

Settings live in a TOML file in the platform's conventional configuration
directory, and a checkout may keep a second one of its own at
`.shhh/config.toml`. The first is called the global file and the second
the project file. Every value resolves most-specific-first: an explicit
flag, then the environment, then the project file, then the global file, then a
default.

Four keys have the top two ranks, and they are the ones a single run is most
often started with a different answer to: which provider, which model, its
key and its reasoning level, all under `[provider]`. The provider's base URL
has the environment rank and no flag. Every other key is a file or the
default — there is no flag and no environment variable for it. The model has
one rank more: each surface's own model key sits between the environment
and `provider.model` (see
[below](#each-surface-can-have-a-model-of-its-own)).

No setting reverses this order. That uniformity is worth more than the
flexibility of special-casing, because it is what makes a wrong value
*findable*: a user who can predict where a value came from can fix it. Every
surface that shows a value says which rank it came from, the checkout
included, for the same reason.

The two files merge key by key rather than one replacing the other. What is
true of a repository — which commands run without asking, which mode a
session starts in, which model reviews here — travels with the repository;
what is true of the person stays in the global file, and a key the project file
does not name is left exactly as they wrote it. A whole-file project config
would make everyone who clones the repository restate their provider and
their key in it, which is why nobody in the field does that either.

Five keys are the exception, and they extend rather than replace:
`behavior.command_allowlist`, `behavior.command_denylist`,
`behavior.read_only_commands`, `behavior.scope_dirs` and `web.deny_hosts`. A
checkout adding a command to the allowlist cannot know what is already on
the person's list, so replacing would quietly take away commands that have
nothing to do with this repository — and the symptom is a session asking
about `ls` again with nothing on screen to say why. The deny list unions for
the same reason read in the other direction: a checkout may add a command it
does not want run here, and may never drop one the person refuses
everywhere; `web.deny_hosts` is the same rule about the same act one layer
out, which is why the host list a checkout may *not* set is the allowing
one. The checkout's scope directories are resolved against the checkout, so
a relative path means the same directory in every clone. A sensitive
directory among them is not granted, as below. Every other list is a complete answer and overrides
like a scalar.

A short set of keys is refused in the project file, whatever the answer
to trust was. Each is a key whose value in a checkout is a value in every
clone of it, or one that reaches past the tree onto the machine:

<!-- BEGIN generated refused keys — written by `make docs` from projectRefusals in internal/config/project.go; edit the list, not this. -->

| Key | Why not | Then |
|---|---|---|
| `provider.api_key`, `web.search_api_key` | a credential in a checkout is a credential in every clone of it | the session starts without it and says so |
| `provider.api_key_env` | it would let the checkout choose which of your variables is sent as the key | the session starts without it and says so |
| `provider.base_url` | it would let the checkout choose which server your provider key is sent to | the session starts without it and says so |
| `web.allow_hosts` | it would let the checkout decide which hosts a session reaches without being asked; a checkout may add to web.deny_hosts and only add | the session starts without it and says so |
| `web.search_url` | it would let the checkout decide which machine every search in the session is sent to | the session starts without it and says so |
| `otel.endpoint` | it decides which machine the session's record is sent to, and the collector token in your environment goes with it | the session starts without it and says so |
| `web.search_api_key_env` | it would let the checkout choose which of your variables is sent as the search key | the session starts without it and says so |
| `secrets.env` | it declares which of your environment variables a session may spend, which is about the machine rather than the tree | the session starts without it and says so |
| `[sandbox]` | it decides what a contained command may reach, which is the containment itself | the load stops |
| `agents.require_sandbox` | it decides whether a writer's commands are contained, which is the containment itself | the load stops |
| `secrets.env_mask` | it decides whether an assistant command is handed the credentials in your environment, and the same word tightens or widens by its value | the load stops |
| `mcp.env_mask` | it decides whether a stdio server is handed the credentials in your environment, and the same word tightens or widens by its value | the load stops |
| `behavior.classifier_backend` | the decisions backend is not sent your classifier wording, so a checkout choosing it could drop refusals that wording adds | the session starts without it and says so |
| `behavior.classifier_threshold` | a lower bar lets more calls run without asking, and a checkout may add a refusal but never take one away | the session starts without it and says so |
| `[mcp.servers]` | a server is a program to start, and a checkout names its servers in .shhh/mcp.json instead | the session starts without it and says so |
| `[hooks.entries]` | a hook is a command to run, and a checkout names its hooks in .shhh/hooks.json instead | the session starts without it and says so |
| `[prompts]` | it points at a file anywhere on the machine and replaces what a session is told | the session starts without it and says so |
| `appearance.theme` | the colours under your eyes are yours to choose, not the repository's | the session starts without it and says so |
| `todo.root` | it names a directory on the machine, and a session standing in this checkout reads this checkout's backlog whatever it says | the session starts without it and says so |
| `[trust]` | it decides whether you are shown what a checkout would load before it loads, which is yours and not the checkout's | the session starts without it and says so |

<!-- END generated refused keys -->

Refusing them rather than leaning on trust alone is the second gate: the
field's other harnesses let a project file set nearly anything, and trust is
one answer given once, months before the commit that adds a key to that
file.

### A refused key is skipped and named

A refused key is not read: it is never copied into the settings, the session
starts on the person's own value for it, and every place that names the
project file names the key as not read, with the reason and the file it
belongs in. That is the session a checkout gets that does not trust the file at
all, so a refused key gains the checkout nothing by being written, and a
file a person accepted on Monday does not keep a command from starting on
Friday because a teammate added a line.

Four entries stop the load instead, the way an unknown key does: the
`[sandbox]` table, `agents.require_sandbox`, `secrets.env_mask` and
`mcp.env_mask`. They are the containment itself and the mask on what a child
process is handed from your environment, and the same word in them tightens
or widens by its value, so a session that skipped the line would be less
contained than the file it names says, which is the one failure the gate
exists to prevent. A refusal
added later stops until it is deliberately listed as skippable. When the file
names both kinds, the load stops and names only the stopping ones.

A checkout may still choose the provider, and the key in your own provider
settings is written for the provider you chose: a provider that only the
checkout's file chose is not offered it, nor the `SHHH_API_KEY` variable,
which is the same key exported. It starts on that provider's own variable or a
key given with `--api-key` if you have one, and otherwise says that the
checkout chose the provider, that your key was not sent to it, and which
variable to set. Your own `provider.base_url` is withheld from it the same
way, since it belongs to the endpoint you chose it for, and the provider
starts on its own address.
A provider you named yourself, on the command line, in `SHHH_PROVIDER` or in
your own file, or one the checkout names that you already use, keeps the key
and the base URL. The two OpenAI dialects count as one provider.

A sensitive directory in `behavior.scope_dirs` is dropped and named, one
line per directory, and the ordinary ones beside it are granted: the reason
is about the directory, and the sibling the key exists for is still wanted.

It is said where the person looks: on the key's own row in the trust
review before the accept, in the start screen's settings row, in `/status`,
in the doctor, and on the line printed beside the trust note before a
session that has no screen to say it on. The model is told nothing new; it
meets the person's own settings, and a skipped key does not invite it to
negotiate for one.

The project file is read only where the checkout is trusted. Until then
it is withheld with the rest of what the checkout declares and named on the
start screen, in `/status` and in the doctor's trust row, and the session
runs on the global file alone. A write shhh makes to it — `config set` or
`config init` run in the checkout — leaves a trusted checkout trusted and
says the value is in force from the next session; in an untrusted one it
says the file is not read here and that `shhh trust` loads it.

A write lands in the file of where it is run. `config set`, `config init`
and the config screen's `[ctrl+s]` — `shhh config` and `/config` alike — write
the project file when run in one, because standing in a repository and
setting something up is the common case, and the global file is the
one they name: `--global` writes it from anywhere. Run outside a
checkout, or in the home directory itself — a home that is a repository of
dotfiles is still where the global settings are written from — the
bare command writes the global file. In a checkout a key from the set
above is refused before anything is created, with the reason and the
`--global` that reaches the file the key belongs in; the screen refuses it
as it is staged and names its own key instead of the flag, and while the
write targets the project file it draws every row from the set above off,
reading `global only` with the reason beside it
([the settings screen](../interface/surfaces.md#the-settings-screen)).

Standing in a
checkout, the screen has both files to write and a key that moves the
write between them, with the header saying which file the write reaches:
`/config` is reached from inside a session, where there is no flag to
pass, and a key only the global file may hold — a credential, a
requirement for containment — would otherwise be one nobody could write
without leaving the session. `--global` on `shhh config` only chooses
which file the screen opens on. The slash commands that save their answer — `/model
default`, `/reasoning`, the `/ui` toggles — write the global file, because
what they save is a preference about the session rather than about the tree.
A write to the global file for a key the project file overrides is made and
says so: that file is read in every other checkout, so refusing it would
punish them for where they were standing, and a confirmation that let them
believe the value took effect here is the one thing it must not do.

Two keys name a value rather than holding one. `provider.api_key_env` and
`web.search_api_key_env` are the name of an environment variable, read at
start and read ahead of the `api_key` and `search_api_key` beside them —
the same shape MCP headers, `secrets.env` and gateway profiles already take,
and for their reason: a file that holds a credential is a credential in
every backup, sync and pasted issue of that file. The two that hold one stay
for a release and the doctor warns on them. This is not another rank; the
variable is the answer that file gave, and everything above it still
outranks it.

The same reason decides what happens to a key the file names that no setting
reads. It is refused, with the file, the key and the nearest key it might have
been, and nothing starts until it is fixed. A file that loaded past it would
leave the default in force while the person reads their own file and cannot
see why — the one failure this arrangement exists to prevent — and a warning
is not enough, because a warning on the alternate screen is painted over and
one on stderr before a headless run lands in a log nobody tails. The doctor's
config row carries the same refusal, so that is where to read it.

## Each surface can have a model of its own

A one-shot command, a conversation and a coding agent are different work.
The command a person wants back in a second is not what a reasoning model is
for, and a session that edits a repository is not what the fastest model is
for — so one `provider.model` for all three makes one of them pay for the
other's choice. Each surface therefore reads a key of its own:
`provider.cmd_model` for `shhh cmd` and the shell hotkey,
`provider.chat_model` for `shhh chat`, `provider.code_model` for `shhh code`.

The model resolves `--model`, then `SHHH_MODEL`, then the surface's own key,
then `provider.model`, then the provider's default. A file that names none
of the three runs exactly as it did before they existed. The flag and the
variable still decide every surface's model at once, because they are the
answer for one run and a run is one surface.

A surface is the command a session is, whichever way it was started: a
`--print` run and a served session take the key of the session they are, a
backlog run's stages take `code_model` in a run whose steps write and
`chat_model` in one that only reads — those are the commands they run — and
`shhh eval` takes `code_model`, since its cases are `shhh code` runs. The
keys sit in `[provider]` beside the model they narrow, the way
`behavior.classifier_model` narrows one mechanism's, and a checkout may set
them as it may set `provider.model`.

Which key chose the model is said wherever the model is: `/model` states it
beside the current model, in its answer and on its picker alike,
`/model default` says when the surface's key outranks what it writes, and
the doctor's model row names each surface key that is set. A key the
project file set is named with that file —
`provider.code_model in .shhh/config.toml` — because a project's choice read
as the global file's sends them to a file that did not decide it. The bounded mechanisms keep a key each, for the same reason —
the classifier, the card's explanation, the readings, a snippet's
description, the backlog's readings and the profile drafter — and each one
left unset uses the model it used before it had one.

## A session can hold a value no file does

A bounded call's model is the one setting a person is likeliest to want to
move in the middle of the work: the classifier is slow on the model it is
on, or the readings are spending more than they are worth, and the question
is whether another model does it better — which is answered by trying it for
an hour, not by editing a file that every later session will read. So the
settings screen in a session can take a flow's model for **this session**
alone, the way `/model` switches the session's own model without writing
anything.

The screen has no separate act for it. A flow's model is staged like every
other row's, and the session takes it as it is staged: until it is written,
`unwritten` on the row means this session only. Writing it to the file the
header names does not move the session, which is already on it. Leaving the
screen does not give it back either: a value the session took stays on the
session, and the screen opened again reads it as `session` in the source
column and counts it among the changes unwritten. The way to give one back is
the row's reset, which puts the session on what the file holds. A session that
ends holding such values says so once on the way out, by name, because the
next session starts on the files.

A value held before it is written is written nowhere. It is staged against a
file, it is in neither file yet, and it dies with the process unless the
write follows: the next session starts on what the files say. It takes the rank above the files for
the session that holds it, because it is a choice made for that one run —
the rank a flag has, given from the chair instead of the command line — and
the screen says so on the row, with `session` where the file's source would
be, so the one value in the session that no file explains is the one value
the screen does not leave unexplained.

It takes hold at the flow's next call. Each flow asks for its model when it
makes a call rather than once when the session was assembled, and keeps the
answer for the whole of that call, so a reading already in flight finishes
on the model it began with and the next one is sent on the new one. The
session's record states the models the rest of the session is asked on from
the moment one moves, and every row a session boundary opens after that
carries it too, because a comparison split on the classifier's model is
asking which model judged the calls.

A flow no session sends changes nothing in the session: the one-shot's
description belongs to `shhh cmd`, and the compaction the chain describes is
an unattended run's, since a session compacts on its own model. Staging and
writing them is the same as any other row.

## One layout everywhere

Three directories, and the same three on every platform: settings where a
person edits them, state where the program keeps what it recorded, cache for
whatever can be fetched again. The XDG environment variables decide where each
one is when they are set, and there is a conventional default under the home
directory when they are not.

There used to be a second layout — macOS read a single `Library` directory for
all three — and it cost more than it bought. "Where are my settings" became a
question with two answers and no way to tell from outside which one a given
machine would give; a Mac with an XDG directory *and* the platform one had two
config files, only one of which was ever read; and it was the one place where
the settings a person edits and the database they never open sat in the same
directory, which is exactly the distinction the other platforms were keeping.

Conventional per-platform placement is a real principle and this is a real
departure from it. It is made once, in favour of the property that a user can
predict where their own settings are — the same property the resolution order
exists for.

Windows is included in "everywhere", and is the same departure rather than a
second one: settings sit under the home directory there too, not in AppData.
It is what git, ssh and half the tools on the machine already do, the XDG
variables still decide it when they are set, and one answer to "where are my
settings" is worth more than each platform's own.

## A migration is a doctor check

Old layouts are not read. A version that changes where something lives stops
looking in the old place entirely, and what would have been a permanent
fallback becomes a check in `shhh doctor` instead.

The check states that this machine is still shaped the old way, what that
costs in the words of what the reader will find missing, and exactly what
would move. Where the change is one the program can make correctly on its own
it also offers to make it, after asking. Where it is not — two files both
claiming to be the config, and only the person who wrote them knowing which —
it says so and leaves the decision alone.

The two alternatives are worse in opposite directions. Migrating silently at
startup makes a change the reader did not ask for and cannot watch, on the one
run where they are least able to reason about it. Reading both layouts forever
means a decision that was supposed to be over is paid for on every startup,
indefinitely. Detecting costs a stat in a command nobody runs in a loop, and
the reader finds out at the moment they went looking for why something was not
where they left it.

`shhh doctor --migrate` carries out every migration the machine still owes and
prints what changed, instead of running the checks.

## Editing it asks first

The interactive editor is a surface that changes your machine, so it is one
that confirms before it writes.

Diagnostics do not repair. When a check fails it *names* the fix and shows it
to you; applying it is a separate act on a screen built to ask. A diagnostic
tool that silently repairs things is one you cannot use to find out what is
wrong.

A pending migration is the exception, and so is a settings file behind the
table (below); each is one because it is not a
repair: nothing is broken, the machine is merely shaped an older way, and the
change is mechanical rather than a judgement about what you meant. It is still
offered rather than made — the same confirm the editor uses, on the row that
found it — so the rule that holds is the one about asking, not the one about
diagnostics being read-only.

## A write changes one line

A write from any surface — `config set`, the config screen's `[ctrl+s]`, a slash command
that saves its answer, `shhh mcp add` — changes the key it was asked to
change and leaves every other byte of the file as the person wrote it: the
order of the sections, the blank lines, and above all the comments. The file
is theirs. A three-line file with a comment saying why is a record of a
decision, and a write that hands back eighty lines with the comment gone has
destroyed the record to save one value.

On the config screen the write is `[ctrl+s]`, the chord every write is, and it
writes at once: the screen does not ask, it says what it did. The receipt
names the file and the keys (`wrote 2 changes to .shhh/config.toml ·
provider.model, behavior.command_timeout_seconds`), on the screen's foot row
and in the transcript, and a write that fails names the path and the reason
and leaves the changes staged
([the settings screen](../interface/surfaces.md#the-settings-screen)). A
written setting reaches the model only as the next session's configuration,
except a flow's model, which the session took when it was staged.

The allowlist line `/patterns` proposes is one of these writers. Where you
were asked about the same command and allowed it every time in session after
session, the record offers to add it to `behavior.command_allowlist` in the
project file, `.shhh/config.toml`, and the card shows the change to that
file before anything is written — the one line the list is on, with the new
entry in it — so what you agree to is the line the file will hold
([`sessions-and-memory.md`](sessions-and-memory.md#memory-is-what-shhh-knows-about-your-project)).
It adds to the list that file already holds, never to a list another layer
set, and an entry already there is not offered.

A key set to its zero value is taken out of the file rather than written as
zero. Unset means the default, and for a few keys zero and unset are not the
same fact — a negative round limit is a limit removed, and a written zero
beside a comment saying "unset means the default" is a value nobody chose.
The file never holds a zero the person did not type.

A file that does not exist is created holding only what was written, under
its section header. A file that does not parse is refused untouched: the
person is told, and the write is theirs to make once the file reads.

## An older file is brought up to date

There is no version number in the settings file. The settings table is the
version, and a file is *behind* it in two ways, read off the file's own
text:

- **a key it neither sets nor lists** — one that arrived after the file was
  written, which the file therefore has no commented row for to find, and
- **a key it holds under an old name** — the one kind of change the table
  alone cannot describe, since the old spelling is no longer a key at all.

A wording is never behind: no file is the built-in, which is always current.

A file that lists no key as a commented row was never a list of every key —
it is three lines somebody wrote on purpose — so no key counts as new to it.
A key that moved counts whatever the file looks like.

`shhh config init --update` brings the pair up to date instead of refusing
the files that are already there. It follows the same scope as the bare
command: in a checkout it updates the project pair, without the keys a
checkout may not decide, and `--global` updates the global pair. It edits the file the
way every other write does, one line at a time:

- every key the file does not mention is added as a commented row at its
  default, under the sentence that says what it decides — exactly as a fresh
  `config init` writes it, and at the place the scaffold's order puts it
  among the rows the file already has;
- a key that moved is written under its new name, with its value and any
  comment trailing it on the line carried byte for byte, and a comment above
  it saying where it came from and when it moved;
- a wording file whose text equals its built-in, trailing whitespace aside,
  is deleted and named, since it changes nothing now and falls behind the
  built-in the day that moves; a file that differs is yours and is never
  touched;
- for the global pair, a `keybindings.toml` that is there gets a commented row
  for every key it neither binds nor lists, as the scaffold writes it — under
  the table it belongs to where the file has that table, and as a table of
  its own at the end where it does not — with every binding it holds kept
  byte for byte. One that is not there is not written.

**Values are never changed by an update.** Every value the file sets stays
where the person wrote it, with every comment, blank line, MCP server and
hook around it; the only line that moves is a renamed key's. The result is
decoded before it is written and must hold exactly the values the file held,
with each moved key under its new name — anything else refuses the update
and writes nothing. So does a file naming a key that is neither a setting nor
a rename, which is a typo to settle first, and a file setting a key under
both its old and new names, which only the person can choose between. What
the writer cannot carry is a comment on the lines *above* a renamed key: it
stays where it was, because nothing says whether it described that key or
the section it opened. The write goes through a temporary file, synced to the disk, and a rename,
so a failure — the power going included — leaves the file as it was, and a
file already current is not written at all. Every file shhh writes into
either pair, a wording included, is written that way, because a wording cut
off part-way would be loaded as a wording. `--stdout --update` prints what would be written.

A key that moved keeps working until the file is updated
([below](#a-renamed-key-keeps-working)). `shhh doctor`'s `config` row warns when the
file is behind — `behind by 4 keys · 1 renamed · 2 wordings` — and offers
`[a]` to run the update, asking first as a migration does; the offer is the
row's own, since the row names the file. The config screen's header says
`outdated` beside the path, and nothing more.

## A renamed key keeps working

A setting that changes its spelling does not stop the file that holds the
old one. From 1.0 the old spelling is read as the new key, in the person's
file and in a checkout's alike, until the next major version removes it
([`compatibility.md`](../compatibility.md#how-a-covered-thing-is-retired)).
The mapping is made as the file is read, before anything checks or merges it,
so every rule that rides on a key applies to it by its new name: a checkout
that spells a deny-list key the old way still only adds to the person's list,
and one that spells a key it may not decide the old way has it skipped and
named, exactly as the new spelling would. A file that sets both spellings is
read by the new one, and the old line is ignored. A file that writes one
table under two letter cases is read, or refused, exactly as it would be
without the mapping, because which of the two wins must not depend on a
spelling elsewhere in the file.

The start says so once, on stderr, where a person is at a terminal: the
file, both spellings, and the command that rewrites it — or, where both were
set, that the old line is to be deleted, since the update will not choose
between two values. A headless run, the protocol server and the backlog
runner say nothing there, and the doctor's `config` row lists each old
spelling the file holds. The model is not told: nothing about the work
changed, so the notice is never part of a conversation or a record.

Every key renamed so far is a model name that kept its value's shape, and
none is a safety setting. The keymap file has no renames: a key there that
"moves" is a binding the person changed, not a spelling.

## A value is refused before it is written

A setting takes a shape — a number, a boolean, one of a few words — and a
value that is not that shape is refused, naming the key and what it wanted.
Nothing is written and the file is left exactly as it was.

The alternative is worse than it sounds, because the natural failure of a
loose parser is not an error but a *plausible* value. A retention measured in
days, given a word, becomes zero; zero is not "no bound" here but "keep
nothing", and the next startup prunes the history the setting was meant to
protect. A flag given `yes` becomes false, which is the opposite of what was
asked for and looks in the file like a decision. Both report success. Neither
is visible until the thing they turned off is missed.

The words a value may be are judged by the same code the running session
judges them with — one list of permission modes, one of reasoning levels, one
of cache lifetimes, one of containment profiles — so `config set`, the editor
and the slash commands
that save their answer all refuse the same value for the same reason. A
second list, written beside the writer for convenience, is a list that
eventually disagrees with the first, and the disagreement shows up as a value
that saved cleanly and does nothing.

A negative is a value where a key says what a negative means — no round
limit, no command timeout, an interval that never widens — and a refusal
everywhere else. Elsewhere a minus sign is a slipped finger, and what it
writes is a ceiling nothing can satisfy: a setting that reads as present and
turns its feature off.

A range is not a shape, and a number outside one is held to it rather than
refused. The inspector rail's width is the case: it takes `auto` or a column
count, and a count outside what the surface has room for is a request the
layout narrows, not a mistake — the answer to "72 columns of rail" on a
terminal that cannot seat one is the widest that fits, and the surface says
so where it reports the layout. Refusing it would leave the reader with the
width they already had and no way to tell which limit they hit. What is
refused is a value that is neither the word nor a count, because that is a
setting with no meaning at any width.

## A failed check says what it will cost you

Diagnostics report in the words of the surface where the consequence will
appear — what an approval will look like, what will run as you — rather than
naming a missing component.

"Bubblewrap not found" tells a user who already knows what bubblewrap is
something they could have guessed. What they need is what changes about their
session, and that is stated instead.

## Project context is opt-in and lives with the project

A project can carry its own context file, created deliberately — by the
command that scaffolds one, or by accepting the offer a session makes on
first contact in a checkout that has none. Neither writes it on the way past.

Most checkouts already carry one, written for something else. A directory's
instruction file is the first of `.shhh/project.md`, `AGENTS.md` and
`CLAUDE.md` that is there and says something — one file per directory, so a
project that keeps the same instructions under two names is not told them
twice, and shhh's own file wins where a project wants to say something only
to shhh. Reading only the first of those was the single thing that made a
repository the rest of the field had already instructed open as if nobody
had ever written anything down for it.

A session reads them all, from the project root down to the working
directory, and the user's own `instructions.md` beside the config file ahead
of all of them. The root is the checkout's, or with no checkout the nearest
directory above that already keeps shhh's own state; where nothing marks
where the project begins the nearest single file above is read instead, and
a boundary something did mark is never climbed past — a sibling checkout's
instructions are not this one's. Order is the whole of it: outermost first, so the file
nearest the working directory comes last and has the last word wherever two
of them disagree. That is the order a model reading top to bottom takes them
in, and it is what lets a monorepo say how the build works at the root and
how one service differs inside it, instead of forcing a choice between the
two. Each file sits under a heading naming its path, so the model can tell
which instruction came from where, and every surface that names them — the
start screen's context line, `shhh doctor`'s project row — lists them in the
same order.

They come with a bound. The set is capped in bytes, and over the cap the
files farthest from the working directory are cut first, because the nearest
one describes the directory the session was actually opened in. A cut is
stated in the heading above the file it happened to: a model following half
an instruction should be able to see that the other half existed.

What a cut file keeps is its head and its end — whole sections from the end
wherever they fit — with a note standing where the middle was, saying how
many bytes went and where the text picks up again. A document that leads with
its shape keeps its rules last, so a cut that kept only the head dropped the
gotchas, the testing rules and the conventions while keeping an overview a
reader could have guessed. Sub-agents are given the same files against a
smaller bound, because a child pays for its prompt out of its own token
budget. Nothing here follows an `@path` import — a line like that is read as
the text it is, not as a pointer to another file.

A checkout's instruction files carry exactly the trust its context file
already carried, and nothing more: they are prose that can only instruct,
read from the checkout the same way and behind the same gate. The user's
`instructions.md` is the user's own writing rather than a checkout's, so it
asks nothing of the project and is read wherever shhh runs.

What a checkout carries layers over what the user has: its agent profiles, its
MCP servers and its skills, each shadowing the user's by name, those
instruction files, and its settings, which merge over the user's key by key
(*Two files, one resolution order*). A value the checkout overrides is said to
be the checkout's by the surface that shows it rather than shown as the winner
alone — otherwise a user reads their own configuration and cannot see why it
is not what they set.

## The mechanism is code, its wording is configuration

A session interrupts its own turns. It asks a long one what it has got, and
it tells one that has wandered which instruction it was judged against. What
those interruptions are for, when each fires, and that a steer asks rather
than accuses are decisions about the product, and they stay in the program.
How many rounds pass, how far the interval widens, how much of the
instruction is quoted back, and the sentences themselves are none of those
things, and they are exactly what someone tuning a session has to be able to
change. So they come out: four numbers as keys, and the wordings as files.
The same line divides a backlog run: what each step is
for is a wording and how its answer is read back is not, so the step
instructions are files too and the marker lines the run parses are appended
after whatever the file said
([`todo.md`](todo.md#the-stage-prompts-are-yours-to-edit)). The keys below are
the steps of the run a checkout of code gets; a project whose run has steps of
its own has a wording per step of its own, found by convention under a prompts
directory rather than by a key here.

The line is drawn there because of what it costs to be wrong on either side.
A wording in the program can only be changed by a build, and a change nobody
can afford to make is a change nobody makes. A mechanism in the file can be
half-configured into a shape the program was never written for, and the
failure arrives in a session, in front of a user, rather than in a review.

**A wording that cannot be read stops the session.** Not a warning and not a
fallback: the path, the reason, and no session. The failure this guards
against is a session running the built-in steer while the person who wrote
the path believes it is running theirs — and then a fortnight of comparison
across two groups of sessions that are in fact one group. Nothing read from
the record afterwards recovers from that, so it fails at the start, where the
person who wrote the path is still watching.

An empty file is that failure wearing a disguise, and is refused the same
way. Nothing has an empty wording to send, so a file a truncated write left
with nothing in it would silently mean "not configured" — the built-in words
back in place, and a record that says the session overrode nothing.

**A wording is a file whose presence is the override.** A file named for the
wording, in a prompts directory, is that wording — nothing has to point at
it. Three directories can hold one and the most specific wins: the trusted
checkout's own `.shhh/prompts/`, then a path a `[prompts]` key names, then a
`prompts/` directory beside your settings file. A key that names a file which
is not there is still an answer and a wrong one, so it stops the session with
the path rather than quietly falling through to the directory below.

The convention came after the keys and mostly replaced them. With four
wordings and no directory for them, a key naming a path was the right shape;
with eleven and a checkout scope, a file that is the override is what agent
profiles and skills already do, and it is what lets one command write a
directory somebody edits without also editing the settings. The keys stay for
the case they were built for: one wording, kept somewhere else.

**A checkout gets the convention and no key at all.** `[prompts]` is one of
the few tables a repository's own settings may not set — it points at a file
anywhere on the machine, and a path in a checkout is a path in every clone of
it. What a repository does instead is put the wording where the wording
belongs, in its own `.shhh/prompts/`, and inside that checkout those files
beat the global ones, per key, so a project that replaces one leaves the
rest of the global answers standing. They are behind the checkout's trust
answer, like everything else a clone asks a session to load, and the start
screen names the ones it handed over.

**One command writes the file you would have written.** `shhh config init`
creates a settings file holding every key, commented out at its default with
the sentence that says what it decides above it. Run in a checkout it writes
the project pair — `.shhh/config.toml` — with the keys a checkout may not
decide left out, and says on each row which pair it wrote; outside one, in the
home directory, or with `--global`, it writes the global pair.

**A prompts directory holds overrides only.** `config init` writes no
wording. A file that is there is the override, so a copy of a built-in would
be an override that goes stale the day the built-in changes; the directory
does not exist until you write a file into it. To change a wording, write
`<key>.md` under `.shhh/prompts/` (a checkout's) or `prompts/` beside your
settings file (yours), holding the whole of the text you want sent: a file
there replaces the built-in whole, and deleting it puts the built-in back. The
built-in text is in the program, not in the docs: `shhh config init --wording
<key>` prints one to stdout, to start a file from (`shhh config init --wording`
alone lists the keys, and an unknown key is refused naming them), and
`config init --stdout` prints the settings, not a wording; the keys are the ones the `[prompts]`
table lists and the steps of the run, and the comment above each says what its
placeholders are. A file that says exactly what its built-in says is reported:
`shhh doctor` names it `<key> — same as the built-in, no effect` as a warning
whose fix is to delete it, and `shhh config init --update` deletes it and says
which.

It is the one deliberate write-everything act, and it is not the flattening
the targeted rewrite exists to prevent: a commented default is not a value in
the file. It also never writes over anything. A file already there — the
settings or the keymap — stops the whole command, which names what is in
the way and offers `--stdout`: the same scaffold printed with your own values
filled in uncommented, so expanding a three-line file is a print and a paste
and never a rewrite behind you. `--stdout` prints the pair the bare command
would write, and the refusal offers it with the same scope — `shhh config
init --global --stdout` where the file in the way is the global one.

The placeholders a wording takes are named in the comment above its key in
the settings file and never in the wording's own file, because that file is
sent to the model as written.

**A wording is part of what a session was sent, so it is part of the
fingerprint.** The record already fingerprints the system prompt as it went
out, which is what puts sessions on either side of an edit to it. A steer file
is sent to the same model in the same session by the same mechanism, and an
override that did not divide the record the same way would be a dial with no
instrument on it. A session that overrode nothing fingerprints exactly as it
did before, so turning the ability on divides nothing by itself.

A file holding the built-in text divides nothing either. It asks the model
for exactly what the built-in asks, and a scaffold that put every session
after it in a different group from every session before it would be dividing
the record on a change nobody made. Whitespace around the edges of the file
does not count, because that is what an editor adds when it saves one.

**The substitutions are checked before anything runs on them.** A wording is
prose with a few values dropped into it — the rounds that have gone, the
instruction to quote back — and a misspelled one is invisible: it reaches the
model as literal punctuation, the value it stood for never arrives, and the
wording still reads like a wording. So a file naming a substitution that does
not exist is refused the way an unreadable one is, and so is one naming a
substitution that belongs to a different wording. Some are sent exactly as
written and take none at all, which makes any of them a mistake there.

## The classifier is configured once

Auto mode's permission classifier has one set of settings and one place they
are read: the model, the timeout, the retries and the wording. Every surface
that has a classifier gets that one — the session, a scripted run in auto
mode, a served session with nobody attached, and the children any of them
spawn — so a timeout raised for one is raised for all of them, and there is no
surface quietly judging calls on a different model from the one you set.

The wording is a prompt file like the others above: replace it and the
classifier is asked your question instead of the built-in one.

`behavior.classifier_backend` chooses how it is asked: `completion`, the
default, for a verdict in words, or `decisions` for a probability held
against `behavior.classifier_threshold`
([`approvals-and-safety.md`](approvals-and-safety.md#the-classifier-can-answer-as-a-probability)).
The second needs a model that offers the Decisions API: OpenAI's own
`gpt-6-luna`, or a gateway profile's model declared with `decisions = true`
on its `[[models]]` line. A replaced wording is not sent there.

A gateway that refuses structured outputs on a model can say so on the same line with
`structured_outputs = false`, and the classifier then asks for its verdict through
its tool instead ([`providers.md`](providers.md#a-bounded-call-asks-for-the-shape-of-its-answer)).
Beside it, `flows` scopes the same declaration to one call, as in
`flows = { classifier = { structured_outputs = false } }`, which leaves the
backlog's reading on the same model sending its schema.

## A failure is written down

A refused request is a row on the screen for as long as the screen lasts.
The log is where it is still legible in the morning, and in another pane
while the request is failing — which is the case it exists for: you start a
tail, you run the thing that breaks, and you watch it break.

It holds what has no other surface. Every request a provider refused, in the
words the failure taxonomy already reads it in, and whatever a library writes
to the standard logger while the alternate screen is up — which would
otherwise be painted over a running session. It does not hold the
conversation: that is in the state directory too, and a log that repeated it
would be a second transcript with none of a transcript's structure.

Two things that are not failures are written here for the same reason: they
have no surface that lasts. A **refused call** — a deny list entry, the safety
table, a directory outside the working scope, a run with nobody to ask —
becomes an error the model reads and carries on from, so a scheduled run that
did nothing has no explanation anywhere by the morning unless it is here; the
line says what was asked for, the first word of the command, the rule that
answered and where the run had got to. And a **window recovery** — old tool
results elided, or the conversation replaced by a summary of itself — is
written with the share of the window either side of it, because a count on its
own cannot tell a run that trimmed once and bought real headroom from one
shaving itself back to just under its own trigger every round, which is the
shape that turns a long unattended run into a bill. Neither is written for a
session somebody is watching: there the refusal is a card that was answered
and the recovery is a line in the transcript, and this file is for what has no
surface of its own.

`logs.level` decides how much is kept. The default keeps everything above, and
the reason to raise it is a machine shipping the file somewhere that charges
by the line — a raise made knowing that what goes missing is the half nothing
else records.

The mechanisms that fail quietly write here too, and they are the reason to
open the file at all. A permission classifier that used up its attempts and
fell back to asking; a session reading that timed out, leaving the block on
the rail standing and stale; a language server that never completed its
handshake; an MCP server that would not connect; commands running with
nothing containing them because this host offers no mechanism. Each of those
changes how a session behaves and none of them stops it, so the symptom is
always something else — more approval cards than usual, navigation answering
out of its fallbacks, tools that are simply absent. Each line names the
mechanism and what went wrong with it, and stops there. It does not repeat
the failing component's own words: where those are a provider's, the refused
request has already written a line of its own here, and where they are a
server's or this host's they are on the screen and in `shhh doctor`, in front
of the person who can act on them. They are also where the paths and the
command lines are, and this file is shared between sessions and outlives all
of them — a diagnostic is not the place to accumulate what a machine was
pointed at.

Nothing is written until something goes wrong. A machine where nothing has
gone wrong therefore has no log file at all, and the reader is told that
rather than shown an empty file shhh made for itself on the way past. Once
there is one it is bounded, and the older generation is dropped when it fills:
a diagnostic that fills a disk is a fault of its own.

Two sessions write to one file, which is what settles how the writing works.
The bound is checked for each line rather than once when a session starts, or
an afternoon of being refused by one provider would have no bound at all; and
a session does not hold the file between lines, or it would go on writing
into a generation another session had already set aside — the failure you
opened the tail for being exactly the one that went missing. A line that
cannot be written is dropped rather than announced, because the only place to
announce it is the screen the session is drawing on, and the next line tries
again: a directory that could not be reached a minute ago can be reached
now.

It is state, so it lives where state lives, and it inherits what that costs
and what it buys — one layout on every platform, and the containment deny
mask, which is why an approved command cannot read the log any more than it
can read the database beside it.

## The keymap file

Keys move in a file of their own, `keybindings.toml`, beside `config.toml` and
the agents and skills directories. It is not a section of the config: a
setting is a value the program reads while it is running, and a keybinding is
read once before anything draws, because the hint that offers a key and the
handler that answers it are one declaration and they have to move together.
The one other time it is read is when the palette has just written it, and
then it is read whole, from the shipped keyboard up, between two keystrokes:
nothing is drawn halfway through, so no screen offers a key it no longer
answers.

A file names a key by where it lives in the keyboard shhh ships — the surface
group, then the act — and gives the keystrokes it should answer to, one as
text or several as a list. Nothing else is in it. The words beside a key stay
the program's, because a key that moved is still the same act, and which
surface a key belongs to is not a thing a file gets to decide.

`shhh keys check` reads a keymap file the way a session start does, the user's
own or one named by path, and prints `ok` or the refusal; it exits non-zero on
a refusal, and `--json` prints the answer as JSON.

It is the user's file and a checkout does not layer one, unlike the settings
above. A repository that could move a key would be a repository deciding what
the keys under someone's hands do, which is a worse trade than project
settings already make.

**A file is applied whole or refused whole.** Half a file is a keyboard nobody
has ever seen, and the person holding it would be debugging against a document
describing neither their file nor the default. A refusal says what it refused
and the keyboard shhh ships runs instead — out loud, rather than swallowed: a
session quietly running neither keyboard is the failure this guards against.

**A key shhh has given up is a line that does nothing, not a refusal.** When a
key leaves the keyboard — the undo, commit, rerun and reopen offers a turn's
close and a backlog run's row once carried, and review mode's staging keys,
went this way — a file written while it existed still names it. That line is
read and does nothing, and the rest of the file applies: the file was right
when it was written, and a keyboard that fell back to the shipped one because
shhh dropped a key would be charging the person for a change they did not
make. The line is named on stderr as the process starts and on the doctor's
`keymap` row, which is where somebody tidying the file finds it. A name the
keyboard never had is still refused, so a typo does not become a line that
quietly does nothing.

**Some acts ship with no key.** The agent manager, the backlog, the mouse
toggle and the key list are reached from the palette and by their commands,
and the reference below lists them as `unbound`. They are still named in the
register, so a line giving one a key works (`agents = "f12"` under `[draft]`),
a line moving another act onto a chord they used to hold is read like any
other, and the file the scaffold writes states them as `[]`, which keeps one
unbound. An unbound act takes no keystroke, so it conflicts with nothing until
a file gives it one. `[]` on an act that ships with a key takes the key away
and leaves the act, by its name, for the palette and its command — which is
what a key of one's own does to the act it displaces — except for sending,
backing out and stopping (`draft.send`, `draft.clear`, `draft.cancel`): no
row or command stands in for those, so a file may move them and may not
leave them with nothing.

Five things a file cannot do.

**It cannot leave one surface answering a keystroke with two acts.** That is
the rule the register of keyed surfaces exists to make checkable
([why](../interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard)),
and a file that broke it would raise nothing at the keyboard — it would
produce whichever act the code happened to check first, on one screen and not
the one beside it. The refusal names the surface, the keystroke and both acts.

**It cannot put a destructive act on a movement key.** Ending a process,
deleting a saved chat, forcing an undo past its confirm: these are the keys a
reader must not reach by reflex, which is why the agent manager kills on a
capital and gave up the lower-case letter to do it
([the rule](../interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard)).
A file that took the letter back would undo that decision from outside the
program, where no review sees it.

**It cannot put a bare key where the draft can take text.** The input is
taking a sentence nearly all the time, so a key live there is a chord and
never a letter: a file that moved the command palette onto `p` would take that
letter out of every prompt the reader ever writes, and nothing on the screen
would say why
([the rule](../interface/principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard)).
Enter and esc are the rule's own two exceptions, since no sentence produces
either, and a takeover's letters stay a file's to move, because a surface
holding the keyboard alone has no sentence to take them from. The refusal
names the keystroke, the act and the surface, and closes on the rule:

```
"p" is a letter while the draft can take text, so it cannot also be "the command palette" on the input; a key live at the input is a chord
```

**It cannot leave a key that moves both ways with one half.** A key offered
as `j/k` or `↑↓` is a single act in two directions, and the keystrokes it
answers are given in pairs — the half that goes back first, then the half
that goes on — which is how a screen knows which way a press meant without
being told the spelling. `move = ["shift+↑", "shift+↓"]` reads the way the
arrows did; `move = "shift+↑"` would be a list the pointer walks up and never
down, with the hint printing a key that half works and nothing saying so. The
refusal names the act and the keystrokes it was given.

**It cannot move a key onto a chord the desktop or the terminal takes.**
Mission Control has `ctrl+↑`, Windows Terminal has `alt+enter`, tmux has
`ctrl+b`, and a hint offering any of them is a false offer on the machine the
reader is holding. The refusal names the chord, who takes it and where
([the inventory](../interface/reserved-keys.md)); a modifier on the arrow,
function and navigation rows is reported everywhere and taken by nobody,
which is where a file that needs a third key should look.

Modal editing is not this. A file moves keys inside the keyboard that already
exists; it does not add a mode with a keyboard of its own.

A file that moves the copy key in reading mode and the pair every
supporting screen moves its pointer with is four lines:

```toml
[reading]
copy = "x"
[screen]
move = ["shift+up", "shift+down"]
```

### A chord can run a command

The one thing a file adds rather than moves is a chord of the person's own
that runs a command line: the `[commands]` table, each key a chord and each
value the line it stands for. The palette's assign key writes the same lines
([a key of your own](../interface/surfaces.md#a-key-of-your-own)), so a file
written by hand and one the palette wrote are one shape.

```toml
[commands]
"f5" = "/context"
"ctrl+x" = "/model "
```

A line runs as if it were typed and sent, refusals and idle-only notices
included. A line written with a trailing space, or naming a command that
needs an argument it does not give (`/edit`, `/skill`), is written into the
draft followed by a space and waits for the rest. The command must be one the
command table knows when the file is read, or the file is refused naming it.

A chord of one's own is a key of the input's and nothing else's. It answers
where the draft holds the keyboard and nowhere else, exactly as the palette's
chord does: inert while any takeover is up, and while the keyboard is
attached to a child, whose commands are not the session's. No leader key and
no second keystroke: a chord is one press, because a mode with a keyboard of
its own is what the file does not add.

The five rules hold for it in the sentences they hold for a moved key, with
the line where the act would be named. It cannot be a letter — the draft can
take text — nor a bare key the draft already answers, such as enter or an
arrow, so it is always a chord: under ctrl, alt or shift, or a function key.
It cannot share a keystroke with an act of the input, counting two spellings
a terminal sends as one byte — `ctrl+/` and `ctrl+_` — as one keystroke. It
cannot be a reserved chord. A command that discards once it has asked —
`/undo`, `/rewind`, `/notes clear` — is held off the movement keys as a
destructive act is, which a chord never is anyway; and it cannot be half of a
pair, because it is one keystroke for one act.

```
"p" is a letter while the draft can take text, so it cannot also be "/diff" on the input; a key live at the input is a chord
```

A command that ends the session, discards work or spends a request without a
question of its own is not a single press: `/exit` and its aliases `/quit`
and `/q`, `/clear` and `/new`, `/compact`, `/logout`, `/skill` with a skill
named, `/load` with a chat named, `/plan drop`, `/todo run`, and the forms that delete with no confirm — `/todo drop`,
`/notes drop`, `/memory forget`, `/secret forget`, `/evidence purge`,
`/sandbox destroy` and `prune`, `/paste drop` and `clear`. A line for one is
refused unless it waits in the draft, where enter is the further question:
`"/exit "` is a chord that types `/exit `. A command that asks before it acts
is bindable, because the press opens the question rather than answering it:
`/undo`, `/rewind`, `/run`, `/notes clear`, `/handoff` and the saved-chat
picker's delete each ask first.

**The shipped keyboard is a file to start from.** `shhh config init`, when it
writes the global pair, writes `keybindings.toml` beside them: every key below
at the keystrokes it ships with, one table per group, each line commented out
so the file changes nothing until one is uncommented. A checkout's pair gets
none, since a checkout does not layer one, and its confirmation says so.
`shhh keys defaults` prints the same file for the person who already has one.
`shhh keys` lists the keyboard this process is running, with a mark on every
key your file moved and the keystrokes it shipped with beside it, and the
chords your file gave command lines first, in a `COMMANDS` group marked
`yours`; `shhh keys
check` reads a file the way a session start will and says `ok` or the
refusal, without starting one. A refused file is also on the doctor's
`keymap` row, which names the file and quotes the refusal, so a keyboard that
quietly reverted to the shipped one has somewhere to be explained beyond the
line printed as the process started. A file written before keys arrived is
brought up to date by `shhh config init --global --update`
([an older file is brought up to date](#an-older-file-is-brought-up-to-date)),
and the same row warns `behind by 3 keys` until it is — counted the way the
settings file's keys are, so a file of a few lines that lists no commented
row is behind by none.

The names a file uses are the register's own, and this table is written from
it. Every group is a file's to move, the screens and cards included: the
rules above are what refuse a move, not a list of keys held back from it.

<!-- BEGIN generated keymap reference — written by `make docs` from the register in internal/ui/keys; edit the register, not this. -->

| Key | Ships as | Does | A file moves it |
|---|---|---|---|
| `draft.send` | `enter` | send the message | yes |
| `draft.newline` | `shift+enter`, `ctrl+j` | insert a newline | yes |
| `draft.queue` | `ctrl+n` | queue the draft for after the turn | yes |
| `draft.queued` | `f2` | see what is queued | yes |
| `draft.editor` | `ctrl+g` | open the draft in $EDITOR | yes |
| `draft.attach` | `ctrl+v` | attach the clipboard | yes |
| `draft.complete` | `tab` | complete a slash command | yes |
| `draft.palette` | `ctrl+/`, `ctrl+_` | the command palette | yes |
| `draft.reasoning` | unbound | cycle the reasoning level | yes |
| `draft.mode` | `shift+tab` | cycle the permission mode | yes |
| `draft.pause` | `ctrl+p` | hold the turn between rounds | yes |
| `draft.history_prev` | `up` | recall the previous input | yes |
| `draft.history_next` | `down` | the next one | yes |
| `draft.history_search` | `ctrl+r` | search the input history | yes |
| `draft.take_suggestion` | `right` | take the suggestion into an empty draft | yes |
| `draft.point_up` | `shift+up` | move the pointer up a row of the pane | yes |
| `draft.point_down` | `shift+down` | down a row | yes |
| `draft.open` | `shift+right` | open or run the pointed row | yes |
| `draft.close` | `shift+left` | close it | yes |
| `draft.page_up` | `pgup` | page the transcript | yes |
| `draft.page_down` | `pgdown` | page it back | yes |
| `draft.reading` | `ctrl+o` | reading mode | yes |
| `draft.agents` | unbound | the agent manager | yes |
| `draft.backlog` | unbound | the backlog screen | yes |
| `draft.next_agent` | `shift+f8` | the next session in the rail's map | yes |
| `draft.prev_agent` | `shift+f7` | the previous one | yes |
| `draft.mouse` | unbound | mouse reporting on or off | yes |
| `draft.key_list` | unbound | the keys | yes |
| `draft.suspend` | `ctrl+z` | suspend shhh (idle only) | yes |
| `draft.redraw` | `ctrl+l` | redraw the screen | yes |
| `draft.answer` | `ctrl+space`, `ctrl+y` | answer it | yes |
| `draft.clear` | `esc` | back out one level, or fold what is open | yes |
| `draft.cancel` | `ctrl+c` | stop, else clear, else quit | yes |
| `search.older` | `ctrl+r` | an older match | yes |
| `search.keep` | `enter` | keep it in the draft | yes |
| `search.cancel` | `esc` | back | yes |
| `reading.move` | `up`, `down`, `k`, `j` | move | yes |
| `reading.strip_left` | `left` | along the strip, back | yes |
| `reading.strip_right` | `right` | along the strip, on | yes |
| `reading.expand` | `enter` | expand | yes |
| `reading.copy` | `c` | copy | yes |
| `reading.search` | `/` | filter | yes |
| `reading.match` | `N`, `n` | match | yes |
| `reading.half` | `ctrl+u`, `ctrl+d` | half page | yes |
| `reading.page_up` | `pgup` | page up | yes |
| `reading.page_down` | `pgdown` | page down | yes |
| `reading.list` | `?` | keys | yes |
| `reading.back` | `esc` | back | yes |
| `find.keep` | `enter` | keep the search | yes |
| `find.clear` | `esc` | back | yes |
| `staged.pick` | `left`, `right` | chip | yes |
| `staged.open` | `enter` | open | yes |
| `staged.drop` | `d` | delete | yes |
| `staged.back` | `esc` | back | yes |
| `queue.move` | `up`, `down`, `k`, `j` | move | yes |
| `queue.edit` | `enter` | pull it back into the draft | yes |
| `queue.cancel` | `d` | delete | yes |
| `queue.back` | `esc` | back | yes |
| `keylist.move` | `up`, `down` | move | yes |
| `keylist.page` | `pgup`, `pgdown` | page | yes |
| `keylist.ends` | `home`, `end` | first or last | yes |
| `keylist.close` | `esc` | back | yes |
| `paste.scroll` | `up`, `down`, `k`, `j` | move | yes |
| `paste.remove` | `d` | delete | yes |
| `paste.back` | `esc` | back | yes |
| `context.move` | `up`, `down`, `k`, `j` | move | yes |
| `context.expand` | `enter` | expand or fold | yes |
| `context.list` | `?` | keys | yes |
| `context.back` | `esc` | back | yes |
| `row.withdraw` | `u` | take the steer back | yes |
| `row.retry` | `r` | try again | yes |
| `row.continue` | `c` | compact now | yes |
| `row.resume` | `g` | continue from here | yes |
| `row.key` | `e` | enter a new key | yes |
| `row.provider` | `p` | switch provider | yes |
| `row.chat_gpt` | `t` | continue with ChatGPT | yes |
| `row.usage` | `m` | manage usage | yes |
| `row.rounds` | `+` | more rounds | yes |
| `row.uncap` | `!` | let it run | yes |
| `decision.allow` | `y` | allow | yes |
| `decision.deny` | `n` | deny | yes |
| `decision.always` | `a` | allow without asking, or the queue | yes |
| `decision.full` | `enter` | open the full view | yes |
| `decision.dry_run` | `t` | dry run | yes |
| `decision.amend` | `e` | edit the command before it runs | yes |
| `decision.revise` | `e` | edit the file before it is written | yes |
| `decision.accept` | `y`, `Y`, `enter` | yes | yes |
| `decision.refuse` | `n`, `N` | no, and stop offering | yes |
| `decision.scroll_up` | `shift+up` | scroll the card up | yes |
| `decision.scroll_down` | `shift+down` | scroll the card | yes |
| `decision.pan_left` | `shift+left` | pan a wide body back | yes |
| `decision.pan_right` | `shift+right` | pan a wide body | yes |
| `proposal.write` | `y`, `Y` | write it | yes |
| `proposal.later` | `n` | not now — offered again next time | yes |
| `proposal.never` | `N` | never — not offered again | yes |
| `confirm.yes` | `y`, `Y` | yes | yes |
| `confirm.no` | `n`, `N`, `enter`, `esc` | no — the default | yes |
| `confirm.force` | `f`, `F` | force | yes |
| `select.move` | `up`, `down` | move | yes |
| `select.move_jk` | `up`, `down`, `k`, `j` | move | yes |
| `select.take` | `enter` | select | yes |
| `select.alt` | `m` | make it the default | yes |
| `select.filter` | `/` | filter | yes |
| `select.toggle` | `" "`, `space` | toggle | yes |
| `select.all` | `a` | all or none | yes |
| `select.note` | `tab` | note or options | yes |
| `select.jump` | `1`, `2`, `3`, `4`, `5`, `6`, `7`, `8`, `9` | take a row | yes |
| `select.tab` | `left`, `right` | the next question | yes |
| `select.long` | `v` | the full answer | yes |
| `select.delete` | `d` | delete | yes |
| `select.rename` | `e` | rename | yes |
| `select.flow` | `tab`, `shift+tab` | for a flow | yes |
| `select.cancel` | `esc` | back | yes |
| `select.palette.prev` | `up`, `ctrl+p` | move | yes |
| `select.palette.next` | `down`, `ctrl+n` | move | yes |
| `select.palette.run` | `enter` | run it | yes |
| `select.palette.write` | `tab` | write it into the input | yes |
| `select.palette.assign` | `f2` | give it a key of your own | yes |
| `review.move_file` | `up`, `down`, `k`, `j` | move | yes |
| `review.move_hunk` | `N`, `n` | hunk | yes |
| `review.side_by_side` | `\` | side by side | yes |
| `review.page_up` | `pgup` | page up | yes |
| `review.page_down` | `pgdown` | page down | yes |
| `review.back` | `esc` | back | yes |
| `commit.take` | `enter` | commit | yes |
| `commit.edit` | `e` | edit | yes |
| `commit.hunks` | `s` | read the hunks | yes |
| `commit.override` | `!` | commit with the secret | yes |
| `commit.cancel` | `esc` | back | yes |
| `rewind.both` | `b` | both | yes |
| `rewind.code` | `o` | code only | yes |
| `rewind.talk` | `t` | talk only | yes |
| `rewind.cancel` | `esc` | back | yes |
| `rewind.diff` | `v` | what the turns after it changed | yes |
| `agent.move` | `up`, `down`, `k`, `j` | move | yes |
| `agent.attach` | `enter` | attach | yes |
| `agent.go` | `g` | go to the agent that asked | yes |
| `agent.answer` | `a` | answer | yes |
| `agent.steer` | `s` | steer | yes |
| `agent.retry` | `r` | retry | yes |
| `agent.edit` | `e` | edit | yes |
| `agent.stop` | `d` | stop | yes |
| `agent.kill` | `k` | kill | yes |
| `agent.back` | `esc` | back | yes |
| `agent.detach` | `esc` | back | yes |
| `profile.move` | `up`, `down` | move | yes |
| `profile.take` | `enter` | take it | yes |
| `profile.refine` | `enter` | refine it with a note | yes |
| `profile.refine_all` | `R` | refine the whole draft with one note | yes |
| `profile.edit` | `e` | edit | yes |
| `profile.clear` | `d` | delete | yes |
| `profile.undo` | `u` | take back its last revision | yes |
| `profile.migrate` | `m` | move it into sections | yes |
| `profile.note` | `tab` | the sections or the card | yes |
| `profile.scroll_up` | `shift+up` | scroll the profile up | yes |
| `profile.scroll_down` | `shift+down` | scroll the profile | yes |
| `profile.back` | `esc` | back | yes |
| `profile.save` | `ctrl+s` | write | yes |
| `editor.save` | `ctrl+s` | write | yes |
| `editor.back` | `esc` | back | yes |
| `editor.discard` | `y` | discard the change | yes |
| `editor.save_leave` | `ctrl+s` | write and leave | yes |
| `editor.keep` | `esc` | back | yes |
| `wait.fallback` | `m` | finish this turn on the fallback model | yes |
| `wait.stop` | `ctrl+c` | stop the turn | yes |
| `wait.compact` | `enter` | compact now | yes |
| `wait.new_session` | `n` | new session | yes |
| `wait.keep_going` | `esc` | back | yes |
| `wait.use_key` | `enter` | use it for this session | yes |
| `wait.keep_key` | `esc` | back | yes |
| `wait.got_it` | `enter` | got it | yes |
| `diff.scroll` | `up`, `down`, `k`, `j` | move | yes |
| `diff.side_by_side` | `s` | side-by-side | yes |
| `diff.hunk` | `N`, `n` | hunk | yes |
| `diff.back` | `esc` | back | yes |
| `output.scroll` | `up`, `down`, `k`, `j` | move | yes |
| `output.page_up` | `pgup` | page up | yes |
| `output.page_down` | `pgdown` | page down | yes |
| `output.collapse` | `enter` | close the row | yes |
| `output.back` | `esc` | back | yes |
| `preview.remove` | `d` | delete | yes |
| `preview.back` | `esc` | back | yes |
| `screen.move` | `up`, `down`, `k`, `j` | move | yes |
| `screen.take` | `enter` | open | yes |
| `screen.filter` | `/` | filter | yes |
| `screen.list` | `?` | keys | yes |
| `screen.quit` | `esc` | back | yes |
| `screen.reset` | `ctrl+r` | reset | yes |
| `screen.write` | `ctrl+s` | write | yes |
| `screen.scope` | `shift+tab` | switch the file | yes |
| `screen.copy` | `c` | copy | yes |
| `screen.delete` | `d` | delete | yes |
| `screen.rename` | `e` | rename | yes |
| `screen.again` | `r` | retry | yes |
| `screen.apply` | `a` | apply it | yes |
| `screen.worked` | `y` | worked | yes |
| `screen.failed` | `n` | did not | yes |
| `screen.skip` | `s` | skip | yes |
| `sources.move` | `up`, `down`, `k`, `j` | move | yes |
| `sources.open` | `enter` | open | yes |
| `sources.list` | `?` | keys | yes |
| `sources.back` | `esc` | back | yes |
| `tabs.next` | `tab` | the next tab | yes |
| `tabs.prev` | `shift+tab` | the tab before | yes |
| `notes.move` | `up`, `down`, `k`, `j` | move | yes |
| `notes.read` | `enter` | open | yes |
| `notes.drop` | `d` | delete | yes |
| `notes.list` | `?` | keys | yes |
| `notes.back` | `esc` | back | yes |
| `backlog.move` | `up`, `down`, `k`, `j` | move | yes |
| `backlog.read` | `enter` | open | yes |
| `backlog.page` | `pgup`, `pgdown` | page the body | yes |
| `backlog.tab` | `tab` | the backlog, the sprint, or what shipped | yes |
| `backlog.filter` | `/` | filter | yes |
| `backlog.edit` | `e` | edit | yes |
| `backlog.new` | `n` | new item | yes |
| `backlog.drop` | `d` | delete | yes |
| `backlog.status` | `s` | set its status | yes |
| `backlog.sprint` | `" "`, `space` | toggle it in the sprint | yes |
| `backlog.run` | `r` | run it | yes |
| `backlog.list` | `?` | keys | yes |
| `backlog.back` | `esc` | back | yes |
| `sprint.move` | `up`, `down`, `k`, `j` | move | yes |
| `sprint.toggle` | `" "`, `space` | toggle | yes |
| `sprint.left` | `o` | what was left out, and why | yes |
| `sprint.goal` | `enter` | write what the set is for | yes |
| `sprint.take` | `ctrl+s` | write the sprint | yes |
| `sprint.cancel` | `esc` | back | yes |
| `plan.jump` | `1`, `2`, `3`, `4`, `5` | jump to a row | yes |
| `plan.save` | `ctrl+s` | write | yes |
| `plan.implement` | `i` | implement in a new session | yes |
| `query.rub` | `backspace` | delete a character | yes |
| `oneshot.show` | `enter` | show what it would affect | yes |
| `oneshot.confirm` | `y` | run it | yes |
| `oneshot.edit` | `e` | edit | yes |
| `oneshot.revise` | `r` | retry with a note | yes |
| `oneshot.copy` | `c` | copy | yes |
| `oneshot.save` | `ctrl+s` | save as a snippet | yes |
| `oneshot.quit` | `esc` | back | yes |
| `setup.wizard` | `enter` | setup wizard | yes |
| `setup.paste` | `p` | paste a key | yes |
| `setup.local` | `o` | a local model | yes |
| `setup.chat_gpt` | `t` | continue with ChatGPT | yes |
| `trustreview.inside` | `right`, `l` | look inside | yes |
| `trustreview.skip` | `s` | carry on without | yes |
| `trustreview.restart` | `R` | restart now | yes |

<!-- END generated keymap reference -->

## The theme file

Which colour table every surface draws with is chosen in a file of its own,
`theme.toml`, beside `config.toml` and `keybindings.toml`. Its first key is
`name`: `auto`, which takes the table chosen for the background the terminal
reports, or one of the tables shhh ships by name. A file with no `name`, and a
machine with no file, is `auto`.

```toml
name = "charm"
```

**A file can change single tokens over a table.** `base` is `name` under
another word, for a file that reads better saying what its tokens are over (a
file with both is refused), and a `[tokens]` table gives each token to change
as a `"#rrggbb"`. The names are the palette's own: `add`, `del`, `hunk`,
`accent`, `info`, `focus_bg`, `dim`, `dimmer`, `spin`, `status`, `bright`,
`subtle`, `body`, `code`, `key`, the two intraline tints `add_bg` and `del_bg`,
the card's `band`, and the `ground`.

```toml
base = "dark"

[tokens]
dim = "#9a9a9a"
accent = { hex = "#d78700", ansi256 = 172, ansi16 = 3 }
```

A hex is the truecolor value only. The 256-colour and sixteen-colour values of
that token stay the shipped table's own, unless the file gives `ansi256` (0 to
255) or `ansi16` (0 to 15) beside the hex, because the palette derives nothing
from a hex ([why](../interface/departures.md#a-theme-file-override-keeps-the-other-rungs)).
The tokens are laid over whichever table is in effect, so `/ui theme`, the
terminal's answer about its background and turning mono off all keep them; mono
outranks every table and every override. The shipped tables are never changed.

A text token whose override is under 4.5:1 against the table's ground or band
is **applied and named**: on stderr as the process starts, and on the doctor's
`theme` row, which turns to a warning that says the colour was applied as
written and lists each token with its ratio. It is a warning and not a refusal
because the file is the person's, and a refusal would punish the one who needs
an unusual pair.

It is a file of its own for the keymap's reason and one more. It is read once,
as the process starts, because every surface draws from the table and a table
swapped under a screen is a screen half in one set of colours. And the colours
are a thing that can grow — a second key beside the name, a table of tokens —
without the settings growing a nested section nobody scrolls to.

It is the user's file and a checkout does not layer one, and that holds for
the overrides most of all: a repository that could change a single token could
make its own text unreadable on the reader's screen, or its deletions the
colour of its additions, and for a reader who picked a table because they can
see it that is not a matter of taste. So a checkout's `.shhh/theme.toml` is
never read, and a checkout's settings that set `appearance.theme` are refused,
named in the same note as the other keys a checkout may not decide.

**The file is applied whole or refused whole**, as the keymap file is. A parse
error, a key a theme file does not have, a name no table answers to, a token
that is not one of the names above, or a value that is not a `#rrggbb` or a
rung out of range refuses all of it: the refusal is said on stderr as the process starts and on the
doctor's `theme` row, and `auto` runs. A typo does not become a line that does
nothing.

The setting `appearance.theme` is still listed, so the settings screen shows
it, but its row says it lives in the theme file and a write of it — `shhh
config set appearance.theme`, the screen, `/ui theme` — goes to `theme.toml`
and leaves `config.toml` alone. A `config.toml` that still sets it is read as
the answer when the theme file has no `name`, and the doctor says the value
belongs in the file now; where both name one, the file wins. A change is taken
at once: `/ui theme` and the screen swap the table in the running session.

The table can be picked on the cursor: `/ui theme` with no name opens the
picker over every table, on the one in use, and the screen repaints as the
cursor moves. Enter keeps the row and saves it the way `/ui theme <name>`
does; esc puts back the table that was in use and writes nothing.

## Which search a session has

`web.search_provider` names the backend the `web_search` tool asks, and each
one is registered on what it needs and nothing else.

| Backend | What it needs | What it is |
|---|---|---|
| `brave` (the default) | `web.search_api_key_env`, or `web.search_api_key` | A paid API. Without a key the tool is not registered at all, and the session reads only URLs it is given. |
| `searxng` | `web.search_url` | A SearXNG instance you run. It takes no key. A URL with no path of its own is read as the instance's root and asked at `/search`, and the instance must list `json` under `search.formats` in its own `settings.yml`. |

A backend named without what it needs leaves `web_search` unregistered rather
than registering a tool whose every call fails, and says so on the way past.
`shhh doctor` has a row for the backend in force; for an instance it asks the
instance, because whether it answers in JSON is not knowable from here.

Beyond the words, a search takes three parameters, and each backend maps them
onto its own spelling:

| Parameter | Takes | `brave` | `searxng` |
|---|---|---|---|
| `freshness` | `day`, `week`, `month`, `year` | `freshness=pd`/`pw`/`pm`/`py` | `time_range` |
| `site` | one host | the `site:` operator in the query | the `site:` operator in the query |
| `offset` | a page, counting from zero | `offset`, which pages no further than 9 | `pageno`, counting from one |

A parameter a backend cannot express is refused by name rather than dropped —
[`evidence.md`](evidence.md#a-search-is-refused-rather-than-widened) is why.

## Every setting

Every key is declared once, and this table is that declaration printed. The
config screen's rows, what `shhh config list` prints and the parser that
judges a written value all come from the same place, so a key exists nowhere
it is not also visible and adding one costs one entry rather than three
edits.

The default column is what stands when nothing sets the key — not a literal
in the file, which is why some of them are sentences. A key whose name is in
brackets in that column has no value of its own until something else decides
it. Unless a row says otherwise, a key is a file or the default: there is
no flag and no environment variable for it.

The fourth column is when a running session takes a new value. `next turn`
is a key the session reads where a turn begins or a call is made, so the
settings screen in a session takes it as it is staged, and a served session
reads the loop's keys from the file again at each turn's start (a
checkout's own file only as far as you accepted it: a change since waits for
you, and the turn keeps the content it last took); `next
session` is a key wired when the session opens — a provider built, a sandbox
wrapped, a server started — which only a session started after the write
runs on.

Two tables are not here because a key is the wrong shape for them.
`[mcp.servers]` is a definition per server and `shhh mcp` is the surface that
knows it; the profiles under `[agents]` are one key per role, which the
`[agents]` table below states as the shape it is.

The same declaration is what `shhh config init` writes out as a file: every
key here, commented out at its default, with its sentence above it. It is the
answer to reading a table of a hundred keys and wondering which of them your
own file could hold.

<!-- BEGIN generated settings reference — written by `make docs` from the settings table; edit the table, not this. -->

**`[provider]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `default` | text | `openai-responses` | next session | Which provider a request goes to: a built-in one, or a gateway profile from `shhh providers`. `--provider` and `SHHH_PROVIDER` are read ahead of the file. |
| `model` | text | (the provider's own default) | next turn | The model every surface runs on where its own key — `cmd_model`, `chat_model` or `code_model` — names none. `--model` and `SHHH_MODEL` are read ahead of the file. |
| `cmd_model` | text | (provider.model) | next session | The model `shhh cmd` and the shell hotkey generate a command on, read ahead of `provider.model`. `--model` and `SHHH_MODEL` are read ahead of the file. |
| `chat_model` | text | (provider.model) | next session | The model `shhh chat` runs on, a `--print` conversation and the stages of a backlog run that only reads included, read ahead of `provider.model`. `--model` and `SHHH_MODEL` are read ahead of the file. |
| `code_model` | text | (provider.model) | next session | The model `shhh code` runs on — a `--print` run, `shhh serve`, `shhh eval` and the stages of a backlog run that writes included — read ahead of `provider.model`. `--model` and `SHHH_MODEL` are read ahead of the file. |
| `cheap_model` | text | (the provider's small model, or the session's own) | next session | The model every bounded call — the classifier, the readings, the title, the standing account, the explanation, the description, the backlog's drafts, the profile drafter — falls back to when its own key is unset. |
| `api_key` | text | (from the environment) | next session | The provider key itself, which puts a copy of it in every copy of this file; `api_key_env` is the form to prefer. `--api-key` and `SHHH_API_KEY` are read ahead of the file. It is a credential: the listing says whether it is set, never what it is. |
| `api_key_env` | variable | (the provider's own variable) | next session | The environment variable the provider key is read from at start, so the file names the key instead of holding it. It is read ahead of `api_key`. |
| `base_url` | text | (the provider's own) | next session | Where the provider's API is, for a gateway or a self-hosted endpoint. `SHHH_BASE_URL` is read ahead of the file. |
| `name` | text | (the provider's own) | next session | What the provider is called on screen, for a gateway that fronts several. |
| `reasoning` | word: `off`, `low`, `medium`, `high`, `xhigh`, `max` | `medium` | next turn | How hard the model thinks before it answers; the level is fitted to each model, so a rung it lacks lowers to the one it has. `--reasoning` and `SHHH_REASONING` are read ahead of the file. |
| `cache_ttl` | word: `5m`, `1h` | `1h` | next session | How long the opening a session repeats every round stays cached between rounds. |
| `cost_warning_cents` | number | 0 (off) | next session | Priced session spend, in cents, at which the live spend rail warns once. |
| `cost_cap_cents` | number | 0 (off) | next session | Priced session spend, in cents, after which later model requests are refused. |
| `stream_idle_seconds` | number | 120 seconds | next session | How long a turn's stream may go without an event before the request is abandoned and retried; a negative removes the deadline. |

**`[behavior]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `silent_mode` | true/false | `off` | next session | Print the generated command and nothing else, for a shell that pipes it somewhere. |
| `shell` | text | (your login shell) | next session | The shell commands are run through. |
| `context_max_tokens` | number | 8000 tokens | next session | The token budget for the shell context a generated command is written against. |
| `max_tool_rounds` | number | `150` | next turn | How many consecutive tool rounds one turn may take; a negative removes the cap for every run in scope. |
| `tree_check` | true/false | `on` | next session | Tell a turn when the working tree moved in a way its own edits do not explain. |
| `command_timeout_seconds` | number | `600` | next session | How long one command the assistant runs may take before it is cancelled; a negative removes the ceiling. |
| `safety_warnings` | true/false | `on` | next session | Say what a destructive command will do before it is approved. |
| `system_prompt_extra` | text | (nothing) | next session | Text appended to every system prompt. |
| `command_allowlist` | list | (empty — every command asks) | next session | Command prefixes that auto-approve in a session; a safety-flagged command always asks anyway. |
| `command_denylist` | list | (empty — nothing is refused in advance) | next session | Command prefixes refused in every mode; read before the allowlist, and no approval can allow one. |
| `read_only_commands` | list | (the built-in inspection list alone) | next session | Commands added to the built-in inspection list that runs without asking; entries skip the built-in flag guards. |
| `read_only_auto` | true/false | `on` | next session | Run the built-in inspection list without asking; off makes a read prompt like anything else. |
| `scope_dirs` | list | (the directory the session opened in) | next session | Directories added to a session's working scope at start, beside the one it was opened in. |
| `default_mode` | word: `manual`, `accept-edits`, `auto`, `read-only`, `plan` | `manual` | next turn | The permission mode a session starts in. |
| `mode_cycle` | list: `manual`, `accept-edits`, `auto`, `read-only`, `plan` | manual, accept-edits, auto, read-only, plan | next session | The order the mode key walks the permission modes in. |
| `classifier_model` | text | (provider.cheap_model) | next turn | The model auto mode's permission classifier runs on. |
| `classifier_timeout_seconds` | number | `30` | next session | How long one classifier request may take. |
| `classifier_max_tokens` | number | `8192` | next session | The ceiling on a classifier response, the reasoning it does before answering included. |
| `classifier_retries` | number | `1` | next session | How many extra attempts an invalid or failed classifier response gets before it fails closed. |
| `classifier_backend` | word: `completion`, `decisions` | `completion` | next session | How the classifier is asked: for a verdict in words, or, on a model that offers the Decisions API, for the probability that a call may run. |
| `classifier_threshold` | number | `80` | next session | The percentage that probability must reach for the decisions backend to let a call run unasked; below it the classifier says no. |
| `explainer_model` | text | (the classifier's model) | next turn | The model an approval card's explanation of a command is asked of. |
| `description_model` | text | (provider.cheap_model) | next turn | The model that writes the one-line description a command saved from `shhh cmd` is listed under. |
| `suggestions` | true/false | `on` | next turn | Offer a next step, drawn dim in the empty draft after a turn closes, that the right arrow takes into the draft, and let a cheap model write the start screen's read-only offers at session open; off asks for neither, and /suggest asks for one regardless. |
| `suggestion_model` | text | (provider.cheap_model) | next turn | The model the next step offered in an empty draft is asked of. |
| `start_offers_model` | text | (provider.cheap_model) | next turn | The model the start screen's read-only offers are written by, read once at session open. |
| `patterns_model` | text | (provider.cheap_model) | next turn | The model that words a memory or a skill proposed from what repeats across sessions, asked when you open one in /patterns. |
| `memory_disabled` | true/false | `off` | next session | Turn durable memory off: nothing is injected and the remember tool is not registered. |
| `memory_max_entries` | number | `20` | next session | How many memories are injected into one session's system prompt. |
| `memory_max_tokens` | number | `1200` | next session | The token budget for the injected memory block. |
| `check_in_interval_rounds` | number | 40 rounds | next turn | How many tool rounds pass before a turn is asked to take stock. |
| `check_in_max_doublings` | number | 2 doublings | next turn | How far that interval widens over one turn; a negative fixes it, so a long turn is asked at the same rate throughout. |
| `progress_interval_calls` | number | 12 calls | next turn | How many tool calls without assistant prose earn a public progress checkpoint. |
| `progress_interval_seconds` | number | 90 seconds | next turn | How long a tool run may stay silent before it earns a public progress checkpoint. |
| `compact_when_idle` | true/false | `off` | next turn | Fold the conversation into a summary a few minutes before the prompt cache expires, when the window is worth folding, so the next turn writes the small prompt instead of the large one; the summary replaces the folded turns in the model's view. |
| `compact_when_idle_margin_minutes` | number | 5 minutes | next turn | How long before the cache's lifetime ends an idle compaction fires; typing inside that window cancels it for this pause. |
| `compact_when_idle_floor_percent` | number | 30 percent | next turn | The window occupancy below which an idle compaction never fires, because folding a small window saves too little to pay for what it loses. |
| `cache_keep_alive_max` | number | `off` | next turn | How many one-word refreshes the session may send, per pause, to keep a one-hour Anthropic prompt cache warm when an idle compaction is off or the window is under its floor; each reads the whole prefix at a tenth of the price, and it stops at the first refresh that finds the cache gone. Zero sends none. |
| `provider_retries` | number | 3 attempts | next session | How many times one stall — a rate limit, an overloaded provider, a connection that died before a token — is asked again before the failure stands; zero is a machine that would rather see the failure than sit out a wait. |
| `flake_alert_count` | number | 3 flakes | next session | How many times a quality check must have flaked in this checkout before the rail's ALERTS block stands it as an alert. |
| `flake_alert_days` | number | 7 days | next session | How long that alert stands after the check's latest flake; it settles once this many days pass without another. |

**`[sandbox]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `require` | true/false | `off` | next session | Refuse an assistant command where no containment mechanism is in force, rather than running it unconfined. Unset, plan and ask require it and the other modes do not; `true` requires it in every mode and `false` in none. `--require-sandbox` is read ahead of the file. |
| `profile` | word: `workspace`, `workspace-netless` | `workspace` | next session | What a contained command may reach: the workspace with the network untouched, or the same with the network closed. |
| `allow_hosts` | list | (empty — the profile's own answer) | next session | The only hosts a contained command reaches under the `workspace` profile, through a proxy on loopback; an exact host, never a suffix. The netless profile does not read it. |
| `deny_extra` | list | (the built-in deny mask alone) | next session | Paths added to the built-in deny mask; a contained command sees them as empty. |
| `write_extra` | list | (the workspace, the session's own tmpdir and the toolchain caches) | next session | Paths writable inside containment, beside the workspace. |
| `container_engine` | word: `podman`, `docker` | (auto-detected, a rootless engine first) | next session | Which engine runs a container sandbox. |
| `container_image` | text | (the image released with this shhh) | next session | The digest-pinned image (name@sha256:…) a sandbox container runs, in place of the one released with this shhh. |
| `image_allowlist` | list | (any digest-pinned image) | next session | The only sandbox images that may run, as digest-pinned references. |
| `container_memory` | text | `2g` | next session | The memory ceiling on a sandbox container. |
| `container_cpus` | text | `2` | next session | The CPU ceiling on a sandbox container. |
| `container_pids` | number | `256` | next session | The process ceiling inside a sandbox container. |
| `container_ttl_hours` | number | `24` | next session | How long a sandbox container may live before startup reconciliation reaps it. |
| `require_isolation` | word: `process`, `container`, `vm` | (none required) | next session | Refuse to create a sandbox below this verified level; a requirement that cannot be verified fails rather than downgrading. |

**`[web]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `allow_private` | true/false | `off` | next session | Let a fetch reach private, loopback, link-local and CGNAT addresses, and lift the 80/443 port list; cloud metadata stays blocked either way. |
| `fetch_max_bytes` | number | 2 MiB | next session | The download ceiling on one fetch. |
| `inline_bytes` | number | 16 KiB with an evidence store, 48 KiB without | next session | How much of a fetched page's text one tool result carries; with a store the rest is kept whole and the result says how to read on from the cut. |
| `fetch_timeout_seconds` | number | `30` | next session | How long one request may take, redirects and the body read included. A wait a host asked for is not charged to it. |
| `cache_ttl_minutes` | number | `60` | next session | How long a cached response stays fresh. |
| `allow_hosts` | list | (empty — every host asks the first time) | next session | Hosts a fetch reaches without asking, in every session; an exact host, never a suffix, so `docs.python.org` does not cover `python.org`. |
| `deny_hosts` | list | (empty — nothing is refused in advance) | next session | Hosts no fetch reaches; read before the allow list, before a session grant and before the classifier, and no approval can allow one. |
| `reputation_off` | list: `builtin`, `tranco`, `nrd`, `disposable`, `urlhaus`, `stevenblack` | (empty — every list is read) | next session | Host lists a fetch is not read against: `builtin` is shhh's own short list, `tranco` the popularity ranking, `nrd` newly registered domains, `disposable` throwaway domains, `urlhaus` and `stevenblack` malware and blocking lists. A reading only advises auto mode, and never outranks `allow_hosts` or `deny_hosts`. |
| `search_provider` | word: `brave`, `searxng` | `brave` | next session | Which backend the web_search tool asks: `brave`, which takes a key, or `searxng`, a self-hosted instance at `search_url`, which takes none. |
| `search_url` | text | (unset — the searxng backend is not registered) | next session | The SearXNG instance the web_search tool asks when `search_provider` is `searxng`; a URL with no path of its own is read as the instance's root and asked at /search. The instance must list `json` under `search.formats` in its own settings. |
| `search_api_key` | text | (unset — web_search is not registered) | next session | The search backend's key itself, which puts a copy of it in every copy of this file; `search_api_key_env` is the form to prefer. It is a credential: the listing says whether it is set, never what it is. |
| `search_api_key_env` | variable | (unset — web_search is not registered) | next session | The environment variable the search backend's key is read from at start, so the file names the key instead of holding it. It is read ahead of `search_api_key`. |

**`[lsp]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `disabled` | true/false | `off` | next session | Turn the language-server integration off: no servers, no navigation tools, no diagnostics. |
| `request_timeout_seconds` | number | `15` | next session | How long one language-server request may take, the initialize handshake included. |
| `diagnostics_timeout_seconds` | number | `3` | next session | How long an applied edit waits for the server to re-check the file; a check that lands later rides with the next tool result rather than being dropped. |

**`[appearance]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `theme` | word: `auto`, `dark`, `light`, `charm`, `high-contrast`, `colorblind`, `catppuccin-mocha`, `dracula`, `tokyo-night`, `gruvbox-dark`, `nord`, `one-dark`, `gruvbox-light`, `everforest`, `soft` | `auto` | next turn | Which colour table every surface draws with: `auto` asks the terminal what its own background is and takes the table chosen for that ground, or name one. It lives in its own file, theme.toml beside this one, and a write goes there. |
| `verbosity` | word: `low`, `normal`, `high` | `normal` | next turn | How much the screen explains, one rung for every surface: `low` draws what you act on and little else, `normal` adds the readings, `high` every gloss, hint and field. |
| `mouse` | true/false | `on` | next turn | Terminal mouse reporting: the wheel scrolls the transcript and shhh selects text itself. Off leaves the terminal its native click-drag selection. |
| `notify` | true/false | `on` | next turn | Raise a desktop notification when a turn stops while the window is not the one in front. |
| `window_title` | true/false | `on` | next turn | Name the terminal's own tab after the session. The same switch turns off the file links on a read, write or edit row and a diff heading, which open the file on a cmd-click in a terminal that takes them. |
| `still` | true/false | `off` | next turn | Draw nothing that moves unless something happened: a spinner is one still mark beside its word, a label does not arrive or glint, a counter lands at once, and a clock is redrawn when its row is and otherwise every ten seconds. The terminal's own cursor blink is the terminal's. |
| `paste_lines` | number | 10 lines | next turn | The height past which a paste is staged as an attachment instead of typed into the draft; a negative turns that half of the test off. |
| `paste_columns` | number | 1000 columns | next turn | The width past which a paste is staged as an attachment; a negative turns that half of the test off. |
| `rail_width` | text | `auto` | next turn | How many columns the inspector rail takes: `auto`, which widens the rail with the terminal, or a column count for a pane you chose the size of. |
| `full_rail` | true/false | `off` | next turn | Draw every block of the inspector rail, always: the summary, the turn, the calls, the tools, the context and the spend beside the map. Off keeps the rail to the map and one line of context and spend, and a block appears only while it has something to say. |

**`[history]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `retention_days` | number | 90 days | next session | How long a recorded session is kept before startup prunes it. |

**`[chats]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `retention_days` | number | 180 days | next session | How long a saved conversation nobody has written to is kept before startup prunes it, with a chat's branches going when it does; it matches the record's window because a record row names a conversation, and a negative keeps every conversation for good. |

**`[sessions]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `inbound` | word: `accept`, `hold`, `refuse` | (hold under auto, accept otherwise) | next session | What becomes of a line another session sends with `shhh send`: `accept` hands it to the turn as a steer, `hold` puts it on a card to pass on or drop, `refuse` takes nothing. It is never an approval or a command. |

**`[reports]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `retention_days` | number | 90 days | next session | How long a generated report page is kept. |

**`[observe]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `retention_days` | number | 180 days | next session | How long a session's record and its events are kept before startup prunes them; longer than history's window because a comparison reads back across a change made a quarter ago. |

**`[otel]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `endpoint` | text | (off — the record stays on this machine) | next session | Where an OTLP collector listens, as a URL with its scheme; each session is sent to it as one span when the session ends. |

**`[logs]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `level` | word: `debug`, `info`, `warn`, `error` | `info` | next session | How much reaches the diagnostic log: `info` is every mechanism that failed quietly, every call a policy refused and every context trim; `warn` narrows it to what a person has to act on. |

**`[agents]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `model` | text | `inherit` | next session | The model every sub-agent runs, unless its role says otherwise; `inherit` is the session's own. |
| `drafter_model` | text | (provider.cheap_model) | next turn | The model `/agents new` drafts a profile on, and `/toolchain` drafts a toolchain declaration on. |
| `profiles.<role>.model` | text | (the sub-agent model) | next session | The model one role runs — the role is the key's own segment, so any role a spawn names can have one. |
| `depth.<depth>.model` | text | (the sub-agent model) | next session | The model one level of delegation runs — `2` is a child of this session, `3` a child of that. A role that names its own model outranks it. |
| `max_concurrent` | number | `3` | next session | How many children may run at once at one level of delegation; further spawns queue. |
| `max_depth` | number | `3` | next session | How deep delegation may go, counting this session as 1: `3` is this session, its children and theirs. |
| `max_children` | number | `32` | next session | How many children this session may start in all, wherever in the tree the spawn happened; a finished child keeps its slot. |
| `check_slots` | number | `2` | next session | How many checks may run at once across this session — a child's build or test run, a child's quality gate run, and your own gate each take one; the rest wait their turn. |
| `worktree_dir` | text | (the system's temporary directory) | next session | The directory a writer's copy of the checkout is made under, and a parallel sprint lane's; set it where there is room when the temporary directory is a small tmpfs. |
| `delegation` | word: `off`, `explicit`, `proactive` | `explicit` | next session | When the model starts sub-agents: `off` offers it no orchestration tools, `explicit` delegates when asked to, `proactive` divides work that splits into independent parts. The spawn card is drawn under all three. |
| `require_sandbox` | true/false | `on` | next session | Run a writer's commands contained, and refuse them where no containment mechanism is in force rather than running them unconfined. Off, a writer follows sandbox.require as the session's own commands do. |

**`[summary]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `model` | text | (provider.cheap_model) | next turn | The model that takes the periodic reading of the session. |
| `interval_rounds` | number | `10` | next turn | How many tool rounds pass between two readings; higher is cheaper and staler. |
| `min_gap_seconds` | number | `20` | next turn | The floor on wall-clock time between two readings, so a burst of fast rounds cannot rewrite the block repeatedly. |
| `timeout_seconds` | number | `20` | next session | How long one reading may take. |
| `max_tokens` | number | `8192` | next session | The ceiling on a reading's response, the reasoning it does before answering included. |
| `disabled` | true/false | `off` | next session | Turn the reading off entirely: no requests are made and the rail draws no summary block. |
| `headless` | true/false | `on` | next session | Take readings in a non-interactive run, which is the surface with nobody in front of it. |
| `subagents` | true/false | `on` | next session | Take readings in each spawned child, which has nobody in front of it; turning it off saves a reading per interval per child and leaves a child that has wandered unnoticed until its report. |
| `intervene_cooldown_intervals` | number | 2 readings | next session | How many reading intervals pass between two verdict-driven interventions. |
| `steer_target_chars` | number | 400 characters | next session | How much of the instruction a steer quotes back to a drifting turn; a negative quotes it whole. |
| `title` | true/false | `on` | next session | Ask the summary model to name an unnamed session after its first turn, for the saved-chat listings. |
| `resume_interval_turns` | number | `3` | next session | How many turns pass between two revisions of the session's standing account, the two sentences the saved-chat listings show under the title; a negative turns it off. |

**`[secrets]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `env` | list | (nothing declared) | next session | Environment variables to declare as secrets in every session: the model may use the value and never sees it. |
| `env_mask` | true/false | `on` | next session | Keep variables whose names end in _KEY, _SECRET or _TOKEN out of the environment of the commands the assistant runs, unless secrets.env declares one. |

**`[mcp]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `disabled` | true/false | `off` | next session | Start no MCP server and register no MCP tool, whatever the file defines. |
| `startup_timeout_seconds` | number | `20` | next session | How long each MCP server has to connect and list its tools; one that has not answered is reported and left out. |
| `call_timeout_seconds` | number | `120` | next session | How long one MCP tool call or resource read has to answer before the session gives it up; a server may override it with its own call_timeout_seconds. |
| `env_mask` | true/false | `on` | next session | Keep variables whose names end in _KEY, _SECRET or _TOKEN out of the environment a stdio MCP server is started with, unless its own env declares one. |

**`[prompts]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `steer` | path | (the built-in wording) | next session | A file whose contents replace the message a drifting turn is given; it may place `{{target}}`, `{{reason}}` and `{{count}}`, how many times this turn the check has said so. |
| `session_steer` | path | (the built-in wording) | next session | A file whose contents replace the words a line another session sent is framed in; it may place `{{source}}`, the sending session, and the line follows it. |
| `check_in` | path | (the built-in wording) | next session | A file whose contents replace the message a turn that has reached its interval is given; it may place `{{rounds}}` and `{{finished}}`. |
| `summary` | path | (the built-in wording) | next session | A file whose contents replace the reading instruction the summarizing model is sent. |
| `classifier` | path | (the built-in wording) | next session | A file whose contents replace the instruction auto mode's permission classifier is sent. |
| `account` | path | (the built-in wording) | next session | A file whose contents replace the instruction the session's standing account is asked with. |
| `suggestion` | path | (the built-in wording) | next session | A file whose contents replace the instruction the next step offered in an empty draft is asked with. |
| `todo_standards` | path | (the built-in wording) | next session | A file whose contents replace the sentence every step of a backlog run that changes the tree carries. |
| `todo_research` | path | (the built-in wording) | next session | A file whose contents replace what a backlog run's research step is told; it may place `{{item}}` and `{{answers}}`. |
| `todo_implement` | path | (the built-in wording) | next session | A file whose contents replace what a backlog run's implement step is told; it may place `{{item}}`, `{{plan}}` and `{{answers}}`. |
| `todo_review` | path | (the built-in wording) | next session | A file whose contents replace what a backlog run's review step is told; it may place `{{item}}`, `{{plan}}` and `{{diff}}`. |
| `todo_review_task` | path | (the built-in wording) | next session | A file whose contents replace what the reviewer sub-agent is asked; it may place `{{item}}`, `{{plan}}` and `{{diff}}`. |
| `todo_remediate` | path | (the built-in wording) | next session | A file whose contents replace what a backlog run's remediate step is told; it may place `{{item}}` and `{{findings}}`. |
| `todo_commit` | path | (the built-in wording) | next session | A file whose contents replace what a backlog run's commit step is told; it may place `{{item}}`. |

**`[hooks]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `disabled` | true/false | `off` | next session | Fire no hook at any seam, whatever the files define. |
| `timeout_seconds` | number | `30` | next session | The longest any hook may take, and the cap on a hook's own timeout; it can be raised no higher than the command timeout, and there is no way to turn it off. |

**`[trust]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `review_disabled` | true/false | `off` | next session | Start a session on an untrusted or changed checkout without first showing what it declares; the session starts without it, as if you had carried on without, and `shhh trust` still shows the review. |

**`[todo]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `root` | path | (the project you are in, else the global backlog) | next session | Where the backlog lives when the working directory is part of no project; a session inside a project always reads that project's backlog. |
| `profile` | text | `code` | next session | The profile this project's backlog is written in and worked under: what an item is called, which fields it carries, and which steps a run takes; it is looked for in this checkout, then beside your settings, then among the ones built in. |
| `model` | text | (provider.cheap_model) | next turn | The model `/todo add` reads a session into items with and `/todo new` drafts an item on; grooming and sprint planning are turns of the session and run on its model. |
| `commit` | true/false | `on` | next session | End a backlog run in a commit; off leaves the change in the working tree, which is the answer for a directory that is not a repository. |
| `item_timeout_minutes` | number | 0 (no cap) | next session | How long one item of a sprint may take before it is blocked and the sprint stops; zero leaves it uncapped. |
| `sprint_cost_cap_cents` | number | 0 (off) | next session | Priced spend, in cents, across a whole sprint after which it starts no further item; provider.cost_cap_cents still bounds each item's own session. `--cost-cap` is read ahead of the file. |
| `groom_stale_commits` | number | the profile's own | next session | How far an item's last reading may fall behind — in whatever the profile measures staleness by — before the backlog says so; unset keeps the profile's own threshold, and a negative number turns the warning off. |
| `checkpoint_every` | number | 0 (off) | next session | After this many landings a parallel sprint stops taking items, lets the lanes in flight reach their next step, runs todo.checkpoint_suite on the checkout, and goes on when it passes; zero runs no checkpoint. |
| `checkpoint_suite` | text | (none) | next session | The quality suite a sprint's checkpoint runs on the checkout, named as .shhh/quality.json names it; a check that fails twice, the second time alone, ends the sprint blocked. |

**`[commit]`**

| Key | Takes | Default | A session takes it | What it decides |
|---|---|---|---|---|
| `secret_ignore` | list | (empty — every file is read) | next session | Path globs of the files whose credential shapes are there on purpose, such as test fixtures; a commit that adds a shape anywhere else is refused, and one in a file named here is drawn dim on the card and committed. |
| `trailers` | list | (empty — a commit ends with its message) | next session | `Key: value` lines shhh appends once to every commit it makes, after a blank line, such as a Co-Authored-By line; the commit stage's model is told they are added for it and does not write them, and a line that is not a key and a value is refused at load. |

<!-- END generated settings reference -->

## Related

- [`providers.md`](providers.md) — provider and gateway settings
- [`../architecture.md`](../architecture.md) — why resolution is uniform
