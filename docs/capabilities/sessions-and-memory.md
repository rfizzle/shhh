# Sessions, history and memory

Three different things shhh remembers, kept separate because they answer
different questions and have different lifetimes.

## History is what you asked and what happened

Every generated command is recorded with the prompt behind it, what became of
it, and what it cost. It is browsable, filterable and searchable.

Every row leads with what happened to the command — generated, failed,
dismissed, never run — because that is what you are scanning for. You are
looking for the thing that worked, or the thing that did not.

**Nothing re-runs without a deliberate key.** A history browser where the
obvious keystroke executes something is a trap, and the trap springs on the
person who opened it to *read*.

Snippets are the deliberate half of the same idea: a command you decided to
keep, under a name, runnable directly.

### Rating is what the accuracy figures are made of

An exit code says the shell was happy. It does not say the command did what
you asked for, and the difference between those two is exactly what an
accuracy figure claims to know. So the only place that answer can come from
is you, and the whole design problem is that answering has to cost nothing.

It is therefore a question rather than a listing: one command at a time, the
prompt and what came back on the same card, and an answer that is a single
key with no confirming keystroke after it. Stopping is a key too, and it is
the one every other surface stops on, because a screen you can only leave by
answering every question is a screen you answer carelessly.

What it says at the end is three numbers: what you answered, what you passed
over, and how much of the list you never reached. The last of those is the
one that decides whether running it again is worth it, and a tally that
reported only the answers would be hiding it.

Nothing about this is a terminal's privilege. Piped, scripted, or asked for
as a plain list, it is the same walk and the same words — a command whose
only interface is a drawn card is a command nothing can automate.

## Sessions are conversations you can come back to

Chat and agent sessions persist and can be resumed — the most recent one, or
one you pick.

What comes back is the conversation, not a transcript that looks like it. The
work that was in flight, what was staged, where the session had got to: a
resume that restored only the visible text would look right and behave like a
fresh session, which is worse than not resuming at all.

### A resumed session sees the tree as it is

What comes back is a conversation, and a conversation describes the
repository as it was. That is fine an hour later and dangerous the next
morning: a pull landed, a branch was switched, another session committed, and
the transcript now names paths, line numbers and states that were true and are
not. Nothing in it says so, so the first turn edits a file that moved or
re-fixes what is already fixed.

So a reopened conversation is handed the checkout as it stands now, in front
of everything it remembers: the branch, how much is changed, and the commit in
front of it. Where that commit is not the one the conversation was written
down on, one line says so and names both — the case where the transcript
actively misleads is the whole reason the reading exists. The same reading is
what `/load` gives a conversation opened mid-session, because a conversation
opened is a conversation opened however it got there.

A move also names what moved. "Re-read a file before editing it" over a whole
checkout is an instruction nobody can carry out; the paths the commits in
between changed turn it into "these eleven files moved, and the rest of what
the transcript describes did not". The list is bounded at both ends — the
first twenty paths are named and the rest counted, and a move of hundreds
names none, because a rebase that size is a different checkout rather than a
list of exceptions to a transcript. Where the paths cannot be read at all —
no git, or a commit the checkout no longer has after a rewritten branch or a
pruned fetch — the line that says the tree moved still stands.

