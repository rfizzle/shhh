# The coding agent

The mode with the most delegated to it: an agent that reads the repository,
edits it, runs things, checks its own work, and can hand parts of the job to
children.

## Coding requests are carried through

A request to implement, fix, or diagnose is a request to finish the work in the
current turn. The agent investigates what the workspace says, makes the
necessary change, and verifies it; a research report, suggested patch, or plan
is not a substitute for the requested result.

An explanation, review, planning, brainstorming, or analysis-only request is a
different deliverable. The agent answers or investigates it without changing
the workspace unless the person separately asks for implementation. Having a
write-capable tool does not turn a request for an explanation into a change.

A failed call is evidence about the route just tried. The agent reads the
stated cause and changes the path, arguments, command, or approach rather than
repeating the call unchanged. It reports a blocker only when the workspace and
available tools cannot resolve it. For a bug or failing-test request, it
inspects or reproduces the failure early where practical, then runs the
narrowest relevant check after the change before the required quality gate.

## A turn ends with what changed

The question after an agent stops is never "what did it say". Every turn
closes on what it did, what changed on disk, and whether the checks still
pass.

Every turn can be put back, from records the session kept rather than from
git, so a turn is undoable whether or not the repository is clean. Putting one
back asks first, states what it would restore and what it would delete, and
leaves alone anything that has changed since — overwriting that takes a
deliberate second answer. The undo is itself recorded as a change, so it can
be reviewed and undone in turn.

A file the turn deleted comes back with the permissions it had — whether the
session deleted it or a writer's patch did — so a script the agent removed is
executable again without anyone reaching for chmod. A file that is still there
keeps the permissions it has now: an undo puts content back and does not touch
access somebody set since.

A change of permissions and nothing else is still a change, so a writer's patch
that made a script executable and moved not a byte is a turn with something in
it. There are no lines to count for one, so the turn's row and its review state
the two modes where they would state the counts — a patch that changed the
lines as well states them beside its counts — and taking the turn back puts the
old mode back. A mode somebody changed by hand since counts as drift the
same way edited content does, and is left alone without a deliberate second
answer.

The session's own account of what it has changed says it too. A file the
session changed the permissions of and nothing else is on the list of what it
has touched, with the two modes where the row would put the lines it counted,
and opening that file shows the same thing rather than answering that the file
has not been changed. Leaving it off the list was the older reading: it kept
the list from claiming a file had changed by nothing, at the price of the one
thing that had.

A person's own change is on the row too. `/edit <path>` in `shhh code` opens
a file in a pane over the feed ([the editor pane](../interface/surfaces.md#the-editor-pane)),
and its save goes through the same write the agent's edits take, into the same
record: the turn that is open, or with none open the turn the next instruction
starts, counts it — `2 files changed +14 −3 · 1 changed by you` — and `/undo`
puts it back like any other. It is not the session's own edit as far as the
tree reading is concerned, so the boundary after it names the file to the
model the way it names a change made in an editor beside the session, and the
model's next overwrite of a file it read before the save is refused as stale.
The save is held to the write's own rule as well: a file that moved on disk
while the pane was open is refused rather than replaced, the buffer is kept,
and only a second save, once the person has been told, writes over it. A conversation has no such door, because it changes nothing.

## A rewind can put the files back

Going back to before a turn used to mean the conversation and nothing else,
and the message said so: the transcript was rewound and the files on disk were
left exactly as the abandoned turns had made them. That is a state neither the
person nor the model asked for — a conversation that never mentions the edits
in front of it — and the sentence explaining it was the product describing a
gap rather than filling one.

So a rewind asks which of the two is meant: the conversation, the files, or
both. A rewind to a turn returns to where that turn ended — the turns after it
are the ones taken back, and turn 0 is the start of the session — so the
number a person picks is the turn they keep, not the first one they lose. The
conversation half is what it always was, tail and all, kept as a branch. The
file half is every turn after the chosen one, folded into one net change per
file — where the run of turns found each file, and where it left it — and put
back through the same question an undo asks: what it would restore, what it
would delete, and which files have changed since and are
therefore left alone unless a deliberate second answer says otherwise. Putting
them back is itself a change, recorded like any other, so a rewind's restore
can be reviewed and undone in turn.

**What a command changed is recorded, not restorable, and the card says
so.** The session records what the file tools wrote, both sides of every
edit. A shell command that moved, generated or deleted something wrote
nothing through them, so the session reads the tree either side of each
command the model runs and records what the command made dirty — which is
what lets it be staged as the session's work — but nothing read what those
files held before, so there is nothing to put back. A restore that quietly
missed half of a turn's work would be worse than one that never offered, so
the undo's confirm names those files, and the rewind's row that would write
files counts them, before either is chosen; the turn's close says
`not restorable` beside their count. A file a command changed that was
already dirty when it started is not recorded at all.

**Where the tree is too large to read, the message says so rather than
guessing.** The line reporting whether the working tree still matches the
checkpoint is read off the same digest a quality verdict is pinned to, and
that digest covers the content of the changed files only up to a bound. Past
it — more dirty paths, or more changed bytes, than it will read — it stands
for their names and not for what is in them, so two readings can come out
identical over files that differ, which is what happens when a run of edits
stays inside files that were already dirty. The message then names the bound
and says the comparison could not be made, in place of the sentence claiming
nothing has changed. It is a warning and not a refusal: the restore is still
offered, because what it puts back comes from the session's own records rather
than from that reading.

A conversation opened again from an earlier sitting can still take its turns
back: the records are kept with the conversation rather than in the process
that made them, so closing the terminal is no longer the same act as
accepting every edit the session made. They are kept
for as long as the conversation is — the same window, and the same default of
keeping everything until one is set — and the size of what one sitting can
hold in memory is no longer what decides whether a turn can be taken back. A
conversation restored from a saved transcript is the one exception on the file
half: its messages say where each turn began and not what it was numbered, so
the offer there is the conversation alone rather than a guess at whose edits to
put back.

## Several places in one file are one call

Changing three places in one file used to be three calls: three rounds, three
diffs, and in manual mode three cards for something the person had already
decided once. The edit tool takes a list of replacements, so one file's worth
of changes arrives as one decision.

The list describes places, not steps. Every quoted snippet is matched against
the file as it was read rather than against the result of the replacement
before it, so the order the model listed them in cannot change the file that
comes out. That is what makes a batch worth trusting — and it is also why two
edits that would claim the same text are refused instead of resolved: there is
no order to resolve them by, so the refusal names both and the model splits
them or combines them into one.

Nothing is written unless every replacement applies. A single quote that does
not match refuses the whole call and leaves the file exactly as it was,
because a file changed halfway is worse than a file not changed at all:
nothing on screen says which half.

A quote that matched nothing is told what it nearly matched. The commonest
miss is an indent — text taken from a search result, a diff or a wrapped paste
carries whitespace the file does not have — and it is the one miss that cannot
be seen, because the quote and the line are identical on screen. So a failed
match looks for the single place in the file that differs from the quote in
leading and trailing whitespace alone, and names that line with the text as
the file writes it. It is never applied: whitespace is meaningful in some
languages, and this is a guess about intent, which is the model's to confirm
by re-quoting the line it has just been shown. Unnamed, the same miss costs a
re-read of a file the model already has.

The preview and the write run the same check, so a card never offers a change
the write would go on to refuse. And the staleness rule is unchanged, covering
the call rather than each element of it — it is one question about the file,
and every edit in the call was matched against that one answer.

Different changes to different files are different calls. What is batched is
one file's several places, which is the shape most changes actually have; a
list of files each with its own changes would be one decision covering changes
a person would want to answer separately. The one list of files the editor
takes is a single replacement applied to each — the shape of a rename — which
is one decision however many files it reaches (see below).

## Adding to the end of a file needs no read

Adding an entry to a log, a changelog or a backlog used to mean quoting the
file's last line, which meant reading a file that can run to thousands of
lines to find it. A model that would rather not pays for that with the shell
instead — `cat >> file <<EOF` — and a command is the heaviest thing a session
can ask for: a card, or a classifier round and a refusal when the classifier
says no, to do something an edit does with a diff. So the edit tool has a third
form beside the single replacement and the list: text to add at the end.

An append quotes nothing, and that is why it needs no read. Every rule the
other two forms answer to is about a quote — that it matches, that it matches
once, that the file it was taken from has not moved since — and the end of a
file is somewhere the model can name without having seen anything. For the
same reason a file that has changed since it was read is not refused: the end
of the file is the end of whatever it says now, and the files that are
appended to are exactly the ones something else keeps writing to.

It is not a read either. A file the model had never read is still unread
afterwards, so a full overwrite of it is still refused; a file it had read
just before is still known afterwards, since the model knows what it added,
and its next edit is not refused over its own line. A reading that was
already out of date stays out of date — the append vouches for nothing
somebody else wrote.

The text starts on a line of its own. The model has not seen whether the
file ends in a newline, and an entry run onto the end of the last one is a
mistake nothing on its side would show it, so one is put in front of the text
when the file lacks it.

Everything else is an edit's. It is the same write tier, the same card — a
diff whose added lines sit at the end of the file — and the same undo. It is
refused beside a replacement, because whether it would land after the
replacements or before them is a choice nobody made; the other change is a
second call. There is no form for inserting at a line number: a position
inside a file is an anchor, and quoting the anchor is what a replacement
already does.

## A long call is counted while it is written

A round that rewrites two hundred lines spends most of itself writing the call
that does it, and until the call is finished there is nothing to put on a row:
no target, no outcome, no duration. The transcript's last act is whatever the
model said before it started, and the longer the file, the longer the screen
sits on it. Nothing is wrong, and the interface has no way to say so.

So the round counts what it is writing. The arguments stream in as fragments,
and one row says how many bytes of them have arrived, growing while they do.
It is drawn as the model's own work, like the reasoning above it — this row
read nothing, wrote nothing and ran nothing yet — and it sits under whatever
the round has said so far, which is where a reader watching a turn is looking.

It is a reading of the round in flight and not a line of history. When the
calls land they take its place, saying what each one touched and what came of
it; a compose row left behind them would be a second row about one act, and
the grid gives an act one row.

**A counter, not the arguments.** What is arriving is half-written JSON with
the file's new contents escaped inside it, and putting that on screen would
be an unreadable block that reflows on every frame, in a transcript whose
whole grammar is one row per act. The bytes are the part a reader can use:
they say the thing is moving and roughly how far it has to go. The contents
arrive properly a moment later, as the diff of the change, which is where a
person reads what was written.

**It appears once it is worth appearing.** A fragment says which call it
belongs to and nothing more — the tool's name arrives with the finished call,
because that is the first moment it is true — so the row cannot say whether it
is watching a file being written or a search being spelled. What it can use is
size. Below a kilobyte the row stays off, and a kilobyte is well past every
call that reads, searches or globs: those are a path and a pattern, a couple
of hundred bytes at the outside. What passes it is a file being written or a
batch of edits being described, which are the calls long enough to be worth
watching in the first place.

## Finding things

The agent is told, in its own instructions, to batch independent calls, to
make one search answer the question, and never to repeat a call it has already
made.

That reads like padding and is not. A real session spent its entire round
budget re-running the same searches, and the instructions are what stopped it.
They are load-bearing and should not be trimmed for brevity.

The search itself is asked in the terms the question was asked in. A pattern
can be searched for as written, so `foo(` and `$1` need no escaping and a
mis-escaped one is not a refusal to spend a round on; it can be required to
be a whole word, so looking for `Add` does not return every `AddMemory`; and
the number of matches it stops at can be raised, because a cap with nothing
above it is answered by re-running the same search with a longer pattern,
which costs a round and finds the same lines. The defaults are unchanged:
these are the three narrowings a reader would otherwise do by rewriting the
regular expression, and getting one of them wrong is the round that gets
spent.

Some questions are not about lines at all. "Which IDs, keys or names exist"
was answered with `grep -oh | sort | uniq -c` — a command, so a card or a
classifier round, and in a read-only session a pipeline that is refused. The
search answers it itself: each distinct text the pattern matched, once, with
how many times and in how many files, most frequent first. The counts are
over the whole search and what is bounded is how many texts are shown, since
a count taken before the search finishes is a count of the order the files
were read in. A pattern can also span lines, which is ripgrep's `-U` and the
only way to find a signature or a call broken over several; every line the
match touches is shown as matching. Two things the shell pipeline also does
were left out: an inverted match and a choice of sort. Neither appeared in
the sessions this was drawn from, and every argument a tool takes is part of
every request that carries it.

Sizing a file up is asked of the readers too, and not of a shell. A session
that went looking with commands was, command by command, asking how big a
file was, reading its end, and listing a document's headings — `wc`, `tail`
and a grep for lines that start with `#`, the heading grep five times in one
session. Each of those is a card or a classifier round where the reader is
neither, and in a read-only session a piped one is refused. And the tools'
own words sent it there: the reader's description said to take a part of a
large file with a command. So the reader reads the end of a file, numbered
where the lines stand in it; every result that shows part of a file opens
with the whole file's line and byte count, so the size of what is being read
in part is stated where the part is; and a listing or a glob carries each
file's size, taken from the stat the walk already made, so a file is sized
before it is opened. A listing does not count lines: that is a read of every
file listed, to answer a question about one of them.

The outline answers a document's headings in every session, with or without
a language server behind it, because a heading outline needs nothing a
server knows and was the one shell read a session repeated most. It is the
headings a reader of the document sees rather than every line that starts
with a `#`: a comment inside a fenced block, an indented code block and the
front matter are not headings, and an outline that listed them would send
the next read to the wrong line. It is the outline tool rather than a tool of
its own, so the definitions every request carries do not grow, and a model
that already asks for an outline before reading a file asks the same way of
a document.

## The built-in tools come before the shell

Reading a file, searching one, finding files by name, reading structured data
and editing or adding to a file each have a built-in tool, and each of those
is cheaper than the command a model reaches for out of habit. A reader runs
without an approval in every mode. A command is a card, or in auto mode a
classifier round spent deciding whether `cat` may run, and in a read-only
session a piped one is refused. An edit is decided as the diff it makes; a
`sed -i` or a `cat >> <<EOF` is a command line somebody, or the classifier,
has to read and judge — and the one a classifier refused in the session that
asked why is what started this. So the model is steered to the tools, in the
three places it reads anything, and nothing about the permission gate moves.

**The command tool says what it is for.** Its description opens by saying a
command is for building, testing and running programs, and names the tool
for each file job with the shell idiom it replaces beside it — because the
idiom is what the model was about to type, and naming it is how the sentence
connects to the moment. It names only tools every session registers beside
the command tool: an optional tool the machine may not have is promised by
its own toolbox line where it exists, and a description that named it would
send a session without it looking. An agent granted commands and not edits
is not told to edit with a tool it does not hold.

**A shell read says so under its output.** When a command that ran was a
plain read — every program in it reads, searches or lists, by the same
reading the session record files it under — its result carries one line
naming the built-in tool that answers it without an approval. A command that
did anything else carries nothing: an in-place edit, a redirect into a file,
a pipe into an interpreter, a find that runs something on what it found, a
tail that follows a file, a read under another user's privileges, and a line
where one of the programs is a read no tool answers — a count through `sort
| uniq -c` is not a search, and a line that names a tool for half of the
work is one the model is right to ignore. The line is said once per turn for
each tool: said at every call it is a line the model learns to skip. It
follows a command that ran and never a refusal, which already told the model
the command did not happen. It is the model's alone; the row the person
reads shows the output. And it is added after the session notices a
repeated call, not before — a line on the first of two identical commands
and not the second would make them look like different results, and the
repeat would go unsaid.

What counts as a read is decided once. The record's reading of a command
line is already the one closed answer to "what was this command for", and
the line is only ever appended where that answer is a read, a search or a
listing; what this adds is which tool answers each reading program, as the
rows of one table. A reader a new tool takes over is a row there.

**The agent prompts stop teaching the shell edit.** The macOS rules used to
teach the BSD spelling of an in-place `sed`, which is how a model on a Mac
was told to edit files. The agent, writer and profile prompts no longer
carry that line. The one-shot command generator keeps it, since a command
line is its whole output and an in-place sed is a command somebody asks it
for — and so does a profile holding commands and not the edit tool, whose
commands are its only way to change a file.

A script's mode is the write's and not a command's: the write tool takes an
`executable` flag that adds the execute bits, shown on the approval card as a
mode row and in the file's recorded mode change, so `chmod +x` is not a second
command to approve. The flag only adds: leaving it out never strips a mode.

**An edit written as a command is answered with the editor, once.** A `sed -i`
or `perl -pi`, a `>` or `>>` onto a file of the workspace, and a `tee` onto
one are not run the first time they are sent. The result tells the model the
editor's spellings — one place, several places in one file in a single call,
every occurrence, text at the end, a pattern whose replacement uses what it
matched, and one replacement across a list of files — because an edit made as
a command is not recorded, cannot be undone, is not reviewable as a diff, and
has the host's regex dialect, which on a Mac is not the one the model was
taught. A
redirection to `/dev/null`, to a path outside the workspace or into the
session's scratch directory, a pipe into a program, a `sed` that only reads
and a line the reading cannot parse are not edits and run as always.

The answer is a nudge and not a wall. A closed list that fails open must
never stand between the model and an edit none of the spellings fits, so the
same line sent again — the same after trimming, for the rest of the session —
runs as it always did, its row marked `after a redirect`. A different line
that is also an edit is answered again. The reader's own `/run` and `!` are
never answered this way, and a child, which is not asked, runs every line. A
print run that says its machine is disposable is not answered this way either
([`headless.md`](headless.md#a-throwaway-machine-can-be-said-so)).
The sibling rule for a command that cannot finish is in
[containment](containment.md#a-command-that-will-not-finish-is-not-waited-on-forever).

**A replacement that depends on what matched, and one across files, are the
editor's.** The edit tool takes a pattern in place of a quote, and a list of
files in place of one. The pattern is the search tool's own dialect, matched
the same on every host — the failure it replaces is a `\w` that BSD sed
ignores without a word — and case-sensitive, with `^` and `$` at line ends;
the replacement names what each group matched, and `$$` is a literal dollar.
Two patterns are refused before anything is read: one that can match empty
text, which inserts rather than replaces, and a replacement naming a group the
pattern does not have, which the template language would quietly expand to
nothing while the card showed it as written. A pattern that matches more than
once without the every-occurrence flag is refused as a repeated quote is, and
the result lists each replacement as a before and after pair, the first
twenty and a count of the rest, so the model can see its groups landed.

A list of files is one replacement applied to each file named. Every file is
read and planned before any is written, so a refusal anywhere — a file that
moved, a pattern matching one file twice — leaves every file as it was; a file
the pattern does not match is reported and left alone, and a list where
nothing matches is refused. Each file is then written whole and recorded as
its own change, so review and undo take them one at a time, and a write that
fails part-way keeps the files already written and says which failed and
which were never reached. The approval is one card for the whole call: how
many files, each file's own hunks under its name, and the pattern and its
replacement as written, with whether it is a pattern said in words. No grant
is offered from it, since a list can span directories and a grant over one
would answer for files the card did not show under it; a standing grant
answers such an edit only where it covers every file.

The staleness rule asks one thing more of a list. A single edit's quote is its
own evidence about the one file it names; a replacement applied to a list is
evidence about none of them, and a list is where a file the model never
looked at slips in. So each file has to be one the session has read, held to
the usual rule about moving since, or one a search in this turn found the
pattern's text in — the answer the list was most likely built from, and
recent enough to describe the file being changed. A search from an earlier
turn is not enough: the tree has had a whole turn to move. A file admitted on
a search alone is recorded afterwards as read in part, so a later overwrite of
it still asks for a whole read. A glob is not taken. Its expansion is decided
when the call runs rather than when the card is read, so a file that appears
in between would be changed on an answer given about a list that did not hold
it; the search and file-finding tools produce the list, and the list is what
the person sees.

**A shell read is not allowed because of any of this.** The gate reads a
command line as a command line whatever it contains; auto mode does not wave
a `cat` through because a reader could have answered it. The tools and the
steering remove the need, and the permission rules stay the ones every
command is held to.

## A call the session has already made is answered by saying so

The instruction is one half. The other is that the session watches what it
runs: a call whose tool, arguments and result are exactly those of a call
inside the last two dozen comes back with a line at the top of the result
saying how many times it has now run and that nothing about it has changed.
The result itself is left standing, because it is still the answer — what has
changed is that asking again cannot be the way forward.

The whole interaction is the signature, and that is what makes it safe to
apply to a tool without knowing anything about it. Running the tests twice is
two different interactions the moment the output differs, and one interaction
only when nothing has moved — which is exactly when running them again buys
nothing.

There is one thing that is not a call to a machine, and it is the one
exception: a question put to a person ([below](#the-model-can-ask)). What came
back is exactly what two askings of one question are allowed to disagree
about, so the answer is left out of its signature and the question itself is
the whole of it.

**It watches the calls that have to be answered for as well as the ones that
run on their own**, and those are where a session circles hardest: the failing
command run for the fifth time, the edit issued again after it was declined, a
call that fails the same way every time it is made. A refusal that stands is a
result like any other, so the second identical one says so — which is why the
prompt no longer asks the model to respect a decline. A rule the harness
enforces is a rule the prompt can stop spending words on.

## Many questions about one place are a sweep

The identical call is the tail of that failure, not its body. A session going
in a circle over one directory rarely sends the same search twice; it sends
forty different patterns at the same package, each a perfectly reasonable
question, and the arguments and the output differ every time. Nothing about
any one of those calls is wrong, which is why nothing that looks at one call
can catch it.

So a second signal counts the shape rather than the call. **Many calls of one
kind over one place, with nothing written between them, is a sweep**, and the
session is told about it the way it is told about a repeat: a line at the head
of the result, naming what has been swept, how much of the run's recent work
that has been, and that none of it has changed anything. That last part is the
half that makes it act. A session that believes each of its searches is a new
question answers "you are repeating yourself" by searching again; it cannot
answer "twelve searches of this directory and nothing written" the same way.

**The pattern is deliberately no part of the shape, and the place is.** The
pattern varying while the ground does not is the failure itself, so a signal
keyed on the pattern would be the identical call again under another name. The
tool is part of it, because searching a package and then listing its files are
two different questions being asked, and one tool over one place with the
pattern changing is the shape that was actually observed.

**A write ends a sweep and starts the count again.** A run that has changed
something is acting on what it found, whatever it read to get there, and the
threshold sits above half the length of the failure it is for so that a long
investigation with a change in the middle of it is never told it is circling
on the strength of the reading it did before the change. The negative case is
as much the point as the positive one: a narrowing sweep — a broad pattern, a
narrower one, then the file they pointed at — is three or four calls, and a
thorough survey of an unfamiliar package is six or seven. Neither is circling
and neither is told it is.

**The reading is given the sweep as a fact.** A search's row leads with its
pattern, so twelve searches of one directory arrive at a reading as twelve
legible and genuinely different questions — and working out that they were all
put to one place and that none of them came to anything is exactly the
judgement a reading was getting wrong. It is told instead, in the same grid as
every other row, and a run that has swept without writing is not on target.

## Six questions for the language server

Where a language server was detected and the checkout is trusted, the agent
asks it rather than guessing at a spelling
([a language server starts only in a trusted checkout](approvals-and-safety.md#a-language-server-starts-only-in-a-trusted-checkout)).
It can jump to a declaration, list every real usage, search the project's
symbol index by name, outline a file, read a symbol's type and documentation
without opening the file it is declared in, and ask what is currently wrong
with a file or with everything it has checked.

Symbol search, the outline and hover are the ones that change how a session
looks for things. A pattern has to anticipate how a declaration was written —
the receiver, the keyword, the spacing — and one that guesses wrong returns
either nothing or every mention of the word. The index has the answer exactly
and is asked by name. And a nine-hundred-line file read to learn its shape
costs most of what the reduction exists to save, where the same file as an
outline is a screen and usually settles which part to read. A Markdown
document is outlined by its headings whether a server was detected or not;
the server is asked only for the files it covers.

A question is addressed by file, line and the text on it, and the position
that resolves to decides the whole answer — which the model never sees, only
the answer. So the three ways of resolving it wrongly are refusals that name
what to send instead, rather than a best guess: text that occurs on the line
only inside a longer name is refused naming the name the line actually writes,
because a confident answer about a symbol nobody asked about is worse than no
answer; text that occurs more than once on the line is refused with every
column it stands at, because two spellings of one name on a line can be two
symbols with different declarations; and a
file that has moved since the model read it is refused with the same sentence
an edit built on a stale read is refused with, since a line number taken from
a read the file has changed under is a coordinate in a file that no longer
exists.

Every server answers definition and references; support for symbol search,
outlines and hover is uneven, so each of those is asked only of a server that
advertised it. One that indexes a file but not the workspace refuses that
question by name and answers the rest. This is the difference between an
answer and a wait: a request a server never advertised is answered by nothing
at all, and a call that ends at its timeout reads to the model as a broken
tool rather than as a no. Diagnostics need no such gate, because they are not
asked for on the wire at all — the server publishes them when it has them.

What comes back is plain text, bounded like every other result with the
truncation said out loud, and a hover's markdown flattened rather than passed
through with its fences — markup the model did not write is markup it can
mistake for its own.

### Diagnostics that arrive late still arrive

An applied edit waits a few seconds for the server to re-check the file and
carries what it says back with the result, so the model reads its own mistake
in the round that made it. A server that has just started rarely answers that
fast. The first load of a large module is tens of seconds, and it falls
exactly on the opening edits of a session — the ones with the most left to go
wrong, and the ones a check is least likely to have reached.

So the wait is a deadline for that result, not for the question. When it
passes, the question stays open, and the answer — whenever it lands — rides in
front of the next tool result the model reads, as a short bracketed block
naming the file and tallying what was found. There is no other message going
its way: the round that made the edit is over, and a server publishing on its
own schedule has nobody to publish to. The wait itself is unchanged, and a
machine with no server for the file says nothing at all, which is the shape of
every language-server feature here — present when the machine has it, silent
when it does not.

Silence is not one of the verdicts. From where the model sits, a clean check,
a check that has not finished and a file nothing covers are the same empty
result, so an edit that comes back with nothing is either taken for a clean
bill — wrong exactly on the opening rounds, when the server is still loading —
or answered with a diagnostics call after every edit to find out which it was.
So a check that found nothing says so in one line, naming the server that
looked; a wait that ran out says the file has not been checked yet and names
the call that will say. Nothing at all is left to mean the one thing it can
only mean: there is nobody to ask.

One open question per file. A file edited again replaces its own, because
diagnostics for the file as it was are not a report on the file as it is, and
two blocks about the same lines is how a reader learns to skim past both. An
answer that turns out to be a clean file is dropped rather than announced: the
block exists to say what is wrong, and a paragraph reporting that an edit two
rounds ago was fine is what gets the useful ones skipped.

The set can also be asked for outright — one file, or every file the session
has had checked. That is the question the model has when it wants to know
whether what it has been doing still compiles, and it is the same answer, so
it is one tool rather than a habit of making a trivial edit to provoke a
re-check. Asked about a file whose check has not come back, it says so rather
than repeating what the last finished check found: problems found in the file
as it was are worth reading whenever they were found, but nothing found in the
file as it was, handed over as nothing found now, is the same false clean bill
coming through a second door.

## Where a map would sit

A map of the repository — every file with its top-level symbols, ranked by
how often the rest of the tree names them — would sit exactly here: after
the instruction files in the prompt prefix, before the first search, as the
answer to "which file" that search and the language server can only answer
once they have been asked something.

It is not built, and the reason is a measurement rather than a preference.
The record counts what each session spends on reads, searches, globs and the
language server before it first changes a file, and sessions here reach that
first change in a handful of calls. A map is tokens on every turn of every
session, cached with the prefix and paid for again after every compaction;
against a few calls of searching it buys nothing, and it would be a second
description of the tree to keep true beside the tree itself.

That is a number and not a verdict, and it can move. `shhh observe` prints
it — the middle session's count, and the share of sessions that got as far
as a write — so the case for a map is a reading anyone can take rather than
an argument anyone has to win. What would make it worth building is that
count climbing — sessions reading a dozen files before they can change one;
what will not is a preference for having one.

An embedding index is refused outright and separately, on grounds that no
measurement changes: it is a persistent store that goes stale the moment the
next edit lands, and a read that needs the network.

## The readers refuse before they spend

A reader that cannot help is cheapest when it says so in a line.

Asking to read a file says nothing about what the file is, and the two ways
that goes wrong both cost the whole window. A path that lands on a database,
an archive or a compiled binary returns a screenful of mojibake, priced as
text and worth nothing. A path that lands on a large log returns the first
part of it and an invitation to page through the rest, which is a plan for
spending the rest of the turn.

So the reader looks before it reads. A file past the size ceiling is not
returned, and the answer says that a narrower line range will not help —
otherwise the next call is the same call, scoped smaller. What it says
instead is what the file is: its size, its line count and, for a Markdown
file, its headings with their lines, taken in one pass that holds a line at
a time. A bare refusal was answered with `wc` and a heading grep, which is
the same pass run as a command. The end of such a file is the one part still
returned, because reading it costs a seek rather than the file: what a large
log ended with was the last thing `tail` was being run for. The lines are
read back from the end until there are enough of them or a result is full,
and numbered from the line count that same pass takes. A file whose opening bytes are not text comes back as one line
saying what it is: a type, a size, and nothing else. Naming the type is the
part that matters, because "this is a PNG" tells the model to stop reaching
for this tool, where "not text" invites another attempt.

An image is the case where the answer is not text but the file is still worth
seeing, so it rides back on the result as a picture wherever the model can
take one. Where it cannot, the line stands on its own — the same answer, one
sentence shorter.

## shhh's own files are not the model's to read

Containment hides shhh's own state from a command it contains. The readers
are not commands: `read_file`, `search`, `glob`, `list_directory`, `query`,
`sqlite`, the outline and the structural `sd` preview run inside shhh, as the
person, and open whatever path they are given. With containment off, or on a
path the mask never covered, that was every file in the data directory: the
session store, the sandbox records and the ChatGPT sign-in record, whose
refresh token the session would then have read into its transcript. The
config file is the same kind of file, because it can hold an API key, a
search key and the environment and headers of an MCP server.

So the readers refuse those files themselves, whatever the containment
setting: everything under the data directory, and each config file by name.
The config directory is not refused whole, because the skills and agent
profiles in it are read by the model on purpose. A path is judged by where it
resolves to: symlinks and `..` are followed first, a file that does not exist
yet is judged by the directory it would land in, and each file is compared
with the guarded ones by identity as well as by name, so a link in the
workspace, a hard link to the session store, a path spelled with a different
case on a case-insensitive disk, and a name changed between the check and the
open all answer as the file does. The identity is checked again on the file
actually opened. A path that cannot be resolved for any reason but being
absent is refused, not read.

One directory under the data directory is the session's own and is read:
the scratch directory containment gives this process's commands as their
temporary directory where the mechanism cannot give them a filesystem of
their own ([`containment.md`](containment.md#the-temporary-directory-is-the-sessions-own)).
What a command put there is the command's own output, and refusing it sent
a session to invent a worse place for its scratch. The exemption is exactly
that directory, matched by where a path resolves to once its links are
followed, and only after containment has made it: with containment off, or
before the first contained command, nothing is exempt. It lifts only the
rule about the data directory. A link in the scratch to the sign-in record
resolves to the record and is refused; the named files are refused by
identity before the directory is asked about; a hard link in the scratch to
any other file is a file with two names and is refused by its link count;
another session's scratch, the directory that holds them all and the deny
mask are refused as before. The tools that change a file take the same
answer, so a file the model writes there is one its commands can read.

The tools that change a file refuse the same paths. An edit answers a near
miss with the file's own text, and a write over the sign-in or sandbox record
would rewrite shhh's state behind one approval card, so neither is offered the
file at all. A command that names one of them — `sqlite3` on the session
store, a copy of the sign-in record — is refused by the same check and with
the same sentence, in every mode and under every flag; a path the command only
computes is not seen
([`approvals-and-safety.md`](approvals-and-safety.md#a-command-that-names-a-protected-path-is-refused)).

A search over a parent is a different question from a request for the file.
`search`, `glob`, `list_directory` and a `query` glob walk past these files
and say nothing of them, so a search over a whole home directory is answered
as if shhh's files were not there, rather than refused for holding them. A
glob whose own starting directory is the data directory is refused. The
person's own `/` commands are not readers of this kind and are unaffected.

The model is told: "<path> is under shhh's own data directory, which holds
sign-in tokens and records and is never shown to the model, so nothing under
it can be read. If the task needs a file from there, ask the person". The
reason is here and not in the sentence: a model told why a file is
withheld looks for another way to it, and the sentence names what to do
instead.

The same readers refuse the sandbox's deny mask, for the same reason and by
the same check: `~/.ssh`, `~/.aws`, `~/.config/gh`, `~/.netrc`, `~/.gnupg`,
`~/.password-store`, `~/.secrets` and whatever the person added in
`sandbox.deny_extra`. They are one list with the sandbox's, so a path hidden
from a contained command is not readable in-process either, in any mode. The
model is told, in this one case, "<path> is under the deny mask, which holds
credentials and keys (~/.ssh, ~/.aws, ~/.config/gh, ~/.netrc, ~/.gnupg and the
person's own additions) and is never shown to the model, so nothing under it
can be read. If the task needs a file from there, ask the person to read it
themselves". The grantable credential stores are not in it, and a path outside
the mask is read as it always was. The tools that change a file make the same
check, because an edit's preview and a near miss answer with the file's own
text or a count of its matches: an edit or a write into the mask is refused
before anything of the file is read. The reason is in [`containment.md`](containment.md#the-readers-honour-the-deny-mask).

The shell is the other way to the same file, and a path check cannot close
it, because a command can read anything. What closes it is the scrub: see
[`chatgpt-plan.md`](chatgpt-plan.md#what-keeps-the-tokens-from-the-model).

## A search reads no project file from the checkout

The structural search is a read, and a read must not run anything the checkout
brings. The external search program reads a project file from where it starts
and loads the compiled library that file names, before it has chosen a
language, so started in a checkout it would run that checkout's code as the
person, with no card and no containment, and the checkout trust review comes
too late because the search is offered before a checkout is trusted.

So the search starts in a fresh private directory that holds shhh's own project
file, with no rules and no languages, is told to read that file by name, and is
given the search path as an absolute path. A project file in the checkout, or
in any directory above it, is never opened. The directory is removed when the
call ends.

The other external readers load a file from the checkout too, but only
patterns and settings, never code: the file lister reads ignore files, the
line counter reads its settings file and ignore files, and the line search
reads a configuration only from a variable in the session's own environment,
which a checkout cannot set. The file search reads no configuration either:
every start of it is told to ignore the variable, because a person's relative
value would resolve inside the checkout, and a configuration can name a
program to run over each file. The language servers are the exception by nature:
a server for a language whose build runs code (build scripts, generators)
runs it in the checkout, and that is the person's choice of server, on a
surface of its own.

## What git will not look at, the agent does not offer

The file walks skip what `.gitignore` names, for the reason the completion
menus do: a build directory git refuses to see is not the answer to "where
does this live", and listing it buries the file that is.

This started as a difference between two machines. Search shells out to
ripgrep when it is installed, and ripgrep skips ignored files on its own — so
the same search over the same tree returned different answers depending on
whether ripgrep happened to be there. Every walk asks one matcher now, so
finding a file, listing a directory and searching a tree all agree about which
files exist.

A directory named directly is still listed. Ignoring is about what a walk
offers unasked; a path the caller typed is one they have already decided to
look at.

Being hidden is not the same question, and the answer to it is yes. A
project's continuous integration, its linter configuration and its own
written guidance all live in files that start with a dot, and they are
tracked files a reader is expected to find. This was the same
machine-dependent split: ripgrep skips a dotfile unless told not to, so
searching for the linter's configuration returned nothing wherever ripgrep
was installed and returned the file everywhere else. A model told "No matches
found" does not conclude that the search was wrong. It concludes the file
does not exist, and writes a new one.

## The model can ask

Most of what the model needs from the reader is in the request, the tree and
the documents the checkout wrote down. What is left is the choice it cannot
make for them: which of three approaches, whether a change should reach a
second package, what the list it built left out. It had one way to put that
choice — stop, write the options into its answer, and wait for the next
message — which ends the turn, and reads back into the transcript as prose
rather than as a decision the reader took.

So a question is a tool call. The model names what it is asking, offers the
answers it can see, and the reader is shown a card. The answer comes back as
the result of the call, the turn carries on, and the transcript records the
decision as one row.

**Several answers needed before the work can start are one call.** A model
that needs three answers and asks them one at a time makes the reader wait
three turns for a decision that was one. So a call may carry up to four
questions, drawn as tabs on one card, and the reader sees the third before
answering the first, which is what lets an answer to one change the answer to
another. The answers come back in the order they were asked, each naming its
own question, so the model never has to match them up.

**A question is a decision, so it is a card; it changed nothing, so it
carries no rail.** That is the weight the interface gives it
([`../interface/principles.md`](../interface/principles.md#weight-tracks-risk)),
and what the card looks like is the interface's to say
([`../interface/surfaces.md`](../interface/surfaces.md#the-question-card)).
What is settled here is what a question may carry and what an answer is.

**The answers offered are never all the answers.** A list the model wrote is
a list the model may have got wrong, so every question can be answered with
something the list did not offer: a row for it is always there, and beside
any pick the reader may leave a note in their own words. The model may say a
note is required where a pick alone would not be enough to act on. What comes
back is the pick by its label and the note verbatim, and an empty note is an
empty note rather than a missing one, so the model never has to guess whether
a note was possible. The model may lead with one answer as its recommendation,
and may say an answer cannot be taken and why; both are words on the row, not
a colour.

**A question offers only answers the reader can actually give.** A question
that takes several picks takes at least one: "none of these" is an answer in
the reader's own words, on the row that is always there, and not an empty
selection. The model is told the same, so it never describes an answer the
card would then refuse.

**A question can be answered by talking.** Leaving the card does not answer
it. The question is held, the session says one is waiting, and the next
message the reader sends is delivered as the answer, unedited, in place of a
pick. A reader who would rather explain than choose is not made to choose
first. The model is told which kind of answer it got, from a fixed set: a
pick on the card, typed text, skipped, nobody to ask.

**A question is the model's to ask and the reader's to pay for.** The tool's
own description says when one is worth stopping for — only where the answers
would lead to materially different work — and what to do everywhere else:
state the assumption you would have asked about and carry on. That belongs to
the tool rather than to a prompt block because it is read at the moment of the
call. A model that asks instead of reading is doing to the reader what a sweep
does to a round budget.

**A turn has a small number of questions, and the number is a count rather
than a rate.** One turn runs for four minutes or for forty, and what the
reader feels is how often one instruction of theirs stopped to interrupt them,
which is a fact about the piece of work. The allowance is spent by the asking
and not by the answering: a question that reached the screen cost the
interruption whatever the reader then did with it — picked an answer, or set
it down for their next message to answer — so a question they have not got
round to does not buy another one. One past the count is answered *skipped*
without being drawn at all, which is the only thing that answer now means, and
the run is told why, so a model that has run out of questions states its
assumption and carries on instead of asking again. The row on the reader's
screen names the budget rather than a decision they did not make. The count is
the turn's, and it starts over when a turn opens rather than when one closes —
a question still outstanding when the next instruction arrives belongs to the
turn that asked it.

**A question asked twice is a repeat**, and it is the one interaction whose
signature leaves the result out
([above](#a-call-the-session-has-already-made-is-answered-by-saying-so)). The
person may answer differently the second time — that is what makes it a
question rather than a lookup — so a signature that included the answer would
be one that could never see the same question asked twice. Only the question's
own words are in it, so a re-ask with the options reworded is caught too. What
the model is told arrives in the answer itself rather than as a line in front
of it, because that result is the JSON the answer is read out of; what it says
is the opposite of the other notices — not *this will not change*, but *you
already have the answer*.

### Nobody to ask

Where there is no reader there is no question. A scripted run, a child agent
and a served session told nobody is attached are not offered the tool at all,
on the rule the unattended run already holds: a tool the run can only be
refused is worse than one it never saw
([`headless.md`](headless.md#everything-the-session-has-unless-somebody-has-to-answer)).
Nothing answers in the reader's place there: not a flag, and not the
classifier, which judges whether a call is the work that was asked for and
has no standing on which of two designs the person prefers. That is the
commitment the approval path makes — it never silently guesses yes
([`approvals-and-safety.md`](approvals-and-safety.md#the-classifier-fails-closed))
— applied one step earlier, where the question would have been asked.

The answer *nobody to ask* is for the one case where somebody was there and
left: a served session whose client started the turn, was shown the question,
and disconnected before answering it. The call comes back with that answer
and the instruction to state the assumption the question was about and carry
on, so a turn is never left waiting on a decision that is not coming.

A child never asks. A fan-out exists for work that does not need the reader,
and a child that could stop it for a question would be a fan-out that needs
watching. What a child would have asked goes into its report as the
assumption it made
([`subagents.md`](subagents.md#a-child-answers-to-the-session)).

## A long turn is asked what it has got

A turn has no way to notice it is finished. From inside one, every round looks
like progress — one more file, one more pattern — and the signal that enough
is known is a judgement, not a tool result. Nothing in the loop ever asks for
it.

What that looked like in practice was a hundred and fifty rounds of reading
and searching that ended only when the person watching asked whether the agent
had enough yet. It said yes and started work. The question was the entire
intervention: it already had what it needed and had never been prompted to say
so.

So the turn asks itself, on an interval well short of the cap. The wording
asks about the work rather than announcing a budget, because a turn told it is
running out apologises and stops, where one asked what is left says so and
carries on — and it is given somewhere to go other than more reading, which is
what a turn that is quietly already done needs.

The person is not the check-in mechanism. They were doing that job by hand,
and only when they happened to be looking.

## Public progress during a long turn

A check-in asks the model to reconsider its work. Public progress does not: it
makes an extended silent investigation legible to the person following it. The
coding prompt therefore asks for a short status before an extended
investigation, after a material finding or plan change, and before a long edit
or test phase. It names only the objective, evidence and next action; it never
asks for private reasoning or a narration of every call. Where the task will
take several steps, the list of them is kept with a tool of its own
([its own working steps](#the-session-keeps-its-own-working-steps)).

The session has a second backstop for models that make only tool calls. After
twelve calls or ninety seconds without assistant prose, it inserts a bounded
machine instruction at the next safe round boundary. The instruction cannot
arrive while a tool batch is owed results, while a command runs, or behind a
surface that owns the screen. It requests ordinary assistant prose, so nothing
about the tool-call protocol changes and the status arrives where the model's
prose already arrives. What the transcript then does with it — the rung it is
drawn at and the bound it is folded to — is a presentation decision and not a
second protocol ([`the progress
checkpoint`](../interface/surfaces.md#the-progress-checkpoint)).

The public text is not stored in the content-free observation record and is
never confused with provider reasoning. A headless text run keeps stdout for
its final answer; JSONL emits the status as a distinct `progress` event, while
the record carries only that the checkpoint occurred.

## The session keeps its own working steps

A status note says where the work is; it does not say how far. For a task of
several steps the agent therefore keeps the steps themselves, with the steps
tool: the list of what it means to do, in order, and which are done. The rail
draws it as `2 of 4 · <the step it is on>`. A short task needs none, and a
session with no list draws nothing, never zero of zero.

**A call names the whole list, every time.** Marking a step done, taking a
mark back, rewording a step, adding one, dropping one and reordering them are
all the same call, and what the call leaves is exactly the list it named — no
numbering the agent has to predict, no revision that silently keeps something
it meant to drop. The result is the list as it now stands, numbered as it is
drawn, and a call that cannot be drawn (too long, a step with no title) is
refused in words and changes nothing. That answer is the whole reason it is a
tool: the list used to be a line format read out of the agent's prose — a
numbered list, a `progress: <n>` line, a revision under `steps:` — and the
agent never saw what the reader had made of it. A revision renumbered its steps
out from under the marks that followed, a list over the limit was ignored
without a word, and once a compaction or a resume took away the messages the
list was written in, the agent had no way to know it still had one. A result
is the feedback the format could not give, and a call per update costs no round
of its own, since it rides in the round beside the work it counts.

It is the tool a child's lane is counted by
([how far along is three numbers](subagents.md#how-far-along-is-three-numbers-not-one)),
answered on each agent's own list, so a step is the same thing on the rail and
on a lane. The call leaves no row in the transcript: the STEPS block is where
the list is drawn, and a row per revision would be bookkeeping between the rows
of the work it counts. A refused call keeps its row, because its error is
something to read. The model is told when to reach for it by its definition and
its toolbox line, which exist only in a session that registered it — a coding
session somebody watches. A conversation keeps no list, and a `-p` run or a
served session has no rail to draw one on.

It is not a backlog item and not an approved plan. It belongs to the session —
each child keeps its own, and nothing is shared between them — and it never
touches the plan record, its steps or its approval: while an approved plan is
being executed, the plan is the checklist and the session keeps no second one.
Every step marked is the agent saying so, not the task being done; only the
turn's own ending and its checks say that.

**A list that lags the work looks exactly as trustworthy as one that does
not.** An agent that sets seven steps, marks two, and then builds the other
five without calling again leaves the rail reading `2 of 7` for as long as
nobody asks — and the person watching has no way to tell a list being kept
from one that was abandoned twenty-five rounds ago. Two things answer that,
and neither touches the list. The session's routine check-in, the moment the
agent is already being asked to take stock, puts the list back in front of
it — every step with its mark, and how many tool rounds ago it was last sent
— and asks whether it still holds and for it again with what is done marked.
Shown its own marks beside their age the agent can see the gap; told a count,
it would only confirm the count. And once a list has stood twenty rounds
unchanged, the STEPS block, the steps screen and the close of a turn that
ends with steps still open say how long (`unchanged 25 rounds`), so the count
stops looking authoritative when it is not. Twenty is half the check-in's
interval: the person sees a list go quiet before the agent is next asked
about it, and a list being worked through, which moves every few rounds,
never shows an age. The age is counted by the session across turns, since a
list that lagged the last turn and lags this one has lagged both; any call
that sets the list starts it over, even one that names the same list, because
that is the agent saying it holds. It is not saved: a reopened list counts
from the opening. Nothing infers a step finished from a file the agent wrote
— what is done stays the agent's word, and the session only asks for it. A
child is asked the same way about its own list, without the age.

It is saved with the conversation beside the compaction summary and comes
back when the conversation is opened again, so a resumed session shows the
steps it was on. **The list lives outside the conversation, so wherever the
conversation is rebuilt it is put back in front of the model:** under the
summary a compaction leaves, and in the reading a resumed conversation opens
on. Neither copy is saved as something anybody said. A new session starts with
none, and a rewind drops it with the turns it cut, since what it marked may be
work the rewind took back.

## Two failures, two interruptions

A turn can fail by going somewhere it was not asked to go, and it can fail by
arriving and not noticing. These are not the same failure, and one question
does not catch both.

The session summary already reads, every few rounds, whether the run still
serves the instruction it started from, and that reading is what an off-target
turn is interrupted by: it arrives with the instruction it was judged against
and the reason the reading gave, so the interruption names the departure
instead of asking in general. It fires only on a verdict of off target — an
intervention on a shrug is worse than no intervention.

The reading judges the other failure too — a run still on its instruction
that has found what it needs and is still looking — and where it says so, the
check-in arrives then instead of at its interval. The message is the
check-in's own, unchanged: there is nothing to accuse the turn of, only a
question worth asking sooner.

**The reading never becomes the only trigger.** A verdict needs a summary that
is configured, enabled and answering, and a session with none of those is
exactly a session with nothing else watching it — so a check-in that could
only fire on a reading would go missing precisely where it is the last thing
left. The clock stays underneath, unconditional, asking the generic question
and costing the round it takes. What a reading buys is timing, not the
mechanism.

Both are held to the same three rules. **They arrive at a round boundary**,
because a message may not join a conversation between an assistant's tool
calls and their results, and a round now dispatches several at once — so a
verdict that lands mid-round waits. **They do not lift the round cap.** A
person typing into a running turn is asking for it to continue, and their
message resets the counter; an automatic mechanism doing the same would
quietly postpone the checkpoint the person is there for. **They do not arrive
together** — a steer is a check-in with better evidence, so it counts as one
and the interval restarts from it.

The steer is written to ask rather than to accuse. The judge is a cheap model
reading a digest of tool activity, not the agent's reasoning, so it can be
wrong; a confident accusation against a session that is in fact on task costs
more than the steer saves.

**The reading after an interruption starts again from it.** A steer that is
delivered and then never mentioned leaves the next reader with the evidence
that earned it, the verdict it earned written down as the summary that stood,
and a question asking for a revision of that — so it says off target a second
time, the cooldown holds the next steer a couple of intervals away, and the
status on screen goes on describing a departure that ended. The reader is told
instead what the machinery said and at which round, and asked to judge the
work since on its own evidence and say whether the session came back. It is
also asked sooner: an interruption restarts the reading clock the way the
start of a turn does, because the interval is a cost and an interruption is a
reason. One interruption buys one early reading, not a permanently shorter
interval.

Three things reach the reader about it and no more: that an interruption
happened, at which round, and the reason the earlier reading itself gave. All
three were already inside the boundary the digest draws, so telling the reader
this costs nothing a fetched page or a command's output could ever write.

A queued steer is also withdrawn rather than delivered late. A reading takes
several rounds to come back and the interruption waits for a boundary, so a
fresher reading can arrive first and find the session on target — and
delivering the earlier one then would accuse a session of a departure the
machinery itself had already stopped believing in.

**A second steer says it is the second.** The reading that earns one is taken
after the answer to the last one — an interruption pulls the next reading
forward for exactly that purpose — so a turn told twice has been read again
and read the same way, and told in the same words it has no way to know that.
The count goes into the message from the second on, and with it the one thing
the repetition establishes: answering in words did not change what the check
sees, so the next round is where the answer has to be. It offers the same two
ways out as the first, in the same order, because two readings of a digest are
still two readings of a digest and the judge is no more reliable for having
agreed with itself. A wording that replaces the built-in one is told the count
too — it may place it itself, and gets a sentence under it when it does not,
because an operator replacing the words must not have to notice that they were
replacing the escalation with them.

**What a third steer does not do is end the turn.** Ending one is a stop this
machinery does not own: the round cap hands control back to a person, a person
interrupts, and a child can be redirected by whoever gave it its task and
ended by the person at its lane.
The turn's own reader is none of those. It is a cheap model reading a digest,
it is wrong often enough that the steer above is written to ask rather than to
accuse, and a mechanism that can stop a turn on that reading is one that will
sometimes stop a run doing exactly what it was asked to do, with nobody there
to disagree. So the count escalates by leaving the turn rather than by ending
it: it reaches the parent of a child, which can redirect the child itself and
reports what it could not settle to the person who can end it.

**A verdict has an age, and past one reading interval it earns nothing.** A
reading is asked at a round, takes as long as the reader takes, and is applied
at the first moment the run can act on it, so a run of fast read-only rounds
against a slow reader can be several rounds beyond the departure by the time
the verdict arrives. Delivered then, the steer names something the next digest
no longer shows, the run compares the two and correctly answers that it is on
target, and a round and a cooldown have been spent on a question about work
that is already finished. One interval is the bound because it is the run's
own answer to how long a reading stands for: past it another reading is due,
and the case for interrupting should be made by that one instead. The bound is
the interval actually in force, so a run backing off from a failing reader —
which reads half as often — does not throw away every verdict it manages to
get. Only the interruption is withheld: the reading itself still reaches the
rail, the record and the next digest, because what it says about the work is
true whatever it costs to act on it. The record files the withheld one under
the same code as the interruptions that were delivered, since a run whose
reader is slower than its rounds otherwise reads exactly like a run that never
drifted.

**The readings are kept for the session.** The record files every reading as
a verdict code and never its words, by contract; the rail holds only the
latest, and the feed only the readings with something to say. So the run's
account of itself at each point — what the reader thought it was doing at round
6 and again at round 24, which of those accounts interrupted it, and which
interruption the person then took back — would otherwise survive nowhere. Each
reading that lands is kept with the instruction it was judged against as that
instruction stood, and with what became of any steer it earned, for as long as
the session lasts: across its turns, since a history of one turn is the rail
again, and not into the next session, whose instruction is somebody else's
target. The readings screen is where they are read
([the supporting screens](../interface/surfaces.md#the-supporting-screens)),
opened from the rail's SUMMARY heading or with `/readings`. The bound is two
hundred, the oldest going first, which only a session running for days
reaches. Nothing about it reaches the model: it is a screen over readings it
already made.

## A steer can be taken back

The judge is a cheap model reading a digest, and it is wrong often enough that
the steer above is written to ask rather than to accuse. Until the reader could
answer it, that was the whole of the defence: the message was already in the
conversation, the turn was already re-orienting around it, and the next reading
a couple of intervals later would say the same thing again.

So the notice a steer leaves carries a key, and the whole of what it costs to
disagree with the machinery is one press. The message leaves the conversation
— it was appended alone at a round boundary, with nothing paired to it, so
what stood either side of it was already adjacent — and the row says it was
withdrawn while keeping the reason the check gave, because the reader
disagreeing with a verdict is not the same as it never having been reached.

**A withdrawal silences the readings for the rest of the turn, not for a
cooldown.** It is the reader saying the check was wrong about this turn rather
than that it spoke too soon; a cooldown would deliver the same false positive
against the same instruction a few rounds later, and the reader would spend the
same key on it again. The readings themselves go on landing — the rail, the
record and the next digest all still get them, the way they do for an
interruption withheld as stale — and the next digest is no longer told about an
interruption that is not in the conversation to be answered. The clock
underneath is untouched: it is not a verdict, it is the floor beneath one, and
it is not what was withdrawn. The next instruction starts a turn nobody has
read yet, and the machinery speaks again.

**Only a steer offers it, and only while its turn runs.** The interval's own
check-in alleges nothing, and a row offering to switch off the last thing
watching an unattended turn is an offer nobody should be given; the early
check-in a sufficiency reading buys is that same message arriving sooner. And a
finished turn has already spent the round the withdrawal would have saved and
has already answered the steer, so taking the question out would leave the
answer stranded in the conversation with nothing above it — which is editing
history, not correcting a check.

## An approved plan is what a reading judges against

A turn's readings are judged against the instruction it started from, anchored
at its start so a run that has drifted cannot drag its own yardstick along. The
reader is the exception to that anchor, because the rule is about the run and
not about the person it works for: what they type into a running turn joins
what the turn is serving.

Approving a plan is that same act. The person read the steps and said these are
what they asked for — once, instead of typing them — so the steps join the
target the execution turn is read against. Without it the expensive check reads
a ten-step turn against the one line that asked for a plan, while the steps
themselves reach the digest as a checklist nobody is judged on, and the two
halves of the same question are answered from different evidence.

The plan joins as one instruction rather than one per step. The digest shares
one budget between the things the person has asked for, so that the newest is
never the part a bound drops; ten steps added a step at a time would leave the
ask that earned the plan a tenth of the room and a steer typed afterwards
another tenth, which is that bound dropping exactly what it exists to carry. A
planning response that never adopted the step shape moves nothing: the prose is
already in the conversation as the model wrote it, and quoting it back as the
instruction would put the model's own words where the person's belong.

## An approved plan is an artifact

A plan-mode turn ends on something that outlives the conversation. When the
plan is approved the session writes it down as a record: the instruction that
asked for it, the files the steps name, the steps themselves, and the handles
of any evidence the research kept. No raw tool output goes in — a record made
of what a command printed is the transcript again, and the transcript is the
thing being left behind.

Left behind, because the other thing the card offers is a fresh session that
carries it. Research is expensive in a way the plan is not: reaching a plan
costs a window full of files read, commands run and paths that turned out to
be wrong, and carrying all of that into the execution is paying for the search
twice, on every request, for the rest of the work. So the plan card offers the
same session boundary the context-pressure card does — a new conversation in
its own slot, this one saved — and the new conversation opens holding the
record and nothing else. What the model is given is what the person approved,
which is the whole of what the research was for.

The two cards offer that boundary in the same words, so they do the same
thing with it. Taking a new session from the context-pressure card after a
plan was approved carries the last approved record across exactly as the plan
card's does; a session that never approved one crosses with nothing to carry.

A record is carried once. Whichever card takes it across, the boundary leaves
it behind, as it does on `/new` and when a saved conversation is loaded over
the one on screen: a plan was approved for the work it was researched for, and
the session after the one it seeded, or a conversation that never saw it, is
not that work. A later new session starts bare unless a plan is approved
again.

The mode does not move. Every other answer on the card names the mode it
enters, because approving a plan is never an unstated mode change; carrying it
into a new session names none, so the new session is in the mode the old one
was and the person chooses how it runs from there.

A clean session is usually where the plan is meant to run, so the card also
offers the boundary and the execution as one answer: implement in a new
session, in accept-edits mode. It writes the same record, saves the
conversation being left, seeds the new one exactly as carrying does, and then
starts the execution turn there at once — the same approval the same-session
answers send, with the plan as the checklist and the steps as what the
readings judge against. It names its mode because it starts work; carrying
alone still names none, because it starts nothing. Where the response holds no
plan to write down, it says so and starts nothing, since an execution turn
over an empty session would be the model guessing what was approved. Saving
the plan's text as a file is neither required by any of this nor a way into
it.

Approving into this session is still the ordinary answer, and it is the right
one whenever the execution needs what the research saw — the file that was
read and not named in a step, the failure a command printed. The record is
what a plan is worth once that is no longer true.

## The interval is the last thing watching

The check-in fires on a clock, and how long that clock should be depends
entirely on what else is watching the turn — which is not the same on every
surface.

A session has the most: a reading every few rounds that asks sooner when it
has a reason to, a round cap that hands control back, and a person who can
ask at any moment. Its interval is the third line of defence and can afford
to be long. A sub-agent has the least: it runs uncapped, because a cap used
to be a hard stop and a child that hit one failed with its work half done; it
takes no readings unless it is asked to, because a fan-out multiplies that
cost by its width; and there is nobody in front of it. For a child left on the
defaults, the check-in is the only question it will ever be put.

So the interval is the surface's, not one number for all three, and a child's
is shorter. The failure modes are not symmetric either, which is what decides
the direction: an interval that is too short costs one round of a turn being
asked a question it can answer in a sentence, and an interval that is too long
costs the whole investigation nobody interrupted.

**So is the exit the check-in offers.** The one line the question exists for
is the one giving a turn that is quietly already done somewhere to go other
than more reading, and where that is depends on what ends the turn. A session
says so to the person in front of it. A sub-agent's final report is its whole
deliverable, and one told to say so instead says so into a transcript nobody
reads and carries on — so its check-ins point at the report, whichever of them
asked.

**It widens as a turn goes on.** Often enough early to catch a turn working on
the wrong thing, rare enough later to stay out of the way of one that is
committed and going somewhere. The widening stops after two doublings, because
a turn that survives a few check-ins should not become one that is never
questioned again — that is the same failure on a longer timescale.

## A child's other clock is its budget

The check-in fires on rounds, and a sub-agent does not die of rounds. It dies
of tokens: a budget is the whole of its life, and one making a few large calls
reaches the end of it in a handful of rounds. The child this was found on ran
out at round twenty-seven, having been asked its first and only question at
round twenty-five. The clock worked. It was measuring a quantity that had
almost nothing to do with what killed it.

So the same machinery runs on a second clock. A turn given a budget is asked
to take stock every quarter of it as well as every interval of rounds,
widening off the same count, so a turn already asked twice is not asked at the
narrow interval again by the other one. Whichever clock is due, the question
is the surface's own, and being asked once answers both.

**What the budget question adds is the writes.** Asking on spend rather than
on rounds is only worth doing because spending is not progress, and the fact
that says which it was is what the turn has changed — so the check-in names
it. A child that has spent a quarter of its attention and written nothing is
told so, and told that reading costs what changing something costs. Nothing
else it is ever asked can say that: the round check-in asks about rounds, and
the drift reading is a judgement about the child that the child never sees.

It still says nothing about the budget itself, for the reason the check-in
never does. A turn told it is running out apologises and stops.

## A reading for a run nobody is watching

The reading began as a status block, which is a thing only a session with a
person in front of it has. It interrupts a turn now, and that inverts who
needs it: the surfaces with no rail and nobody watching — a non-interactive
run, and every sub-agent — are the ones where the verdict is the only thing
that can say a run has drifted or already has what it needs. A session has a
reader who can say either by hand.

So the account of a run's activity is assembled in one place every surface can
reach, and a run that has no transcript to read it from collects the same rows
from the tool calls as they happen. The rule the session scheduler is built
around holds there too: **a summary is never the reason a run is slower.** The
request goes out in the background at a round boundary and whatever has come
back is collected at a later one, so a run that finishes first simply never
uses it.

**A run ends on a reading of how it ended.** Otherwise its last word is
whatever the interval happened to catch, which for a run that was steered and
came back is the departure rather than the return, and a reading that had not
answered yet when the work finished is paid for and read by nobody. The
closing reading is not waited for either — the answer is what the run is for,
and holding a child's report until a summariser has finished describing it
would be the reading costing the fan-out. It arrives afterwards, so a surface
that outlives the run records it and a one-shot command that has already
printed its answer and exited simply does not have it. Nothing is steered by
it: the turn it describes is over.

**A run that is on target with a red suite is not a run that has drifted.**
The reading of an unattended turn is given the checks that came back broken —
on that surface, the gate that runs when the model stops calling tools is what
knows — because a reader who cannot see them has one verdict for two
situations and only one of them is worth an interruption: work that has
drifted needs redirecting, work that is on the plan with a failing check needs
leaving alone to fix it. What the reading is told is the suite, how it came
back and which checks are not green, never a byte a check printed.

**Which surfaces take readings is the reader's, because the cost is per
agent.** A non-interactive run is one agent and takes them by default. A
fan-out is as many agents as it is wide, and six children are six more
readings every interval, so a child takes them only when asked. Neither
default is a claim about which run deserves watching — a child is exactly as
unwatched as a headless run — only about what the arithmetic does.

## The verdict is a steering signal, so the digest is a boundary

The digest carries tool names, what they were pointed at, and an outcome word
from a closed set. It has never carried tool output or file contents, and that
was a cost and privacy property when the reading only had to be rendered.

Acting on the verdict changes what the rule is for. A fetched page, a
dependency's README, a test's stdout — anything an outside party can write —
must not be able to reach the thing that writes the instruction the agent is
then steered with. The same reasoning anchors the target at the turn's start
rather than re-deriving it, so a run that has drifted cannot drag its own
yardstick along, and keeps the verdict a closed enum rather than prose, so the
policy branches on a value instead of on a sentence written by whatever it is
judging.

The digest names the session's sub-agents the same way: each by name, role,
the supervisor's state word and how many tools it has called, with a one-line
tally. It names nothing a child read, wrote, reported or was told, so a reading
can say what the session has spawned without a child's output being able to
reach the thing that steers.

The run never moves its own target, and a steer typed into the running turn is
added to what was already asked rather than replacing it — the anchor is a
rule about the run, not about the person it is working for, and a reading that
judged their correction against the instruction they have moved on from would
report them as the departure. A child's target moves the same way for the
orchestrator that wrote its task: it is not the run being judged, it is the
author of the instruction that run is judged against, and its redirect is the
same kind of thing as one typed at the child's lane.

## The round cap is a checkpoint, not a limit

Hitting the ceiling pauses for input rather than terminating. The work so far
is intact, the transcript is intact, and the way forward is offered on the row
that stopped it.

A hard limit would throw away a mostly-finished turn to enforce a number that
was a guess. Children default to uncapped, because they have nobody to ask.

## A tool stops with the turn

Stopping a turn stops whatever the turn is waiting on, and that includes a
tool that is still running. A search over a large tree, a query or a database
statement that will take most of its time limit, a page that is slow to
answer: each runs under the turn, and the stop reaches it where it is rather
than once it is done. Cancel that means "when the tool is finished" is a
stop that arrives after the work the person was trying to stop, and a turn
that has been stopped has nothing left to read the result anyway.

What the model is told about a call caught this way is that the person
stopped it — the same thing it is told about a call the stop reached before
it started — and not whatever the tool made of being cut off. A killed search
or a query past its context looks like a failure, and a failure invites the
same call again, which is the one thing a stop is not asking for. The row in
the transcript reads *stopped*, for the same reason.

The stop reaches the round as a whole, and each call in it has a stop of its
own underneath, so a surface that lets someone stop one call while the rest
of its round goes on has somewhere to reach. A write the person approved is
the exception: it is carried out whole, because a write cut halfway leaves the
files in a state nobody asked for.

The stop does not depend on the door a call came through. A call the person
approved on its card, a call a rule allowed, a call an unattended run's flags
allowed, a request to a server and a PDF being read out of a fetched page all
run under the same stop and read the same sentence when it reaches them.
Where a call was waiting on a decision or a hook in front of it, a stop that
has arrived never lets it run on an answer nobody gave.

## A turn can be held between rounds

Stopping a turn used to mean cancelling it, which made "I am about to lose
this network" and "you are doing the wrong thing" the same act with the same
cost: the work kept, the instruction gone, the question to ask again. A hold
is the other answer. The turn stops at the next round boundary, the
conversation keeps everything that round put in it, and letting it go asks
for the request the loop was about to make rather than starting a turn.

The boundary is not a compromise, it is the only place a turn can stop. A
round in flight is an open stream, and a stream nobody is reading backs up
until the provider gives up on the request — so a hold that took effect where
it was asked for would be a cancellation wearing another word. A network that
flips while a stream is still open is a different failure with an answer of
its own: the request is waited out and retried, and a reply that stopped
halfway is offered back rather than thrown away.

The hold reaches whatever the session started. A parent holding its own turn
parks every child at that child's own boundary, in its own time, and one
release lets the whole fan-out go. The loop's own seam is a hook the child
runner sets and nothing else does: a scripted run has no keyboard to ask for
a hold with, and nothing in it would ever release one.

## An unattended run runs the same loop

A run with nobody in front of it — `-p`, an eval, every sub-agent — drives the
same agent the session does, and the two used to diverge in the two places
that decide how long a turn takes.

**A round's independent reads go out together.** The agent is told it can ask
for several at once, and that advice is what stops a turn spending a round per
question. Running them one at a time made it false everywhere the session was
not watching, which is exactly where fan-out lives: four writers each reading
four files paid for sixteen waits instead of four. The bound on how many run
at once is the machine's, not the loop's, and it is the same bound on every
surface. Calls that change something are still resolved one at a time, because
each is a decision and a decision may depend on the one before it.

**A request the provider never answered is waited out.** A rate limit or an
overloaded provider is a stall, not an ending: the request never reached the
conversation, so asking again is the same question. The wait is bounded — a
few attempts, doubling, believing the provider when it names its own wait —
and the bound is across the stall, so a request that is actually answered is
what clears it. Every surface waits on the same schedule and says so in its
own way: a meter you can press out of in the session, a line on stderr in a
scripted run, a lane that says *waiting* in a fan-out. A run that has gone
quiet for a minute and one that has hung are otherwise the same thing to
watch, and each wait is on the record, so what a population of runs spent
waiting for a provider can be told apart from what it spent working.

What does **not** cross over is resuming a reply that stopped halfway. A
session can offer to keep the words already on the wire and let the model
carry on from its own last sentence, because whether half a sentence is worth
having is a judgement someone has to make. The loop cannot make one, and in an
unattended run there is nobody to ask — so it asks again from the top, which
is the honest version of the same recovery. What the broken stream had already
written is handed back with the wait rather than dropped quietly, because a
run that has already printed half a sentence has to close it off before the
answer that replaces it starts.

## The window recovers where nobody is watching

A long run fills its context window, and what happened next used to depend
entirely on whether somebody was there. A session says so out loud: the rails
change colour, a card states where the window went and offers to compact the
conversation, and you decide. A scripted run and a sub-agent have no card and
nobody to show one to, so they ran at the line until a request would not fit
and ended on it — at the worst moment there is, because everything the run had
worked out was still only in the conversation it had just lost.

The same line now has the same two answers everywhere. **Eliding old tool
output is the first one**, because it is the cheap one: what it costs is the
prompt prefix the provider was caching, and the conversation itself survives
intact. **Replacing the conversation with a summary of itself is the second**,
and it happens only where the first could not clear the line — a run whose
window is full of prose, or one already elided to the bone, has nothing left
to give and the summary is the only thing that recovers it. What survives a
compaction is the same everywhere too: the system prompt, the summary, and the
most recent turns word for word, bounded so that one enormous turn cannot be
the whole of what is kept.

**The summary is handed what the conversation no longer holds.** A summary is
prose a model wrote about its own work, and it is the worst place to keep a
fact that must not be wrong: which files the session changed. The session
already knows, from the calls that wrote them, so the paths go back under the
summary on every surface rather than being left to the summarizer's memory —
a session from its change set, a child from the files it wrote, a scripted
run and a served one from the paths their own calls wrote. Paths only, never
a file's content, so the list costs a line a file and cannot carry a secret
the file held. It is cut at a fixed length and says how many more there were
and how many in all, because a list as long as the work is a second summary
the window pays for; a session that changed nothing is handed no heading. A
path the deny mask or shhh's own data directory holds is left out, as it is
refused everywhere else. Where a surface keeps a working list of steps, that
goes under the summary too, ahead of the files. A scripted or served run keeps
none beside its conversation, so it carries the files alone.

The request for the summary and the message that carries it say the rest. The
request asks for the files changed and the files worth reading again, by path,
and any identifier needed to fetch an earlier result again, because those are
what the model cannot work out afterwards. The message opens by saying that
file contents and tool results from before this point are out of view and that
a file is read again before it is changed, because a compaction does not clear
what the session has recorded as read: an edit to a file read before it is
accepted if the file has not moved on disk, and the cost is a model
reproducing text it can no longer see.

It happens between rounds and never inside one. At a round boundary no request
is open and no tool call is waiting for its result, so the conversation can be
cut where a turn ends rather than in the middle of one — a tail that began
inside a round would open with results for calls the model can no longer see
it made, which is a request the provider refuses rather than a summary that is
merely lossy.

**The session recovers at that boundary too, and the card is not what does
it.** The card is offered when a turn ends, which is the right moment to put a
decision to somebody — and a turn of a hundred and fifty rounds that fills its
window at the thirtieth does not reach one for an hour. What that turn used to
get was the trim, alone, until there was nothing left to elide; every request
after that went out oversize until one was refused, at the worst moment there
is, because everything the turn had worked out was still only in the
conversation it was about to lose. So the same two answers run at the same
boundary in a session as in a run nobody is watching, and the card goes back
to being what it reads as: the offer made before the line is reached rather
than the thing standing between a long turn and its window.

Where the session takes that second answer, it takes it the way it takes any
request — the screen says a summary is being asked for, the round's own
request follows the summary rather than going out in front of it, and the turn
carries on under the round budget it already had. It declines to take it at
all over a screen somebody else is using: a card is up, a child's lane is
attached, something has been typed at the turn. A compaction empties the
transcript and reopens it on a summary, which is no smaller a thing to do to a
reader mid-sentence than opening a card over them.

Three things keep it from making matters worse. The request that asks for the
summary forbids the model calling a tool, because it is asking for prose from
a conversation that is nothing but tool calls and would otherwise get one
more. A summary that does not arrive is not asked for again until the window
has fallen back under the line and crossed it afresh: the request carries the
whole conversation, and asking once a round is the most expensive way there is
to keep failing. And a model whose window nothing can vouch for gets no
compaction at all — recovering against a guessed window would throw away the
work of a run that had most of its room left, which is a far worse mistake
than the one this replaced.

Where a scripted run is on a workspace that names a model for summaries, the
summary is asked of that one, since this is a bounded piece of prose about a
conversation rather than more of the work. Never of one with a smaller window
than the conversation being handed to it, though: the moment a compaction is
called for is the moment there is no room to fail. A sub-agent asks its own
model whatever the workspace says, because the single stream it was built with
is the only way out it has.

Whichever surface recovers, the event is on the record, and a trim and a
compaction are recorded apart — one costs a cached prefix, the other costs a
request and the history. A sub-agent that compacts says so on its lane, where
the parent can see it: an answer that came out of a summary of the child's own
work is a different reading from one that still had every result in front of
it.

## The session can compact while you are away

A long session left for an hour comes back to a cold cache: the next turn
writes the whole window again at the write price, where a warm one would have
read it at a tenth. A summary written a few minutes before the cache expires
turns that write into a smaller one. Say the window holds 100k and the lease is
an hour on Sonnet 4.6: the next turn costs about $0.60 as it stands, and about
$0.23 after a fold that reads the warm prefix ($0.03), writes a thousand tokens
of summary ($0.015) and then writes the 30k that remain ($0.18). The saving is
about $0.38 and the session carries on in a third of the window. If you never
come back it cost $0.045 for nothing.

**It is off, and three settings govern it.** `behavior.compact_when_idle` turns
it on, `behavior.compact_when_idle_margin_minutes` says how long before the
cache's lifetime it fires (five), and `behavior.compact_when_idle_floor_percent`
the occupancy at or under which it never does (thirty). It is off because the
fold is the price: the folded turns leave the model's view, and stay on the
transcript as folded turns, and a summary is a lossy thing to have chosen for
somebody who was not there. The `/context` figures and the receipt are how
somebody decides whether it is worth it.

**It fires only when every part of the rule holds at the moment it fires.**
When a turn closes the session schedules one wake-up for the margin before the
cache's lifetime; a later turn's close replaces it. The wake-up is not trusted:
the rule is read again, and the session folds only if the cache has been seen
to work on this endpoint and was written for the lease that was asked for; the
lifetime is known (the lease, or what was measured where the gateway does not
keep it, [`providers.md`](providers.md#the-session-measures-how-long-the-cache-lives));
the cache has been idle for that lifetime less the margin and has not yet
expired; the window is above the floor; and no turn is running, no compaction
is under way, no screen is taken and nothing was typed inside the margin. A
person typing is about to send, and the send refreshes the cache for free; a
keypress in the margin cancels that pause's fold and it is not asked again until
another turn closes. A cache already expired is left alone: the fold would be
paid in full for nothing.

The fold is an ordinary compaction asked for by the session. The summary
request is the one every compaction sends, and the model is told nothing about
why. It leaves the receipt the other compactions leave, with the reason first
([`surfaces.md`](../interface/surfaces.md#the-compaction-receipt)), and a
`pre_compact` hook sees `trigger: idle` and may refuse it
([`hooks.md`](hooks.md#a-compaction-is-a-seam)). The doctor warns when the
switch is on and the cache has not been seen to work where the model resolves
to, because there it will never fire. A margin as long as the lifetime leaves
no time to wait, so on a five-minute lease the default margin never fires.

A scripted run and a sub-agent have nobody to be away: they never wait between
rounds for a person, and their window is recovered at the round boundary above.
This is a session's alone.

## Steps are a reading of the turn, not a protocol

A forty-tool turn is unreadable as forty rows, so consecutive calls group
under titles. Where the session declared a plan, those are the plan's steps
with the plan's numbering; otherwise the prose that preceded a batch becomes
the title; where there is no structure to find, the transcript stays flat.

The grouping is a layer over what the agent already emits. Inventing a step
message on the wire would couple every provider to the interface for nothing.

## The agent knows what this machine has

Language servers, external search and edit tools, web access — each is present
only if this machine has it. So the base instructions **name no tool at all**.
The set that was actually registered is described and appended once everything
has joined.

A prompt that names a tool promises a capability the session may not have, and
a model that has been promised a tool will try to use it.

What the model knows about any tool reaches it through three channels, and
each carries a different kind of sentence. The tool's own definition — its
description and the description of each argument — is read at the moment of
the call, so it says what the tool does and *when* each argument is worth
passing; an argument described only by what it is gets passed always or
never. The toolbox line is one sentence per registered tool in the system
prompt, read before any call, and it says when that tool is the right answer
rather than the one beside it. A prompt paragraph carries what no one tool
owns: a behaviour that spans several, or a refusal the model should expect
before it meets one — and it names no tool, for the reason above.

A change to what the model can do that moves none of the three is one the
model finds out about by tripping over it. So a change of that kind says
which channel moved, and the reason a line reads the way it does is written
here, in prose, rather than in the line: the model reads the line and nothing
behind it, and a line that argues its own case is paid for in every request
it rides in.

Reading a structured file is not one of the things that depends on the
machine. It used to be: JSON was answered by one wrapped binary and YAML and
XML by another, each registered only where it was on PATH, so a session on a
machine without them read every manifest through a command or read it whole.
Those two are no longer registered, and doctor no longer looks for them; the
built-in reader below is in every session instead.

## Structured files are read in one call

A session reads structured files all the time — a manifest's version, the
jobs a workflow runs, one package out of a lockfile, a count of rows — and
every way it had of doing that cost something it should not. Reading the file
whole spends a window on three thousand lines to learn one. A command with
`jq`, `yq` or a scripting language costs an approval or a classifier round
each time, and works only where the host installed the program. A wrapper
around a binary exists only on the machines that have the binary, which is the
wrong thing for the commonest read there is to depend on.

So one reader answers a jq expression over JSON, JSON Lines, YAML, TOML, XML,
CSV and TSV, in-process and in every session, and it auto-runs like any other
read. It replaces two optional tools with one that is always there, which also
keeps the definitions every request carries from growing.

**A built-in that takes more calls, more bytes or more arguments than the
shell idiom it replaces is a tool the model walks past.** That is the rule
this reader and every reader of a file format after it is held to: name the
idioms it replaces, answer each of them in one call, with output no larger
than the idiom's. The defaults are where that is won or lost:

- **No expression answers the file's shape** — its top-level keys, their
  types, array lengths, and how many documents, lines or rows it held. That is
  the first question asked of an unfamiliar file, and answered this way it
  costs a few lines instead of the file.
- **Several files are one call**, globs included, and each file's results come
  back under its path. A question that spans every workflow in a directory is
  not a call per workflow.
- **A string comes back raw.** jq's `-r` is the flag nobody remembers until
  the quotes come back, and the round spent asking again is the cost.
- **Results are compact, one per line**, the way a pipe would have printed
  them.

**The rule is measured, not promised.** Each idiom the readers replace — a
field out of a lockfile, a workflow's job names, a TOML value, a CSV column's
distinct values, a table's row count, a zip's entry list, a line in a `.gz`
log — is written down with the output the idiom prints over one fixture, and a
test asks the built-in reader the same question in one call and fails when
the answer is larger than that output as the model would have read it, under
the status lines a command's result carries. The idiom is never run by the
test: the output is a file, so the measurement does not depend on which of
those programs this machine has. The readers' own definitions are held the
same way, because they ride every request: the two that came in may cost the
prefix no more than one tool beyond the two that went. And an eval case per
idiom asks a real session the question and counts what the case is read for —
the calls that went to the shell beside the ones that went to a built-in, the
rounds, and the bytes of every result the session read back.

The answer is bounded the way a search's is — a result count and a byte cap —
and a cut answer keeps the rest in the evidence store and names the id, so a
long answer is a read of the store rather than the same call again. A file
too large to read whole can still be queried, since taking part of a large
file is exactly what the tool is for; the formats that hold many inputs are
decoded one at a time, and the tool has a size and a time bound of its own.
The size bounds what is read and not what it becomes — an array of empty
arrays decodes to thirty times its size, a YAML alias fans one node out to
thousands, and an expression can build an array of a billion numbers from a
file of one — so what a call holds is bounded too: a document by the values
it decodes to, the call by how far it grows the heap, and an expression by
how far it grows it past the document. Each is refused in a sentence naming
the bound, before the time bound and long before the machine's memory. A
file that will not parse is named with its line and column, and an
expression that will not compile with its position in the expression, so the
next call is a fix rather than a guess.

XML is read the way `yq` reads it — attributes as `+@name`, element text as
`+content` — so an expression written against yq keeps working. CSV and TSV
rows are objects keyed by the header row, and every cell stays a string: a
column of ZIP codes or version numbers read as numbers would lose what it
said.

The expression reaches the file it was handed and nothing else. The engine is
given no environment, no module loader and no way to read a second input, so
the path the call names is the whole of what it can read — the same paths
the file reader itself can read.

A SQLite database is the same question in a different shape — an app's
data, a test fixture, shhh's own session record — and it had the same three
bad answers, with `sqlite3` in place of `jq`. So a second reader answers it,
in-process and in every session, under the same rule. The idiom it replaces
is `.tables`, then `.schema`, then a `count(*)` per table before the first
real query; called with no SQL, it answers all three at once — every table
and view with its columns and types, its indexes and its row count, and the
tables an index keeps behind a virtual table counted rather than listed. A
reading that needs four queries is four statements in one call, each result
labelled with the statement it answers. Values are bound by name or place
rather than written into the SQL, so a value that happens to be SQL stays a
value. Rows come back as the aligned table `sqlite3 -column` prints, with
the same bounds the query reader keeps: a row limit the call can raise to a
ceiling, a byte cap, the total stated when rows were cut and the rest kept
as evidence under the id the notice names. A cell is held to one line and a
bounded width, NULL is written as NULL so it is not mistaken for an empty
string, and a BLOB is shown as its size, since its bytes say nothing a
reader can use. A statement is interrupted when the call's time runs out
wherever it is — finding its first row or counting the rest — because a
recursive query can be written never to finish, and a read that auto-runs
has to come back.

What makes it a read is the engine's own read-only mode, not shhh reading the
SQL; the boundary is in
[`approvals-and-safety.md#a-closed-verb-set-is-what-makes-a-read-a-read`](approvals-and-safety.md#a-closed-verb-set-is-what-makes-a-read-a-read).
shhh's own store is readable on purpose: a read-only reader of that database
does not stand in the way of the session writing to it, and the answer on it
carries one line pointing at the dashboard, which already answers most of
what is asked of that record.

An archive or a compressed file is the same question again — a release
artifact, a fixture tarball, yesterday's rotated log — asked through
`unzip -l`, `tar tzf` and `zcat | grep`. Those are answered by the readers a
session already has rather than by a new tool, because the answer has the
shape those readers already give. Listing a `.zip`, `.jar`, `.tar`,
`.tar.gz` or `.tgz` lists it as a directory is listed: its entries with
their decompressed sizes, to the depth asked for, and a directory inside it
named as `archive.zip!/dir`. One entry is read as `archive.zip!/path/in/it`,
numbered as any file is. A single-file `.gz` is read, and searched, as the
text it decompresses to. The listing is one call and an entry is one call,
and nothing is extracted: no temporary file, no directory, no second step to
clean up.

Because the readers are base tools every session has, the model is told in
their own descriptions — one clause on the file reader for the `!/` form and
the `.gz`, one on the listing for archives listing like directories — and
there is no toolbox line: a toolbox line is how the model learns a tool the
session may or may not have, and these it always has.

The input is somebody else's file, so every reading of it is bounded before
it is spent. One call decompresses at most the read ceiling, the same bound a
plain file is read under, and a search shares that one budget across every
compressed file it reads and says which it cut. A stream that inflates past a
hundred to one — ordinary text compresses at three to fifteen — is refused as
the bomb it is, with the ratio it reached. The ratio is judged on the bytes
the inflation actually read and wrote, not only on the sizes a zip's table
declares, since the table is the archive's own word; an entry that holds
more than it declares is read no further than its declaration. A listing
returns at most the five hundred rows a directory's does, and stops reading
the archive once it has found more, so a tar with a million entries costs the
headers of the rows shown rather than every header it holds; a listing that
stops before the archive's end — at that cap, at a bound or at damage — says
which on its last line. An entry named with `..` or an
absolute path is listed exactly as written and marked, and is never joined to
a path on disk: an entry is only ever looked up by its name inside the
archive. A link inside an archive is named with its target and not followed,
and an archive inside an archive is listed and never opened. What was read
out of an archive or a `.gz` is not the file on disk, so it is not recorded
as a reading of that file: an edit to the archive is not vouched for by a
look at one of its entries.

## The agent knows where and when it is standing

The session already surveys the checkout before the first keystroke — the
language and its toolchain, whether this is a repository, which branch is
out, how many paths are already changed. That survey used to be for the
person: it drew the start screen and stopped there, while the model was told
the shell, the operating system and the working directory and left to spend
rounds asking git for the rest.

It is told now, because each of those facts changes what a good first move
is. A model that knows the ecosystem reaches for the right build command
instead of probing for one. A model that knows the branch does not have to
ask before committing, and does not assume it is on the default one.

The dirty count is the one that prevents a wrong action rather than a wasted
round. Uncommitted work present when the session opened is not the agent's,
and an agent that does not know this reads its own diff, finds changes it has
no memory of making, and starts explaining or reverting them. So the count is
given with the one thing that has to be said about it: those changes were
already there.

That rule is also enforced rather than only stated. Staging and committing are
a tool with a closed verb set, not a command line
([`approvals-and-safety.md`](approvals-and-safety.md#the-writing-half-of-git-is-a-tool-too)),
and it can stage only paths this session's own record of what it changed
holds — so the work that was in the tree when the session opened cannot be
carried into a commit even by an agent that forgot it was there.

Where there is no repository the absence is stated too, because it is the
fact that makes an edit unrecoverable.

The survey is read once, but the block built from it does not freeze. A
conversation that is rebuilt out of a stored message carries a prompt written
for a moment that has passed: a compaction keeps the prompt the session
opened on and discards everything under it, and loading a saved conversation
brings back the prompt that was stored with it, which may be days old. Either
way the model went on reasoning from the branch and the dirty count of a
minute that has since seen a pull and two branch switches. Both moments ask
git again now and keep the rest of the survey: the package walk is the
expensive question and it is also the one that does not go stale, since a
checkout does not change ecosystem while somebody is working in it.

A count taken again says so. "Already there before this session started" is a
claim about work that predates the conversation, and it stops being true once
the session has been editing for an hour — so a re-read count is dated
instead, and says the session's own edits are in it. A model told none of it
was its own would set about disowning the file it wrote ten minutes ago.

Sub-agents are handed the block too, read at the moment each one is spawned,
because a child sent to look at the tree is being sent to look at it as it is
then. A child that writes is told one thing more: it is not standing in that
directory. Its workspace is an isolated copy stood on a commit of its own, so
git in there reports a clean tree and no branch, and a child left to
reconcile that with the block goes looking for changes it will never find.

A child is also handed the session's shared notebook, so a fan-out passes on
what it learns instead of finding it four times; what an agent may put in it
and what it may never take out are in
[`subagents.md`](subagents.md#what-they-share).

The date is environment, so it sits with the shell and the working directory
in every prompt that has an environment. A model reasons from its own
training cutoff unless something tells it otherwise, and left to that it
misdates a changelog entry, assumes the newest release it knows of is still
the newest, and computes a range from the wrong year.

## The agent reads what the project already wrote down

The survey is what shhh worked out about the checkout. The instruction files
are what someone wrote for whoever works in it, and they are the more
valuable of the two: they say the things a walk cannot see, and in most
checkouts they were written before shhh ever ran there. So they are read as
they are found, whatever tool they were addressed to, rather than only the
one file shhh names itself.

A session collects them at the root and at every directory down to the one
it opened in, states them outermost first under headings naming their paths,
and caps the set in bytes with the outermost cut first. The file list, the
precedence within a directory, the order, the cap, the trust they carry and
what a session does with an `@path` line are all one question, answered in
[`configuration.md#project-context-is-opt-in-and-lives-with-the-project`](configuration.md#project-context-is-opt-in-and-lives-with-the-project).

The reading happens once, at session start, with the rest of the prompt:
re-reading them each round would spend a syscall and a cache invalidation on
an answer that is nearly always the same one. Nearly always is not always —
the agent itself edits these files, and a pull brings a different one — so the
block is not re-read and it is not left to stand unchallenged either. Where
the reading of the tree names an instruction file, it says in one sentence
that the block in the prompt is the older reading of it.

The one file every session reads is worth keeping worth reading, and the
start screen offers to assess it
([surfaces.md](../interface/surfaces.md#the-start-screen)). What a good
instruction file is, is a view and not a fact, so it is written down here as a
list a person can read and change, and the offer's prompt is built from this
list's own text — the two cannot drift, because they are one text. The
assessment asks:

<!-- BEGIN generated instruction rubric — written by `make docs` from internal/project/instruction_rubric.md; edit that, not this. -->

- whether it says how to build, test and lint the project, and whether those
  commands exist
- whether it names paths that are gone
- whether it fits the budget the session reads it under, and what the cut
  dropped
- whether it repeats what the tree already states — the file list, the module
  name — in place of what the tree cannot: conventions, invariants, gotchas
- whether it says what not to do
- what another instruction file beside it — a `CLAUDE.md` beside an
  `AGENTS.md` — says that it does not

<!-- END generated instruction rubric -->

The product's only claim is to ask the questions. The answers are the
model's reading, reported and acted on by nobody until the person decides to.

## The tree can move under a session

The survey is taken once, and a session that is alone in its checkout can
reason from it for as long as it runs. Sessions are not alone. A second one
is open on the same tree, an editor is beside it, a pull lands in the next
terminal — and the branch switches, HEAD moves, a path the model has never
read is rewritten, with nothing in the transcript to say so until an edit is
refused for touching a file that changed.

So the session is told. At the start of every turn and after every round's
results are in — the boundaries the loop already takes its other readings at
— it reads the tree again and compares: the commit, the branch, and the set
of changed paths. What its own edits account for is subtracted first, so
what is reported is what the model could not already know from its own
transcript. Commands are the one thing a subtraction cannot see through,
because a command may write anything; a change that follows one is reported
as *since your last command*, and the model, which has the command in front
of it, is left to reconcile. A command is not the only thing the session
starts that writes: a quality-gate run and a git write count as one, and a
process it started, running or exited since the last reading, or a child
working in the checkout without a worktree, is named — *a process of yours,
go-test, was running* — because a call that returned long ago is not a
reason to call what its work did somebody else's. What none of them did is
still somebody else's.

Two more subtractions keep the report about somebody else. What the tree
ignores is not the tree moving: a build cache is the session's own scratch,
and counting it is how a notice that exists to report a stranger comes to
report five thousand paths of the turn's own making. And a directory that
first appears in a round where a command ran, somewhere the tree tracks
nothing, is that command's work — it and everything under it stop being news.
Neither covers a file dropped into a directory the tree already keeps files
in, which is the line the subtraction may not cross. What the ignore rules
suppressed is counted on the row rather than dropped in silence — *tree moved
— 14 paths changed outside this session · 5,811 ignored* — because a reading
that reports fourteen and a reading that had only fourteen to report are
different answers, and a reading whose every path was ignored draws no row at
all.

**The session is told when the tree moves; it is never told what moved it.**
Git does not know, and a guess presented as a fact is exactly what the model
would act on — reverting a colleague's work as an accident, or explaining its
own as somebody else's.

There is one exception, and it is not a guess. Where the record says another
session has this checkout open right now, the block ends by saying so. That
is a fact about who is here rather than a claim about what they did, and it
is the difference between a change with no author and a change with somebody
to ask.

The reading costs one status call per boundary, and a checkout where that
call is slow keeps only the turn boundary, where the wait is against a person
typing rather than a model answering. It can be turned off.

What the status call does not see is content: a path that was already changed
when a stranger changed it again has the same status line before and after.
That half is answered from the other side. Every file the session has been
shown is re-checked at the same boundaries, and the ones holding something
else now are named in the same block, under *files you have read changed* —
so a session that has to go back and read something hears it with everything
else that moved
([`approvals-and-safety.md#a-file-is-changed-from-what-was-read`](approvals-and-safety.md#a-file-is-changed-from-what-was-read)).
Each file is named once. A file the session has not gone back to is still
stale at the next boundary and the one after it, and a clause that repeats
every round is what teaches the model to skip the block it is in; it is named
again if it moves again.

One of the paths named can contradict the prompt itself. The project's
instruction files are read once and the block built from them stands for the
whole session, so a notice that names one of those files adds a sentence
saying the block is the older reading. Nothing is put back: a block rewritten
mid-conversation costs the cached prefix of everything in front of it, and the
model is already being told, in the one place it is reading.

The session can also move the tree itself, and one verb moves all of it. A
branch switch rewrites every tracked file that differs between the two
branches, which is the one change the status call is blind to — it compares
the tree with its new HEAD, so a file the switch restored is clean afterwards.
That is answered where it happens rather than here: the record of what the
model was shown is dropped at the switch, and the switch says so
([`approvals-and-safety.md#a-file-is-changed-from-what-was-read`](approvals-and-safety.md#a-file-is-changed-from-what-was-read)).

## It can check itself

The session can run a named suite of checks defined in the workspace, and
report the verdict as part of the turn's close. The suite is authored by you;
the model chooses a name from it and never supplies a command.

Every verdict is fingerprinted against the tree it ran over, so it cannot
vouch for code it did not see.

Asking is not the same as checking, and where nobody is watching the
difference is the whole of it. An unattended run ends when the model says it
is finished, and "it said so" is the only signal a script downstream of it
has. So the config may name a suite to run as a turn closes: a turn that
changed something runs it after its last tool call, the verdict joins the
transcript as the same row a gate call leaves, and the turn's close reports
it. A failing verdict is handed back the way a tool result is, once by
default, and the turn goes on under the round budget it already had — a
turn that could not finish inside its budget is not given more of one for
having failed a check. Whatever the last verdict was, the close says so: a
turn never ends on a failure nobody was shown. An unattended run also states
it in its exit code, so a script that never reads a word of the output still
learns that the checks did not pass.

It runs by itself only where nobody is watching — an unattended run, and each
stage of a backlog run that leaves changed code behind. A session with
somebody in front of it turns it on by hand, because five small edits would
otherwise become five waits for a suite, and the reader waiting through them
would have seen the breakage anyway. A turn that changed nothing, or changed
only shhh's own state directory, runs nothing and says nothing about it: no
suite has an opinion about a checkpoint file. Neither does a workspace whose
config is missing or will not parse — the gate is optional, and a fault
reported at the close of every turn is reported to whoever is least placed to
fix it.

## Related

- [`headless.md`](headless.md) — driving it without the screen: the exit codes and
  the event stream
- [`subagents.md`](subagents.md) — handing work to children
- [`approvals-and-safety.md`](approvals-and-safety.md) — what it may do
- [`containment.md`](containment.md#a-session-can-run-in-the-sandbox) — a session
  whose commands run in a disposable container: `--sandbox`, with or without `-p`
- [`../architecture.md`](../architecture.md) — why the loop is passive