Behind the checkout comes where the conversation stood: the slot's
standing account ([a title you did not write](#a-title-you-did-not-write)),
or the handoff its last compaction wrote where that came later. It used to be
the handoff alone, so a conversation that never compacted came back told
nothing about where it had got to; the account is written while every session
runs, so the line is there for every conversation that closed a turn. It is
opened with the words "where this conversation stood", because the model
reads it as the first thing the person did not type.

The reading is not part of the conversation. It is built from the checkout
every time, the way the system prompt is, so opening the same conversation
three times tells it about the tree once rather than three times about three
commits. One folded row accounts for it — the branch and the count on the
line, what the conversation was actually told underneath.

### A resumed session keeps the files it still owns

Coming back is not a fresh sitting with a familiar transcript. The files the
session changed are still in the tree, and the records of those changes are
still on the slot: a resume that restored only the conversation would look
right and treat that work as somebody else's — the rail empty, undo and commit
gone, the next turn numbered from one. That is worse than not resuming at all.

So the records come back into the live changeset before the first frame, and
the next turn is numbered past them. A file whose content and mode still match
what the sitting left is still this session's: the rail names it, review opens
it, undo can put it back, commit can bank it. A file that has been edited,
deleted or chmod'd since is named as drifted rather than owned — carrying it
forward would let a later undo or commit claim work the session no longer has.

A sitting moved to a fresh slot because the original is held carries those
records with it, so a later resume of *this* sitting still owns them. A
genuinely new conversation starts with none.

Where a conversation was compacted, the summary that compaction wrote is kept
beside it and comes back with it, after the reading. Nothing is summarized to
fill that in: `/compact` already asks for the goals, the decisions, the work
done and what is open, and a summarizer run at quit would be a request nobody
made and nobody waited for. A conversation that never compacted comes back
with no summary and no placeholder saying there is none.

### A session can leave a handoff

The standing account says what a conversation was doing, in two sentences a
model wrote while nobody watched. That is enough to pick a conversation out
of a list and not enough to start work from: a person leaving mid-task knows
what is done, what is open and what they decided, and tomorrow's sitting
otherwise has to dig all three back out of a transcript it reads as somebody
else's.

So `/handoff` writes it down while they are still there. The session's reading
model — the summary model's key, then the one cheap key, the provider's small
model, the session's own, billed as a summary — writes it from what was asked
and what was answered, never from a tool result, around the note typed after
the command: one line for where the work stands, then what was done, what is
open, what was decided, and, from the session's own records rather than the
model's memory, the files touched and the backlog item in flight. It opens on
a card, where `[e]` edits it in `$EDITOR`, the yes keeps it on the
conversation's slot, `[n]` drops it and esc keeps nothing and leaves the draft
for `/handoff` to open again. A later handoff replaces the one before it.

It is not memory. A memory is a fact every later session in the checkout is
told; a handoff is one conversation's note to its own next sitting, asked for
by name and edited before it is kept
([what shhh will not add](../product.md#what-shhh-will-not-add)).

Leaving is when it is wanted, so a quit asks once: over a turn whose changes
are not committed, in a session that has kept no handoff, the quit's confirm
says so in one sentence and offers to write one first. The offer counts only
changes git would commit: a path the checkout's ignore rules cover is left
out, a tracked file that also matches a pattern is not, and outside a git
checkout the offer stays. Its no — the default,
and the quit chord pressed again — quits. Its yes writes the handoff, and the
card's yes keeps it and then quits.

The next sitting opens on it. The start screen's resume offer names its first
line where it would name the conversation's size
([the start screen](../interface/surfaces.md#the-start-screen)), and a
conversation opened again — `--resume`, `--continue`, `/load` or that offer —
draws it whole as the first row of the sitting, in the session's own grey, so
it is read before anything is typed. The model is given it as the first
message of the reopening, ahead of the checkout's reading, opened by a line
saying the person wrote it when they last left. That line is the only place
the model learns what it is reading: no prompt or tool line names a handoff,
because a session that never had one would be told about something it does
not have, and without the label the note would read as a turn just typed. Like
the reading, it is put in front of the conversation every time it is opened
and never saved into it, so a conversation opened three times is handed it
once.

### An unattended run comes back too

A run started with `--print` is a conversation like any other. It can be told
to carry one on — the most recent, or the one it names — and what it does
with it is what a session does: the stored conversation goes in front of the
prompt, and the checkout as it stands now goes in front of that. A run is
where that reading earns the most, because a run acting on a path the
transcript describes has nobody to notice the path moved.

What the run leaves behind is a conversation in a slot of its own, written
when the turn ends and equally when it does not: a round cap reached, a
provider that stopped answering, a turn cut short. Reopening the most recent
conversation opens it, which is the only way to see what a run that failed
overnight was actually doing — and a run answering in either JSON shape names
its own slot rather than leaving a caller to that reading, because "the most
recent" on a machine running two of them is whichever finished last
([`headless.md`](headless.md#the-run-says-where-it-left-off)). The mark that
says a turn was parked is never written by one — parking is something a person
does with a keyboard, and there was none.

The saved-chat browser is the one thing a run cannot be asked for: it is a
full-screen program and a person choosing, and there is neither. Asking for
it is refused and says so, rather than accepting the flag and starting from
nothing under the word "resume".

### A held turn comes back held

A conversation can be quit with a turn parked at a round boundary rather than
finished, and the slot remembers it: the mark says the turn was held and where
it had got to. Reopening it opens it held, with the same words on the rail
that were there when it was left.

Without the mark the conversation would come back looking finished, with an
unanswered round at the end of it and an idle prompt underneath — which is the
shape a person reads as "it is done", and the round it is owed would never be
asked for. A slot with no mark is every conversation written before there was
one, and it opens exactly the way it always opened.

### A restart in place is a resume

After you accept a checkout's change from inside a session, one key offers to
restart the session on the same conversation, so what the checkout declares
loads without a quit and a `--continue` typed by hand
([approvals-and-safety.md](approvals-and-safety.md#the-review-in-a-session)).
It is a quit followed by a resume in one process, and it keeps and drops what
those two do: the conversation and a held turn come back, and the session's
own memory of grants, modes and settings taken for it alone does not.

### A message the session wrote stays the session's

A conversation holds sentences nobody typed. They are in the reader's role
because the model has no other role to read a fact in: the check-in the turn
asks itself, the steer a reading earns, a failed close gate's verdict, the
name of a secret that was just set, the notice that the checkout moved under
the session, the output of a `/run`, the summary a compaction restarts from.
Live, each of them arrives as the session's own row and is plainly not the
person's.

A conversation read back out of the store is rebuilt from its messages, and
that is where the authorship used to be lost: every one of them came back as
a turn the person had taken. The transcript put the words over their name,
the rewind list numbered a check-in among their turns — so "go back to before
turn 4" cut the conversation in the middle of the turn the check-in
interrupted — and ↑ offered a whole compaction summary back into the draft as
something they might want to send again.

So a message carries who wrote it, and the store keeps it. The rule is one
sentence: a surface that speaks for the person shows only what the person
said. What the session wrote is still in the conversation, still on screen,
and still the session's.

### A new conversation is a new session

Starting a new conversation is quitting and launching again without the exit.
The conversation so far is written to its own slot and left there whole, the
session's record is closed and another opened, and everything a launch reads
is read again: the system prompt is built from the checkout as it stands, the
tree reading takes its baseline, the record of what the model has been shown
is emptied, and the changed files, the turn count and the spend all start from
nothing. The row it opens on says which slot the last conversation is in and
what command reopens it, because there is no exit banner here to say it.

A conversation that kept any of that would be the same session wearing an
empty transcript, and the record is where that shows: one row would carry one
prompt fingerprint, one settings stamp and one outcome for work that was done
twice, and every rate computed over it would be an average of two sittings
that had nothing to do with each other.

It is never crossed in the middle of a turn. A turn that is still working, or
parked at a round boundary, is asked about first — the same question quitting
asks, because a yes costs the same thing either way: the turn is cancelled,
its children go with it, and what had already been said is in the conversation
that gets saved. A backlog run is the one thing that survives, because its
checkpoint was written to survive exactly this: the run is let go of with the
item still in progress, and the new conversation opens with the command that
continues it.

### A session knows it is not alone

Two sessions in one checkout is a decision somebody made, and nothing refuses
to start over it. What used to be missing is that neither of them knew. One
would find a change in its own diff that it could not remember making and set
about explaining or reverting it, and the other would offer to open the
conversation the first was still writing.

So both say so. Where another session already has this checkout open, the
start screen carries one more clause on its header line — *another session
open here since 10:32* — the model's workspace block says the same and adds
that changes it did not make are most likely that session's work, and the
block reporting that the tree moved ends by naming the likeliest author —
behind `--print` as much as in front of a person, since a run nobody is
watching is the one that would otherwise spend its rounds explaining or
reverting work it never did. None of them names the other session's
conversation: what it is doing is its own, and this one needs only to know
that somebody is there to ask.

The record is what answers the question. A session's row has always said when
it started and when it ended, and an unfinished row has always meant two
different things — still running, or killed with its ending never written.
The process id tells those apart, and a beat written at every answered
request and every turn boundary guards the id, since ids are reused and a
dead session's number can come to belong to something else. A row whose process is gone is closed at the next
session's start, the way an abandoned sandbox container is reaped: the record
outlives the thing it describes, so something has to bring the two back in
line.

Nothing is written into the checkout to make this work. A lock or a lease
file would have to live in the project's own directory, which people commit,
and a lease in a committed directory is a merge conflict waiting for a bad
afternoon. The checkout is matched on the fingerprint the row already
carries, which is also what keeps the reading clear of the record's one rule:
it stores no paths.

The same reading, taken over every checkout instead of this one, is how a
person with three sessions in three worktrees finds the one they mean.
`shhh sessions` — and `/sessions` inside a session, as a row in the
transcript — lists the sessions running on this machine: the kind, the
conversation each is saving to, when it started, the checkout and branch it
is standing in, whether it is working or idle, and a mark on the one asking.
Working is a beat in the last five minutes; a beat rides every answered
request, so a turn that is getting anywhere keeps its session working, and
one that has been waiting on nobody for longer — or has not been answered
once yet — reads idle. Only a session a
person can open is a row. A sub-agent, and an unattended run a session
started, is listed under the session it belongs to, and a session waiting on
its children reads as working while they are; an unattended run with no
session around it is not listed, because there is nothing to open. The
checkout comes from the saved conversation rather than the record, which
still stores no paths: each save writes the directory beside the commit it
already wrote, and the branch is read from that directory when the list is
asked for. A session that has not saved yet has nowhere to say it is, so it
is named only where it shares a checkout with the one asking, and otherwise
says it does not know.

The last place it shows is the saved conversations. A slot a running session
is still autosaving into is marked wherever conversations are listed, and no
picker will open it — the one inside a session and the one in front of one
alike, since loading a conversation somebody else is still adding to only
gets it taken back by their next save. The refusal happens where the row
stands rather than closing the list under it, and it is the only thing the
row refuses: reading it, renaming it and deleting it stay where they were,
and asking for the slot by name still opens it, which is the way in for
somebody who means to take it anyway. Offering to pick up where you left off
steps past such a slot to the newest one nobody else holds, and the row it
draws says in a word that it did — an offer that quietly changed which
conversation it was making would read as the last one having lost the turns
that are in fact still being added to it somewhere else. Asking for the last
session by flag does not: an instruction answered with a different
conversation is the worse failure of the two — worst where nobody is
watching — so the slot is named and refused instead, with the name the way
through as before. A slot whose session is gone is offered like any other,
since the record of that session was closed at this one's start.

### A session can hand another a line

Three sessions in three worktrees are three colleagues who cannot hear each
other. When one of them lands a change, the other two are working on a
branch that has moved, and the only way to tell them was to switch to each
terminal and type it. `shhh send <slot> <text>` is that sentence without the
switch: it finds the session saving to that slot in the record, the way
`shhh sessions` names it, and hands it one line.

Every terminal session listens for it on a socket of its own under the state
directory, named for its process, which is the whole of how a sender finds
it — the record says which process holds a slot. The socket takes one thing,
a line of text, in the protocol's own framing, and nothing else: it cannot
start a turn of its own, answer a card, run a command or change a setting,
because any process of the same user can open it, and a door that could do
any of that would be a way around every approval the session asks for. A
session that cannot open its socket says so once as it starts and takes
nothing; a line sent to it is told the session is not listening.

What arrives is a steer, handed to the turn the way one typed into the draft
is: a working turn reads it at its next boundary, and an idle session takes
it as its next instruction. It is not the person at this keyboard, and the
session never pretends it is. The transcript shows it as a steer from a
fourth source, naming the slot that sent it — or the command line, where no
session did — with the line beneath; the record files it as a steer from a
session, beside the lane, the orchestrator, the reading and the landing; and
the model is handed it under a wording that names the sender and says it
carries no authority, so a colleague's note reads as one and not as an order
from the person it works for. The wording is a file like the steer's
(`prompts.session_steer`), and a replacement places the sender through
`{{source}}`; the line follows whatever it says, since the line is the
message. A script that speaks for a session names it with `--from`; left
out, the sender is the one session saving from the checkout `shhh send` was
run in, if there is exactly one.

A line carries no authority on the receiving side either. A card that is
waiting when it arrives goes on waiting — the line joins behind it and
answers nothing, however much it reads like `y` — and a slash command in it
is text, since it never passes through the draft. A line that arrives while
a turn is cancelled is not put in the reader's draft, where sending it would
make it theirs; it goes back to waiting on its card.

`sessions.inbound` says what becomes of one: `accept` hands it to the turn,
`refuse` takes nothing and tells the sender so, and `hold` puts it on a card
naming the sender, answered with `[y]` to pass it on or `[n]` to drop it and
nothing else — passing a colleague's words to the turn is a decision rather
than a confirmation, so the card has no default for enter or esc to take.
Left unset it is `hold` under auto and `accept` otherwise. Auto is the one
mode whose turn goes on to run commands nobody is asked about, so a line from
elsewhere waits there for a person to read it; in every other mode each act
the line could lead to is still put to one, and holding it too would only
make the person answer twice. The card opens only onto an empty draft and a
screen nothing else holds, so a sentence being typed cannot answer it with
its next letter and a decision already waiting is not pushed aside; the
sender is told the line was held.

A served session is not among the ones listening: it has no terminal to hold
a card on, and a client of `shhh serve` steers it over the protocol it is
already speaking.

### A slot belongs to one session

A session that was never named is called by the moment it began, and for a
while that name was also how the autosave found the place to write. Two
sessions started in the same second therefore shared one slot, and because a
save replaces what the slot holds, whichever of them saved last was the only
one left: the other conversation was gone, and nothing said so.

So the slot is taken from the store rather than read off the clock. A session
claims its slot when it starts, and the claim is the write that settles the
collision — the second session in the same second is given the same timestamp
with a counted suffix, which is a name a person can still read in a listing.
A claimed slot holds nothing until the first save and is not listed until
then, so a session sitting idle is never what reopening the last conversation
offers.

That leaves the other half: a slot can still fill up with somebody else's
messages, when two sessions resumed the same conversation. A save that finds
its slot grown past what this session put there is refused, because replacing
those messages would be the last anyone saw of them. The session takes a slot
of its own instead and carries on saving there, and says both halves in one
line — a refusal that left the conversation unsaved would protect one
transcript by losing another. Two sessions on one project are a thing people
do on purpose; neither of them may quietly cost the other its work.

### A save writes the turn, not the conversation

A conversation is autosaved as it goes, and for a long time each of those
saves put the whole thing back: every message deleted and written again so
that the last sentence would be on record. That is the most work at the moment
there is least to do, and it grows with the sitting — the two-hundredth turn of
an afternoon rewrote two hundred turns to record one.

So a save writes what the slot does not have yet. A conversation grows at the
end and leaves what is behind it alone, which is what makes an append the
honest description of nearly every save there is.

Nearly every, not every: a rewind drops the tail, and a compaction puts a
summary where the opening used to be. Those did change what was behind, and
they are written whole. What tells them apart from an ordinary turn is a
fingerprint of what the session last left in the slot, rather than a count of
it — a conversation can be rewritten into one exactly as long as the one it
replaced, and a save that trusted the count would append onto messages nobody
is having any more.

### A save that could not be made says so

A checkout with several sessions in it has several processes writing to one
store, and the database hands a second writer its lock back rather than
waiting for it in one case: a save that read the conversation before it wrote
one, which is every save there is. So a write that is refused a lock is made
again, from the beginning, for about half a second — and made again means
read again, so a slot another session really has taken over is still refused
rather than overwritten by persistence.

What that cannot rescue, the session says out loud. A save that fails leaves
a row in the transcript naming the slot and the reason, and a line in the log
behind it. The conversation is still on the screen and the next save tries
again, but quitting on an unsaved turn loses it, and the moment to learn that
is while there is still somebody reading — not when the conversation is
reopened and the last hour of it is not there. An unattended run prints the
same sentence to its error output.

### A conversation is kept for a window

`chats.retention_days` prunes saved conversations the way history, report
pages and the session record are pruned: a conversation nothing has written to
for longer than the window goes, and the branches hanging off it go with it.

**The window is the record's, and not history's.** A record row and the
conversation it names are two halves of one thing — the row says what a
session cost and the slot says what it said — so a store that kept the figures
for six months and the words for good would answer half of every question at
twice the size. A hundred and eighty days is what both are kept for, and the
two windows are one constant rather than two numbers that happen to match,
because a record naming a slot the prune had already taken is the failure
either of them drifting produces.

**It is also the one window here you can turn off, and a negative is how.**
The other three hold residue — the commands a session generated, the pages it
produced, the figures it recorded — and residue kept forever is a store that
only grows. A conversation is not residue: it is the work, and it is the half
of this store a person would actually miss. So `chats.retention_days = -1`
keeps every conversation for good, and nothing else here takes a negative for
an answer.

**A duration is a proxy, and the honest one would be a shape.** A conversation
stops being worth keeping when it stops being worth reading, and the store
knows something nearer that — a conversation of one turn nobody ever resumed.
Until a rule of that shape exists, the window that matches the record is the
one that keeps the two halves together, which is the mistake worth avoiding
first.

**What a run leaves behind is not left for you to find.** A backlog run is
dozens of stages and every one of them saves its conversation, so the runner
takes an item's away again once the item has gone through
([`todo.md`](todo.md#a-sprint-is-runs-with-a-session-between-them)). Without
that, a night of unattended work would bury a person's own conversations under
a list of timestamps they had nothing to do with.

An item that stopped keeps all of them, and the decision waits for the item to
be over rather than being taken as each stage ends. A run rarely stops on the
stage whose own turn went wrong: it stops at the checks, several transitions
after the turn that wrote the code they are checking — so a rule applied stage
by stage would delete exactly the conversation the block is about. Which of
the kept ones is worth opening is not something the runner knows either, so it
keeps them and says how to open the last.

**A family goes or stays together.** The window is put to the whole branch
family and answered by its newest member, because a branch is a tail of the
conversation it forked from — which is already how deleting one by hand
treats it. Judged a row at a time it would cut both ways and both are wrong:
an old root would take a branch somebody worked on this morning, and an old
branch left behind would be a conversation under a name nobody typed.

### Finding a conversation again

Saved chats are searched by what was said in them. The picker inside a
session and `shhh chats search` put the same question to the store: the words
in the messages, and the words in the title a reading gave the session. A
session nobody named is called by the moment it began, so its name is a
timestamp — searching the names alone would only ever find the conversations
somebody had already thought to label.

Both halves are needed. A conversation that holds no messages yet still has a
title, and that title is the only thing there is to find it by. Each further
word narrows the answer, and each is looked for anywhere in the conversation
rather than in one message of it: two words a person remembers are as likely
to be a question and its answer as one line.

Command history is searched the same way, over an index of its own, and so
the same rule applies to both: **the search knows words, and it takes them as
prefixes.** Typing `fail` finds `failing`; typing `ail` finds neither. That is
the trade for a search that does not get slower every month the store is used
— the alternative reads every row in the table, which is fine on the first day
and is not what a person searching a year of history has.

### Housekeeping

**The four windows are swept once a day, not once a process.** The sweeps used
to run on the first store a process opened, which is right on a workstation —
a process there is a person starting a session — and wrong on a machine
working a backlog, where a sprint is dozens of processes an hour and each of
them paid for four full-table sweeps over tables whose oldest row moves once a
day. The store carries when they last ran, and the right to run them is
claimed rather than read: two runs starting in the same second would both find
a stale stamp and both sweep. Nothing schedules them and nothing runs them on
an empty machine — a command that never opens the store leaves the sweep to
the next one that does, which is how it has always worked and is what keeps
this out of a daemon.

A saved chat can be renamed and deleted where it is listed — the picker
inside a session, the browser `shhh chats` opens, and the same command with
a verb for a script. Deleting asks first, names the chat and the branches
that go with it, and defaults to No; a branch is a tail of the conversation
it forked from, so it goes with the conversation rather than lingering under
a name nobody typed. Renaming keeps every branch, and refuses a name that is
already in use rather than merging two conversations under one name.

The one chat that cannot be touched is the one the session is in. Its slot is
the one every autosave writes to, and a key that deleted it would be racing
the save; the row stays in the list and says why.

### A title you did not write

A session that was never named is called by the moment it began, and a list
of those is a list of timestamps. So after a session's first completed turn,
a cheap model reads the exchange and writes a title of a few words, shown
beside the slot's name wherever chats are listed.

Three rules keep it honest. A name you give a session — `/save name`, or a
rename — always wins, and such a session is never asked for a title. A
reading that fails leaves the row untitled and is retried once, after the
next turn, never in a loop. And the reading is on by default: it used to be
off unless a summary model was named, but a model now always resolves down
the bounded-call chain ([a bounded call runs on the small
model](providers.md#a-bounded-call-runs-on-the-small-model)), and the gate
left most listings a column of timestamps. `summary.title` and `/ui title`
turn it off.

A title says what a conversation is about and not how far it got, so beside
it the session keeps a standing account: at most two sentences on what it was
doing and where it left off. It is written while the session runs, never by
asking you and never when you come to resume:

- **When.** At a turn's close, no more often than every
  `summary.resume_interval_turns` turns (three unless set; a negative turns
  it off, and so does `summary.disabled`). Once more where a new session
  leaves the old one, when a turn has closed since the last reading, and that
  reading rides the save that leaves the slot. A quit never takes it: a quit
  that waited on a model request would hold the terminal for as long as the
  provider took, so it saves the account the session has and marks the slot
  as owing a reading. The next time the slot is opened the reading is taken
  before the first turn, with the foot row saying `reading the session…`
  while it is out; one that fails is taken again when the next turn closes. A
  headless run takes one reading as it closes, except a stage of a backlog
  run, whose conversation the runner deletes once the item goes through; a
  served session keeps the screen's rhythm.
- **How.** Each reading revises the one before it rather than describing the
  session from nothing, so an account that was right about the goal stays
  right after the goal's turns scroll out of what it reads. It reads what you
  asked and what the assistant answered, never a tool result. A compaction's
  handoff is kept in the same place, and whichever was written later stands.
- **What it costs.** One bounded request on the account's flow — the summary
  model's key, then the one cheap key, the provider's small model, the
  session's own — billed as a summary, so the rail's spend and `/stats` show
  it beside the title. At the default interval that is one request every
  three turns and one on the next opening after a quit; a failed reading changes nothing.
- **Where it is read.** Under the title in the preview of the browser
  `--resume` and `shhh chats` open, after the readings on each row of the
  picker inside a session, on the line under each row of `shhh chats list`
  and as `summary` in its `--json`, and as the first thing a reopened
  conversation is told about where it stood
  ([a resumed session sees the tree as it is](#a-resumed-session-sees-the-tree-as-it-is)).

## Memory is what shhh knows about your project

Durable facts that outlive a session: a preference, a project convention, a
correction you made, a lesson learned. They can be scoped to one project or
kept globally.

Three constraints define the feature:

- **Every memory is proposed and never assumed.** The session may suggest one;
  you save it or decline it. A declined proposal is not raised again.
- **A memory is short, general and durable.** Not a file's contents, not a
  session-specific fact, and never a secret. Something that is only true today
  is noise by next week.
- **You can see, reword and delete all of it.** A tool that accumulates
  opinions about your project without showing you the list is a tool you
  cannot correct.

Recall is bounded, and the bound is visible. A session carries only so many
entries, and only so many tokens of them, into its prompt. An entry too long
for what is left is stepped over rather than ending the list. The entries are
ordered by scope and then by age, never by size, so one paragraph-length
project note would otherwise sit in front of ten short preferences and keep
every one of them out of a prompt with room for all ten. Whatever did not fit
is counted, and the inspector rail's tool block says how many: a memory the
session never saw is otherwise indistinguishable from one nobody ever wrote.

The way out of that count is to shorten an entry, which is why a memory can be
reworded rather than only dropped. `/memory edit <id>` opens the entry in your
own editor and saves what comes back; `shhh memory edit <id> <text>` does the
same from a shell. Both keep the scope, the kind and the provenance you
already confirmed — rewording a memory is not restating it — and both mark it
as freshly stated, so the entry you have just fixed sorts to the top of the
list rather than below the ones you left alone.

A no is written down, which is what keeps a declined proposal from being
raised again in the next session as well as this one. It is kept for the
project, in the same local database as the memories and not in the checkout:
it is your answer and not a fact about the code, and a file in the tree would
travel with a clone to someone who never gave it. A proposal is recognised by
its text with case, spacing and a closing full stop set aside, because those
are the differences a model makes when it proposes the same sentence again; a
sentence that says something else is a different proposal, and you are asked.
The model is told up front that a text you declined before is refused, and
when it proposes one anyway no card opens and it is told the no stands. Told
in advance, it takes that as your answer and moves on, where a refusal it did
not expect reads as an obstacle and gets the sentence reworded until it is
past. A no is not forever: `shhh memory declined` lists what this project
declined, and `shhh memory undecline <id>` takes one back.

A proposal can come from the record as well as from the model, and it is
answered the same way. `/patterns` reads what this checkout's sessions kept
doing ([what repeats is counted](#what-repeats-is-counted)) and offers each
pattern as the one thing that would stop it: a file read in session after
session as a memory saying what the file is for, a suite that failed before
it passed as a lesson, a command you were asked about and allowed every time
as a line in the checkout's allowlist, and the same commands run in the same
order as a skill. Which of those a pattern becomes is decided by the code,
never by a model; a cheap model is asked only for a memory's or a skill's
words, from the pattern's facts and the conversation lines that made it and
nothing more, and when it cannot answer the code's own words are offered. A
memory is answered on the memory card, the one the model's proposals are
answered on; an allowlist line or a skill on a card showing the exact line or
file it would write, and the write takes `y` and nothing else: enter is the
key that opened the card, so a second tap of it writes nothing. Every card has two ways of saying no: not now leaves
the proposal for the next time you look, and never writes the no down, under
the kind of thing proposed and the pattern itself rather than its wording, so
a reading that words it differently next week does not bring it back. A
checkout you have not trusted is offered no allowlist line and no skill,
since a session there reads neither its settings file nor its skills. The
start screen offers the list when it has something in it.

### Recall reaches every surface

The same memories are recalled wherever a conversation opens: the session on
your screen, an unattended `shhh code -p`, and a session served over the
protocol. A preference you stated once is a preference about the work, not
about which door you came in by, and one that applied on the screen and not in
a scripted run would look like a preference the tool had forgotten.

Proposing a new one is the half that does not travel. A memory is proposed and
never assumed, and a proposal has to be confirmed by somebody, so the tool
that makes one is registered only where there is somebody to confirm it.

A sub-agent is handed what the session recalled rather than reading the table
for itself. The memories belong to the conversation the child was spawned out
of — a child that queried on its own could be working from something the
session it serves was never told — and one read answers a whole fan-out.

## Metrics are what it cost

Usage per model: requests, tokens, spend, latency and its tail.

Two rules make the numbers trustworthy. **A reading with nothing behind it is
left out** rather than drawn as an empty row — a fabricated zero is worse than
a gap, because a gap is legible as a gap. And **requests that never answered
are their own category**, because that is a cost you did not ask for and
folding it into the successes hides exactly the thing worth seeing.

Where no model can be priced, the split is over tokens, and it says so.

## Observations are what the session did

Every agent session leaves a record of what happened in it — not what was
said. Which tools were called, in which round of which turn, how long each
took and whether it failed and how; what the permission policy decided and
why; how every turn ended and how many rounds it took; and each time one of
the loop's own safeguards spoke — the repeat detector, the round cap, the
context trim, the summarizer's reading of whether the work was still on
target. Beside the events, the record says what the session ran under: the
build, a fingerprint of the system prompt, how many skills loaded, a
fingerprint of the checkout, and the settings it was configured with — and,
on the row itself, how the session came out.

The record exists so the prompts and the workflow can be improved against
evidence rather than anecdote. "The agent circles" is a feeling; "the repeat
detector fires in one turn in six, and those turns average forty rounds" is
a number that a prompt edit either moves or does not. The provenance is what
lets two weeks of sessions be split into before and after that edit.

**The record is content-free by construction.** Never a prompt, an output, a
path, or a command: every string stored is a fixed identifier — a provider,
a model, a tool, a skill's name — or a code from a closed set. This is what
makes recording every session unconditionally the right default: there is
nothing in it to leak, so there is nothing to opt out of. It is also what
makes the record safe to export and share.

**The record never interrupts the session, and it says once when it has
stopped.** A write the store refuses is dropped and counted, never retried and
never allowed to fail the work. A record that stopped is not the same as one
that is empty because nothing happened, though, so the first failed write
raises one line in the chat — `the session record stopped writing: <error>` —
and the sprint runner closes its output with the same news on its own line
when its row failed to write. Failures after the first are counted and silent.
The model is told nothing.

**A base rate is recorded before a guard is built on it.** Every summarizer
reading is recorded, not only the ones that say the work drifted; every turn
end, not only the ones that hit the cap. A threshold chosen without the
denominator is a guess, and a guard that fires on a guess is one that
interrupts work that was fine.

**Joining the record to the conversation is a deliberate act.** A session's
record names the saved conversation it wrote, and the export can put the two
side by side — but only when asked, in so many words, because that is the
moment the export stops being content-free and the reader should know it.

Sessions can be recorded and never read; the record can be exported as JSON
and purged entirely.

### A round can be read back

The record says a session made thirteen searches, ten reads and no writes
across twenty-seven rounds. That is the shape of a session and not its
subject, and the question anybody tuning the steering, the check-ins or the
detectors actually asks is the other one: twenty-seven read-only rounds, or
twenty-seven read-only rounds asking one question over and over?

So a session's own page says what each call was pointed at — `search · r8 ·
steeringItem ./internal/ui/chat · 57ms` rather than `search · r8 · 57ms` — in
the same words the activity feed and the summarizer's reading use for the
same call. One call reads one way everywhere; otherwise a row here and a row
there describe the same call differently and nobody can tell whether the
difference is the call or the renderer.

**The target is read out of the conversation, never stored beside the
event.** A path or a pattern is content, and the record is content-free by
construction — that is what makes it safe to export without reading it
first. So the target is drawn, at the moment the page is printed, from the
conversation the session already saved on this machine. `shhh observe
export` carries the timeline it always carried and none of the targets, and
the page's header says so where a reader will see it before the rows.

**The two tables are joined by a position, and the position is on the
message.** An event has always known which turn and which round it happened
in; a message now carries the same pair, written as the conversation is
appended to. The other direction — the event carrying the message's sequence
number — was the alternative and is worse twice over: the sequence a call's
result will land at is not known when the event is written, and a sequence
number is not a stable name for a message, because a compaction rewrites the
conversation from zero and every earlier event would afterwards point at
somebody else's words.

**A session's link to its conversation is a reference.** It used to be the
slot's name, matched as text — so renaming a saved conversation, or a
session being moved to a fresh slot because another process had taken the
one it was in, cut the record loose from the words it was about. The name is
still on the row, because that is what a person types and what the export
has always carried; every join, including the export's own transcript, uses
the reference.

**The conversation and the record are kept for different windows, and the
conversation goes first.** A saved conversation is deleted by hand and
pruned on its own retention, while the record that explains it is kept for
twice history's. So a reference is a link that is allowed to break: deleting
or pruning a conversation empties the link rather than being refused by it,
and the session's page then says there are no words to show — the same
answer it gives for a child. The alternative is a record that holds
conversations hostage, and a retention sweep that stops working the moment
anybody's session is linked to one.

`shhh observe session <id> --transcript` goes one step further and prints
what each call came back with under its row, bounded the way the session's
own feed bounds a result: the head of the output and a line saying how much
was left. It is the same deliberate act the export's `--transcript` is, for
the same reason.

**A sub-agent's conversation is not kept, so a child's calls have no targets
to show, and its page says so.** A child is the run with nobody watching it,
which is exactly the run somebody later wants to read — but the only place a
conversation can be kept is the table of saved conversations, and every row
in it is one a person can open, resume, rename and search. Filling that with
the dozens of conversations a fan-out holds would change what `shhh chats`
and `--continue` mean in order to answer a diagnostic question, which is a
bigger change than the question is worth. A child's page draws the shape it
has and says the words are absent, rather than drawing a timeline of
nameless calls that reads as a session which made none.

### How much looking comes before the first write

One reading is drawn out of the tool events rather than counted as it
happens: how many calls a session spends on reads, listings, searches, globs
and the language server's questions before the first call that changes
something. It is on the dashboard as the middle session's count, on a
session's own page as that session's, and in a comparison as a rate either
side of whatever changed.

It answers one question — whether opening a session on a repository the
model has not seen is mostly spent finding a place to start — and it is the
number any answer to that has to move.

The count is calls and not rounds, which is the one figure in the record
where that distinction had to be made. The round a call was made in is
optional: a surface that keeps no accounting of its own writes no position
at all, and a round count over those sessions reads as one whichever way
they went. The tool name is on every row the record has ever held.

A session that never wrote is counted beside the reading rather than in it.
There is no such figure for it — nothing ended the looking — and a zero
apiece would say those sessions found their place immediately, which is the
opposite of what happened. The share that reached a write is printed next to
the count for the same reason, because a population that stopped writing
would otherwise look like one that got faster.

### A command is recorded by what it was for

A tool call is recorded by the tool's name, and for every tool but one the
name says what it did: a `search` searched. The one it does not is the shell.
"The model ran 443 commands" says nothing about whether those were builds
nobody could have done another way or file reads a built-in tool would have
answered with no card and no classifier round — and that is the question
anybody deciding what the built-in tools lack is asking.

So a command is recorded with one word for what it did: `read`, `search`,
`list`, `write`, `edit`, `build`, `vcs` or `other`. The first five are the
ones a built-in tool answers; the other three are the ones none does. The
dashboard splits the window's commands by that word, beside the tool mix, and
a comparison draws each word's share of both cohorts' commands, so whether a
change moved reads off the shell is one reading rather than two.

**The word is read off what the line runs, never kept beside the line.** The
command is content — it names paths — and the record is content-free by
construction, so the word is decided where the command runs, from the same
reading of a shell line both approval gates use, and only the word is
stored. A line that runs several commands is filed under the strongest thing
it did: an append through a here-document is a write however many reads came
with it, and a test run piped into `tail` is a build. A program the reading
does not recognise is `other` rather than a guess, and so is a script run by
its path.

**A program that reads or writes by how it was invoked is read by its
options.** `sed` without `-i` is a read and with it an edit. An archive or
compression program is a write unless it was told only to show what it holds:
`tar t` and `unzip -l` list, and `unzip -p`, `gzip -dc` and `gunzip -c` read.
`sqlite3` handed a query or a schema command is a read, and `python -c` is one
when the snippet reads JSON and nothing in it could write. Every other form of
them keeps the word it had, so a line counted as a read is one a built-in
reader could have answered.

**A command recorded before the word existed stays unrecorded until someone
asks.** Those rows are counted apart from `other` — other is a reading of a
line, and those are lines nothing read. `shhh observe classify` reads each
one back out of the conversation this machine saved beside it, the way a
session's page reads its targets, and writes the word onto the row: only the
word, on this machine, as a deliberate act. A command whose conversation is
gone, or that was recorded before messages carried a position, stays
unrecorded, because pairing it by order alone would hand it a neighbour's
line.

The word goes to the local record and its JSON export and nowhere else — not
to the trace a collector receives, not to the session's page, not to the
model.

### What repeats is counted

Every other reading of the record is an aggregate over a window: how many
reads, how many asks, how many failures. None says whether the same thing
happened in session after session, which is the cost a person keeps paying
without seeing it — the same file read again at the start of every session,
the same command put to them every afternoon, the same check failing before
anything else is tried. `shhh observe patterns` names those, for the checkout
it is run in, by arithmetic and with no model.

**Three things are counted, each by the sessions it happened in.** A path the
sessions read, searched or globbed in, with how many calls a session it took;
a command a person was asked about, keyed on its first word and its first
argument — so `go test ./...` and `go test -run X` are one habit — with how
often the answer was yes; and a quality-gate suite whose first failing run in
a session came before any pass. Each is listed where it happened in at least
three distinct sessions of the window, or as many as `--min-sessions` says. A
thing done forty times in one session is that session's shape; a thing done
once in each of nine is a habit, and only the second is a pattern. The
dashboard draws one line naming the top of each table and the way in.

**The subject comes from the conversation, joined the way a session's page
joins it.** The record holds that a read happened in round eight of turn
three, never what it read; the path is read out of the conversation this
machine saved, by the same session, turn, round and position
([a round can be read back](#a-round-can-be-read-back)). A command is harder:
the record's ask names no call. So an ask is put to a command only where the
conversation holds that one call in its round, since a second call beside it
— a read outside the working scope is asked about too — might have been the
one the card was for, and a pairing by order would file one call's answer
under another's line.

**A pruned conversation is a count without a path, and is said so.** A
conversation is kept for a shorter window than the record that explains it
([the record is kept for a window](#the-record-is-kept-for-a-window)), and a
sub-agent's is never kept. Reads whose conversation is gone, and asks that
cannot be put to one command, are counted under the tables in a line of
their own rather than left out: left out, a checkout that keeps its record
longer than its conversations would read as one that repeats itself less.

**Nothing is written.** The reading is a report for the person: no memory,
no setting and no row is made from it, and the model is told none of it.
What a session's `/patterns` proposes from the same counts is written only
on your yes, card by card
([memory](#memory-is-what-shhh-knows-about-your-project)).
The paths and commands it prints are content, read on this machine at the
moment it runs, the way a session's page prints its targets; they never
reach the record or its export.

### Startup and waits are timed

A session that took twenty seconds to show its prompt left no row anywhere,
and a turn that ran eight minutes was one number on one row. "It hung" was
then a guess at a cause. The record now holds where that time went.

**Startup is a row per phase.** Reading the configuration and the keymap;
opening the store, catching it up on its migrations and scheduling its prune;
reading the checkout; each MCP server's connect; looking for the language
servers; and the first prompt drawn. The checkout is read once — its root,
its commit, its branch and its changed paths — and the start screen, the
prompt, the reading that tells a turn the tree moved and the record of what
the session changed all start from that one reading rather than each asking
git a moment apart; it was most of what a start spent before the first
request. Each row has its duration. The first prompt's is measured from
the process starting rather than from the phase before it, so it is the whole
of what the person waited, and the phases before it say what that was made
of. The phases run before the session's record exists — the configuration is
read before any command, the servers connect before the session opens its
row — so their rows are held until the record opens and written to it then.

**A server's row carries its name and a word for how its connect came out.**
The name is an identifier, on the footing a server's tool already has in the
record. The word is the connect's own status — connected, failed, disabled,
untrusted, missing an environment variable, or excluded from a conversation
— with a connect that ran out of time told apart from one that failed,
because the two are fixed differently: one wants a longer wait or a warmer
cache, the other wants its definition read. What the server or its transport
said about why is never in the row. That text can carry a URL with a token in
it, and the record is content-free by construction rather than by a scrub.

**A turn's time is split four ways.** At every moment a turn is waiting on
one thing: the model before the first event of the request it is answering,
the model writing from that first event to its last, the round's tools —
running, or being decided by the policy, the classifier or a hook — and the
person, from a card put in front of them to their answer. The approval card,
a question, a plan and a paused or held round are all the person's. The four
are summed from the stamps the turn's own duration is measured from, so they
add up to it: an eight-minute turn reads as six minutes of a command, one of
a person deciding and one of the model, with the gap between an `ask` and
its answer read directly instead of by subtracting two rows.

**The longest quiet stretch is recorded once per turn.** It is the longest
time in the turn in which nothing reached the screen — no prose, no shown
reasoning, no row, no card — with what the turn waited on through most of it,
and how many stream events arrived in it that drew nothing: a keepalive, or
reasoning on a rung that hides it. A stretch where some arrived is filed as
quiet, and one spent waiting on the model where none did as silent. They are
different faults: a quiet stream is a model thinking where nobody can see it,
and a silent one is a connection that may be gone. A stretch spent mostly on
a tool or a person is filed as waiting, because no stream was open to say
anything, and a long build is not a dead connection. **The events are counted
and never kept.** A reasoning delta is the model's own words, and the count
is the whole of what telling the faults apart needs. A turn paused at its
round cap writes its stretch at the pause, since the person may never take
it up again; granted more rounds, it writes another only if a longer one
came after.

**The record is read three ways, by arithmetic and with no model.**
`shhh observe startup` ranks each phase and each server over the window by its
median and its worst, with how the connects came out, and says on the line of
a server that timed out or took over half its bound the keys that set it.
`shhh observe quiet` lists the ten longest stretches with the session, the
turn, what it waited on and whether the stream delivered anything, and the
dashboard names the longest and the way in. A session's page draws each
turn's split under its row. Where a turn's time was not split the reading
says so and never counts it as zero; a figure summed across a turn's rows
takes the last row of each turn, since a turn granted more rounds writes its
whole split again.

The timing rows go to the local record and nowhere else: not to the trace a
collector receives, and not to the session's timeline or the export's event
list, which carry what the session did rather than what it waited on; the
split on a turn's row is read from them. Every surface splits its turns: the
chat, an unattended run, a served session, a sub-agent and the one-shot, whose
person is the one reading the command it drew. A turn recorded before its
surface did leaves the four columns empty, which reads as unrecorded rather
than as a turn that waited on nothing.

### The record is kept for a window

The record is pruned the way command history and generated report pages are:
sessions that ended longer ago than `observe.retention_days` go, and their
events go with them. A store that only grows is not a harmless one: the record
is written by every session unconditionally, and a table nobody trims
eventually makes the reading of it slow enough that nobody takes the reading.

**The window is longer than history's, because the reader is a different
reader.** History's window is about a person remembering a command they ran
last month. This one is read by a comparison of two cohorts, and a comparison
of a change made in one quarter wants the quarter before it as well; the
default is a hundred and eighty days, twice history's, so that a question
asked about last quarter's edit still has both sides of it to answer from.

**Pruning a session takes everything hanging off it in one act.** Its events
go with it, and so do the sub-agent sessions it spawned, whose spend means
nothing without the session that spent it — an event or a child left behind
would be a row no reading could place, since every figure is drawn by joining
back to the session. Nothing is ever taken on account of an ending it never
wrote: a session with no end time is either still running, or waiting to be
closed by the next session's start, which brings it inside the prune's reach
the ordinary way, and it leaves early only when the session that spawned it
goes.

**The window and the switch stay apart.** `shhh observe purge` still means
everything, in one act, on purpose. Retention is the answer to "I do not want
a store that grows forever"; purge is the answer to "I want none of this",
and a window that quietly did the second thing would be the one setting in
the product nobody could trust.

### The record can leave this machine

Set `otel.endpoint` to a collector and every session is also sent to it over
OTLP: one span per session, one event on that span per row the record keeps,
and the totals the session spent as attributes on the span. It is off until
an endpoint is written down, and the endpoint is the only setting — what
gets exported is the record, and the record is fixed.

**It is the same record, not a second one.** Every event is reported to the
store and to the collector from the same arguments at the same moment, in
the same words: the outcome the row keeps is the outcome the span event
carries, and the codes are the closed sets the record already reasons in. A
dashboard built on the export and a reading taken with `shhh observe` are
therefore two views of one thing rather than two numbers that have to be
reconciled.

**The content-free posture is what makes this safe to switch on.** There is
no filter between the record and the wire, and there deliberately is not
one: a filter is a mechanism that can be wrong one day without anything
failing, and the reason none is needed is that there was never a path, a
prompt or a command in the record to remove. What crosses the network is
what the local table holds. The one thing that does not cross is the name of
the saved conversation a session is writing — that name is the join from the
record to what was actually said, and putting the two side by side stays a
deliberate act at the export command rather than something that happens to
every collector on the network.

**A fan-out arrives as one trace.** A sub-agent's span hangs under the span of
the session that spawned it, and says what kind of session that was, so a run
that split into six children opens on a dashboard as one piece of work rather
than as seven sessions that happen to overlap. What the child's span does not
carry is which row it is in this machine's database: the parent link in the
table is a number that means nothing anywhere else, and the trace is how the
relationship crosses the network.

**A collector that will not answer costs a session nothing.** The connection
is made when a session ends, not when it starts, so an endpoint that is down
is invisible until then; the attempt is bounded and never retried; and a
failure switches export off for a few minutes and writes one line to the
diagnostic log. Off for a few minutes and not for good: a collector is
restarted, a gateway is redeployed, a laptop closes its lid on a train, and a
session that runs for hours would otherwise spend all of them sending nothing
to something that came back a minute later. The next session to end after the
pause is the probe — nothing polls a collector to find out whether it is
back. A session that ends because you started a new
conversation does not wait for the send at all — that boundary is crossed
while you are sitting in front of it, and a collector that is merely slow is
not allowed to be felt there. The record is a by-product of doing the work, so it
is never a reason for the work to wait or to stop. `shhh doctor` names the
endpoint when one is set, so where the record goes is visible without
opening the file.

### A sprint is one tree

A backlog run is one item after another and an item is a handful of stages,
and every stage is a process of its own. Left alone, the record of a night's
work is dozens of one-shot runs it cannot tell from dozens of unrelated ones:
nothing says they were the same piece of work, so "what did that item cost" is
a question nobody can put, and the prune, which takes a session's family
together, has no family to take.

**So the runner opens a row of its own and every stage hangs under it.** The
runner spends nothing — the tokens are all spent by the stages — and that row
is the parenthood and nothing else. It is passed to a stage in its environment
because that is the only channel a driver that starts a process has to it, and
the stage links its row where it opens it, so a stage spent as a conversation
and a stage spent as a coding run link the same way.

**The trace and the table disagree about this one parenthood, deliberately.**
A sub-agent inside a session hangs under its parent in both, because the
parent's span is right there to hang from. A stage is another process, and the
parenthood a trace carries is a span context this one was never handed — so
the row is linked and the span is a root of its own. An id that names no row
is a link that cannot be made rather than a run with no record: the row is
opened without it, because an unlinked row still says what the run cost.

### Every composition is one population

Every composition shhh runs — a session, a headless run, every sub-agent, and
the one-shot — writes the same rows into the same table. A number drawn from
one of them is a number about that surface and not about the product: a tool
error rate taken only where a person was watching says nothing about the runs
nobody was watching, and those are the ones a guard is built for.

So the one-shot is recorded as what it is — one request, so one turn, with no
rounds and no tools — rather than given a shape of its own, and it joins every
aggregate without any of them learning what a one-shot is. It is recorded when
piped into a script as much as when shown on a card, because the piped one is
the one nobody watched. A sub-agent is recorded with its own provenance rather
than its parent's, because a child routinely runs a different model under a
different prompt, and a row that borrowed its parent's would say it ran under
something it did not. Nothing that reads the record has to know which surface
wrote a row.

The words are the same everywhere too. A turn that stopped at its round cap is
`cap-paused` whether a person could grant it more rounds or not; a call the
safety prompt refused is `cancelled` on the same footing as one escaped off a
card. Where two surfaces would otherwise spell one event two ways, the record
takes the spelling that lets the two be added up, and leaves what actually
differs between them to the exit code and the screen.

### What a session ran under

A change to a setting is only worth making if the record can say whether it
helped, and it can only say so if it knows which sessions ran under which
value. So every session is stamped with the settings that were in force when
it started: the permission mode, the reasoning level, the round cap, how many
rounds pass before a turn is asked to take stock, whether the summariser was
taking readings and on which model and at what interval, the classifier's
model and the backend it was asked on, the containment profile, whether a writer's commands had to be
contained, and whether a print run said its machine was disposable. These are values, not
merely fingerprints, because the question a tuning loop asks is "sessions at
interval 10 against sessions at interval 20", and a hash has no order and no
meaning to group by.

**Two of them are not settings at all.** A session that is one stage of a
backlog run is stamped with the item it was working and the stage it was,
because the questions a sprint's record exists to answer — what did that item
cost, and which stage burns the rounds — are both a split over the window's
sessions, and a split needs a column. They keep the same rule as the rest: a
stage name is a word from the profile's own closed set, and an item slug is
the identifier a person files work under, the same class of name as the saved
conversation the row already links to. Like that name, neither leaves this
machine.

They are an allowlist, and the allowlist is what keeps the record
content-free: every one of them is a mode name, a level, a model name, a
count or a profile name — a fixed identifier or a code from a closed set.
Much of the configuration is paths and several fields are secrets, and none
of that is stamped whole. It reaches the record only as one hash over the entire
effective configuration, which is enough to tell "before I changed
something" from "after" for a setting nobody thought to list, and never
enough to read the setting back. A field added to the configuration is
outside the allowlist until someone decides otherwise; it is inside the hash
from the day it exists, so a change to it is never silently invisible.

The mode is stamped at the start rather than only when it changes. A session
that runs from beginning to end in the configured default changes mode
never, and a record that only noted changes would say nothing about it —
which is also what a session that recorded nothing at all says. The change
is still recorded when it happens, because a session that went from manual
to auto halfway through is a different fact from either mode on its own.

A session recorded before the settings were kept reads as having none. It
does not read as having today's defaults, because a reader comparing two
sessions would take the fill for a fact.

### An interruption has an outcome

The session interrupts its own turns — when a reading says the work has left
its instruction, when a reading says the work is done, and when the interval
comes round anyway. Every one of those is recorded with the reason it fired,
and until now that was the whole record of it: the numbers behind the
thresholds could be changed and the record would say the same number of
steers went out either way, with nothing anywhere saying whether a single one
of them landed.

So each interruption is paired with the next reading of that session, and the
pairing is what `shhh observe` draws: **steer → on-target**, with the share
of that kind's interruptions beside it and how many rounds later the reading
was taken. The denominator is every interruption of that kind, which is what
turns a count into a sentence somebody can act on — "a hundred steers" says
only that the threshold is low, and "sixty of a hundred steers were followed
by an on-target reading" is the thing a person changing it is trying to find
out. An interruption nothing read afterwards keeps its own row rather than
being dropped: dropped, it would quietly shrink the denominator and make the
machinery look better the more often it interrupted a turn that was about to
end.

The turn itself answers too. A turn the machinery interrupted files, once,
when it closes, what became of it: the word the turn ended on, or **steered
again** where a second reading found the same departure, or **withdrawn**
where the reader took the interruption back. One row per interrupted turn and
not one per interruption — a turn steered three times and finished is one
turn that took three steers, and a row for each would report it as three
successes. A withdrawal is filed here rather than at the keystroke for the
same reason: it is the cheapest evidence the thresholds have that the check
was wrong about a turn, and a turn that landed in two populations at once
would be evidence for nothing.

The same shape covers plan mode. An approved plan is the one place a session
has a written statement of what it was going to do, so a run that announces
work the plan never named raises a row against the approvals — once per run,
because every departure after the first is the same run still off its plan.

### A child ends for a reason

A sub-agent's lane says `failed`, and that word answers nothing. A budget
spent, a person pressing kill, a round limit reached with no way on and a
provider that stopped answering are the same word there and four different
answers to the only question anybody asks of a fan-out afterwards — whether
three concurrent children, thirty-two in total and a 1.2 million token budget
each are the right numbers.

So a child's attempt ends with a reason from a closed set — `done`, `budget`,
`killed`, `cancelled`, `cap`, `provider`, `unreported` or `failed` — and it is
recorded on the child's own row, beside what that attempt spent and the model
it spent it on. A budget is only answerable next to the spend it bounded.
`killed` is told apart from `cancelled` deliberately: both reach a child as a
cancelled context, and one is somebody deciding the child was not worth
finishing while the other is the child having been going fine when the
session left. `done` promises that the child wrote its report; `unreported`
is the child that stopped on its answer to the loop's own request for a
status note, was told once to carry on, and stopped on a note again
([`subagents.md`](subagents.md#what-comes-back-says-what-happened-to-it)). It
ended with budget to spare and work announced rather than delivered, which is
a different question about a fan-out from any of the others.

Three more facts ride the same row. **The last reading of the child's work**,
in the summariser's own vocabulary, so a child that ended `done` while every
reading of it said off-target is visible as such. **How many steers it was
given** over the whole attempt, which is what says whether steering a child
helps — the check's steers and only those. A person's redirect and the
orchestrator's are each a `steered` signal of their own, naming who gave it,
so counting them on the row as well would file every one twice and put a
party's redirects into the figure that is asking about the check. And **which attempt the row is**: a retry keeps the child's name and
its place in the batch, but it is a separate run with its own conversation,
its own budget and its own spend, so it gets a row of its own — and the
attempt number is the only thing that joins that row to the one it replaces.
The new attempt also says on its own record that it began again, because the
row it replaces was closed before anything could replace it. `resumed` is the
other word that says something began rather than ended: the child's turn
ended on a status note, and the next turn is the one it was told to finish
in. Counting it beside the ends that follow it is how often a note was taken
for a stop, and how often the turn it bought ended in a report.

### Whether it worked

Everything above describes what a session did. None of it says whether the
work was any good, and without that the record is a description rather than
an evaluation: a session that solved the problem and one its user gave up on
are the same row, and every rate beside them is a rate over both.

Two signals answer it, and they cost very different amounts.

**The quality gate's verdict is the one judgement nobody has to remember to
give.** The project's own checks run against a fingerprint of the tree, so a
verdict can never vouch for code it did not see, and a run that was blocked
by a broken setup or cancelled part-way is kept apart from one that failed
its checks — an infrastructure problem read as a failing test would move the
only objective rate the record has, so the pass rate is taken over the runs
that produced a verdict and the rest are named beside it. Every run that
finishes while the session is open is recorded with its verdict and the suite
that ran, whether the model asked for it or a person did.

The suite's name is recorded only when it matched one the project actually
defines. The model picks a suite by name and the gate runs without asking
anyone, so a name that matched nothing is text the model wrote, and it is
replaced with a fixed code rather than stored — otherwise there would be one
path where the model chooses what goes in a record that is content-free by
construction.

**A session's outcome is inferred, never asked for.** A card on the way out
of a session is answered by the people who were pleased and dismissed by the
people who were not, which is the wrong bias for the one field the whole
record is correlated against. So the outcome is read off how the session
actually left: the last turn to close finished its work (`completed`), was
cancelled (`interrupted`), or failed (`error`). A session that reached its
own exit with nothing finished is `abandoned` — the process survived to say
something, and what it says is that nothing came of it.

A turn that stopped at its round cap is not a close and reads as nothing at
all. A session waits there for a person to grant more rounds and a sub-agent
grants itself more and runs on, so a pause read as an abandonment would
describe every child that paused to take stock as one that gave up. If the
pause turns out to have been the end, the exit calls it abandoned then.

**The outcome is written optimistically and corrected, because the
interesting case is the one that cannot write.** A run the user gave up on
and killed is exactly the run whose exit path never executes, so an outcome
stamped only on the way out would record the sessions that ended well and
nothing about the rest — the same bias by another route. Instead every
closing turn stamps how the session has come out so far, and a killed process
leaves the last turn's reading behind.

That leaves `unknown` for a session that died before its first turn closed,
and it is a visible category rather than an abandonment. "The record cannot
say" and "nothing was finished" are different answers, and only one of them
is about the work; folding them together would quietly inflate whichever
figure a reader was about to trust.

### A rating is how you check the inference

An inferred outcome is worth what the checks on it are worth. `abandoned` is a
guess about what leaving without finishing means, and a few dozen sessions
somebody has actually judged is the only way to find out whether the guess is
any good. So the rating's job is to audit the outcome field rather than to be
it, and it is priced accordingly: it is one more card on a walk that already
exists rather than anything new to remember.

The walk asks about sessions beside commands, on the one card and the one set
of keys, newest first whichever kind each one is. Two lists asked one after
the other would spend the whole limit on commands whenever there were enough
of them, and the sessions would only ever be offered to somebody who had
caught up on everything else — which is nobody. `--commands` and `--sessions`
narrow it when only one of the two questions is wanted.

**A session is only offered when there is something to be reminded by.** The
record is content-free by construction: a session's row is token counts,
durations and codes, and nobody can say whether a fortnight-old row of those
was any good. What makes the question answerable is the conversation the
session left behind — its title, or failing that the first thing you said in
it — so a session with no saved conversation is not asked about at all. That
reminder is read for the walk and never written back; what the store keeps is
the answer, which is one bit.

**The accuracy figure stays what it was.** It is a figure about commands, and
folding a different judgement of a different thing into it would change what
it means without changing its name. The session answer lives on the session's
own row: it travels with the export, and the session's own page prints it
next to the outcome it is checking, which is the only place the two can be
read against each other one at a time.

There is deliberately no rate over the answers yet. A handful of ratings is
a sample to read one by one, and a percentage over six of them would lend
an authority the number has not got — the same reason the record refuses a
ratio over a cohort too small to divide.

### A comparison is two cohorts as rates

Everything above this is collection. The comparison is where the collection
becomes a decision: split a window's sessions on something the record
stamped — the prompt fingerprint, the config fingerprint, the build, the
model, any of the settings a session ran under, or the backlog item and stage
a run's sessions were for — and the two largest groups are drawn side by side,
with the direction and the size of every change between them.

**Rates rather than counts, because two cohorts are never the same size.** A
week either side of an edit is not a controlled experiment: one may hold
twice the sessions, and every count would then read as a change that is only
a change in how much work went through. Everything is per turn, per call or
per session, and the session counts sit in the header, where they are the
denominators rather than findings.

**A cohort too small to read prints its count and no rate.** The threshold is
arithmetic rather than statistics: at ten sessions one unusual sitting is a
tenth of the answer, and at six, two of them going the same way produce a
forty-percent difference out of nothing at all. A row that prints such a
difference invites acting on it, and nothing about a percentage says it was
made of two sessions. Refusing the comparison is the whole treatment — a
caveat printed beside a number loses to the number.

**Rounds per turn is compared at equal outcome, and the qualification is the
metric.** A change that made turns shorter by making them fail is an
improvement on the unqualified figure and a regression on the real one, so
the rows are grouped by how the turn came out first, and each carries the
share of turns that came out that way beside its rounds.

**It does not attempt significance.** This is a local store of a few hundred
sessions. The rates, the denominators and the direction are the whole answer,
and a p-value over a sample this shape would lend the screen an authority it
has not got. No row draws a tick or a cross either: fewer rounds is an
improvement unless the turns got shorter by failing, and more interruptions
is a regression unless they are what stopped the person having to break in.

**A window that ran two classifier backends is compared once per backend.**
A suite verdict rate or a decision share on the completion backend says
nothing about the decisions backend, so when the window's sessions carry both
values of `classifier_backend` and the split is on something else, the
comparison is drawn as one block per backend under headers that name it, and
the first row says so. A window on one backend, or a split on the backend
itself, is drawn as before.

A window whose sessions all ran under one value is an empty state rather than
every rate having appeared or vanished at once, and the JSON carries the same
figures the screen draws, from the same list, so the two cannot come to
disagree.

## The commands that read and tidy the record

Each listing is also a command a script can run. `shhh history` takes
`--limit` for how many entries and `--search` for words a prompt or command
carries; `history show <id>` prints one entry and `history clear` deletes them
all. `shhh rate` takes `--limit` for how many entries to review.
`shhh snippets` has `show`, `run`, `copy` and `delete`, each by name.
`shhh chats` has `show <name>` (with `--json`), `rename <old> <new>` and
`delete <name>`. `shhh memory` has `list` (with `--json`), `add <text>` and
`forget <id>`; `add --kind` is preference, convention, correction or lesson,
and `--global` saves outside this project. `shhh metrics --text` prints the
report as text, and `--window` bounds it to a number of days, as it does every
`shhh observe` report. `shhh observe compare --split` names the recorded value
to split on, and `shhh observe export` writes every recorded session.
`shhh logs` prints the tail of the diagnostic log: `--tail` says how many
lines and `--follow` keeps printing as it grows.

## Where it all lives

One local embedded database file, on your machine, in the platform's
conventional data directory. Nothing here is sent anywhere unless you write
down a collector to send it to, and then it is the session record and only
the session record — the half that has no prompt, no path and no command in
it — that leaves.

### An upgrade is appended, never inserted

The file is brought up to date when it is opened, one step at a time, and
what it records about itself is how many steps it has taken — a count, not a
list of which. So a new step goes at the end of the list and nowhere else. A
step put in below the end is recorded as done on every file that had already
counted past that position, and never runs there: the file reads as current
and is missing what the step added. That happened once, to the columns a
sub-agent's budget is recorded in, and every reading of the record failed on
the files it happened to until a step appended at the end added the columns
wherever they were missing. The list is now held to its released order, so
inserting a step fails before it can ship.

### An older build opens a newer store

A person who rolls back after a bad release points the older shhh at a file a
newer one has already brought up to date, and it opens. Nothing refuses it:
the way out of a broken release is not blocked by the file. Within a major
version every step only adds, a new table or a new column that is empty or
has a default, and none drops, renames or retypes what an earlier release
reads or writes. So the older build works for everything it knew and ignores
what it does not, and it never rewrites the newer record. The promise holds
for the steps after the one that retired the per-server trust table; a test
walks the whole list, including a step added later, and fails with this rule
when one breaks it. A change that cannot be additive goes in a new table
beside the old one, or it waits for a major version. `shhh doctor` names a
store newer than the build as a warning, says to upgrade, and never offers to
delete it.

## Related

- [`generation.md`](generation.md) — what produces history entries
- [`configuration.md`](configuration.md) — where settings live instead
