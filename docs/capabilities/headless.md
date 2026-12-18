# Driving it without the screen

## A run nobody is watching is still answerable to somebody

`shhh code -p "…"` is the coding agent with the screen taken away. Everything
else about it is the same — the same loop, the same round cap, the same
approvals resolved from policy instead of from a person, the same record — and
the difference is only in who is on the other end. Nobody reads the answer as
it arrives; something else runs the command, waits for it to finish, and has
to decide what to do next from what it got.

`shhh chat -p "…"` is the other one: the conversation with the screen taken
away. The contract is the same contract — the same statuses, the same three
shapes, the same record — and what differs between the two runs is what
differs between the two sessions ([`chat.md`](chat.md#a-conversation-runs-without-a-screen)).
It reads files, the web and the servers marked read-only; it has no editor, no
command runner and no changeset, and no flag turns one on. Reach for it where
the work is reading and answering, and for `shhh code -p` where the work
changes something.

That is the whole design constraint. A person watching a session can see a
round cap being hit, can read a provider's rate limit on the meter, can tell a
finished turn from an interrupted one at a glance. A script sees a process
that exited and some bytes. So what an unattended run leaves behind has to
carry those distinctions itself: a status that says which of them happened,
and — for anything that has to act while the run is still going — a stream
that says it as it happens.

## The exit code is the contract

The status is drawn from a closed set. A code means one thing, it goes on
meaning it, and a script can branch on it without reading a word of output.

| Code | What happened | What to do about it |
|---|---|---|
| `0` | The turn finished and nothing objected | Take the answer |
| `1` | shhh could not run at all | Fix the invocation: a flag, the config, a provider that will not resolve. It is not a run that went badly, it is a run that never started |
| `2` | The turn used up its tool rounds | The work is unfinished, not wrong. Raise `--max-rounds`, or `--max-rounds 0` for a run you are content to leave going, and continue it with `-p --continue` |
| `3` | The run was interrupted | Somebody or something stopped it. The conversation is saved and well-formed; re-run or continue it |
| `4` | The provider stopped answering | The waits are already built in — this is what is left after them. Retry later; nothing about the request was wrong |
| `5` | The checks failed | The turn finished and the suite it closes on did not pass — a pass over a tree that moved while the checks ran is stale, and fails here too. Either is handed back to the model for another try first, as many times as `on_close_retries` allows, and only what is left after those is a `5`. The tree changed; look at it before you ship it |
| `6` | A call was refused | Policy denied the last approval the run asked for, so it did not do what it was asked. Re-run with `--yes`, or with `--allow` for the command shapes you meant to permit |
| `7` | A backlog item blocked | `shhh todo run` only. The item was worked as far as it could go and stopped with the evidence written on it; the work so far is in the tree, uncommitted. Read the item, settle what it names, and reopen it |
| `8` | The provider refused the request | Not a stall — the request itself was objected to: a key that was not taken, an account with nothing left on it, a model id the endpoint does not serve, a request past the window. Asking again unchanged gets the same answer. Fix what was named and re-run |
| `9` | The spend cap was reached | `provider.cost_cap_cents` stopped the run, with `error_class` `cost cap`. Nothing failed at the provider and nothing about the request was wrong, so retrying spends the same money again. Raise the cap, or read what the run cost and decide ([below](#what-the-cap-does-not-bound)); the conversation is saved and can be continued, with a fresh cap |
| `10` | The model ended its turn with nothing | Twice running: no text and no tool call, once more after being asked for an answer. The run did not finish and nothing was refused. Read the tree before trusting it, then re-run, or continue it with `-p --continue` ([below](#a-turn-that-ends-with-nothing)) |

`4` and `8` are the same event to a person and opposite instructions to a
script. Both are a run that ended on the provider, and the difference is
whether waiting is a plan: `4` is what is left after the built-in waits have
been spent on a rate limit, an outage or a network that dropped, and coming
back later is the right move; `8` is a request the provider would refuse
again just as it stands, so a script that retries it burns its schedule on a
typo. A failure the classification has no name for stays `4`, because
"unclassified" is not evidence that anything about the request was wrong.

`9` is neither of them. The provider did not stop and did not object: shhh
stopped sending because the run reached the spend it was told to stay under.
It took a code of its own, and the class `cost cap` on `error_class`, because
the two instructions a script has for a provider ending are both wrong for it:
waiting does not lower the spend, and fixing the request does not either. The
record files such a turn as `cost-capped`, and the status is read off that
word like the others.

An answer that missed its schema twice is a `4` as well, with `schema` as
its class rather than a provider's. It is a turn that failed, which is what
the record files it as, and the class is what tells it from an outage
([below](#an-answer-can-be-held-to-a-schema)).

The backlog runner's row is one more code in this set rather than a set of
its own. A blocked item is not a turn that broke — every turn in it ended the
way turns end — and it is not a failing suite or a refusal either. It is the
runner's own terminal state, which is the one fact none of the codes above
can carry.

`shhh cmd` is outside this set. It is a one-shot and not a turn of the loop,
so its status is `0` when it finished, `1` for any failure (no prompt, a flag
refused, a provider that would not answer, a stalled or refused request alike),
and, when a key ran the command it proposed, that command's own status. Off a
terminal its error is the one `shhh: …` line on stderr and never the boxed
header. `cmd` does not tell `4` from `8`: joining the split would mean
classifying its provider failures into the codes above, so a script could tell
a retry from a typo, at the price of `4` and `8` no longer being free for a
command that exits with its child's status.

**The code is a projection, not a second table.** The record already keeps how
every turn ended, from its own closed set, and the exit status is read off
that one value rather than decided again beside it. Two closed sets that have
to agree by hand agree until somebody adds a case to one of them, and nothing
fails when they stop — the table would say a run was capped while the script
that ran it was told it crashed. Deriving one from the other is what makes
that impossible rather than unlikely.

Two readings sit on top of the turn's own ending, and both belong to a turn
that finished. A failing suite is not a turn that broke: the loop did
everything asked of it and a second opinion arrived afterwards. Neither is a
refusal: the policy answered, the model was told, and the turn ended on that
answer. They are ordered — the suite before the refusal — because a verdict
about the tree as it now stands is the more actionable of the two facts, and
because a refusal that mattered usually leaves nothing behind for a suite to
have an opinion about.

A stale pass is a `5`. A check that writes into the tree it checks — a
formatter, a generator, a build that leaves its own manifest — passes over a
tree that is not the one it started on, and that verdict says nothing about
what is on disk now. The close row marks it stale, the alert names it, and
the exit code reads it the same way, because `0` on a verdict every other
surface refuses is the one answer a script would take and ship
([how gates stay repeatable](testing.md#how-do-quality-gates-stay-repeatable)).

A refusal is the *last* verdict and not any verdict. A run that was denied one
command, found another way and finished did the work; reporting that as a
refusal would teach every script to ignore the code. A denial still standing
when the model stops is the one that ended the turn.

## What a signal does to a run

A run is one turn, and the first interrupt or termination signal it is sent
stops that turn rather than the process. The stream it was reading is dropped,
the conversation is closed off well-formed and saved to its slot, the record
says the turn was cancelled, and the status is `3` — the same shape of ending
every other way a run can stop already has, instead of a process that
disappeared with a signal status and nothing written down. What it had done up
to the interruption is in the slot, so `--continue` carries it on.

The second signal kills the run where it stands, as it always did. One grace
is what an interrupt is worth here: the loop stops at checkpoints, and a run
stuck somewhere between two of them has to answer to being told rather than
asked.

## A turn that ends with nothing

A model can end its turn with no text and no tool call, whatever reasoning
came with it: it stopped, and nothing was said. Shown a person, that is a
blank they answer by typing. Here nobody is reading, and a run that exited
`0` with an empty answer would be taken for one that finished, over a tree
that may not build.

So an unattended run says so to the model once. The turn is handed back as a
user message that says it ended without an answer and asks for the work to
continue or the answer to be given, and the loop goes one more round. If that
turn is empty too, the run ends: the record files the turn as `empty`, the
status is `10`, and the `error` field says the model ended its turn twice with
no answer. A turn with only reasoning, or only whitespace, is empty; a model
that answers after the nudge and later goes silent again is asked again, once
for each silence, because the rule is about one silence and not the whole run.

An empty turn is not asked of the checks the run closes on. A suite passed
over work the model never summed up would read as a success it did not earn,
and one run over it would be reporting on a turn nothing said. The transcript's
check state stays whatever the last check left it. A refusal that was the turn's
last word, an interrupt, a round cap and a provider failure keep their own
endings; none of them is an empty turn. A failing suite from an earlier
hand-back does not outrank this status: the turn did not finish, which is the
more basic fact.

This is the unattended rule, and it is for `-p`. The attended screen is not
changed: a person sees the empty turn and decides. `shhh cmd` has no loop and
no turn to end empty. A session driven over `shhh serve` and a backlog run's
lanes end their turns at their own seams, and each reports the turn as the
model left it, so a client or runner reads an empty answer there from the turn
itself.

## A request that did not fit is not the end of the run

Every other way a provider can refuse a request is either something waiting
fixes or something only a person can. A window overflow is neither. It says
the conversation grew past what the model can hold, and shrinking the
conversation is a step the run already takes at every round boundary — so it
takes it again, with the refusal itself as the measurement, and asks the same
question once more.

The refusal is the only hard fact about the window an unattended run ever
gets. Everything else is a table that may be a generation behind, an endpoint
serving a smaller build under a larger model's name, or a gateway with a cap
of its own; a run that estimated its way to sixty per cent and was refused
anyway has just been told the window is at most what it made of that request.
That correction stands for the rest of the run, so the trim that follows it
and every round after it are measured against the smaller figure rather than
against the belief that was wrong.

It happens once per refusal. A second overflow with nothing answered in
between is a window the run cannot get under — the recovery it has just taken
is the deepest one it has — and asking again would cost a request each time
round the loop. It does not spend an attempt from the retry budget either: a
run made to choose between recovering and retrying would spend all three
attempts re-sending the same oversized request.

A session has an answer of its own for this and always did: the failure row
states the class and offers to compact behind a key. The recovery here is the
version of that for a run with nobody to press it — and where a window is one
nothing can vouch for, there is no recovery at all, because a compaction
against a guessed window would throw away a conversation with most of its
room left.

## Three shapes for the same run

`--output` says what the run writes on stdout. Tool activity, waits and
notices go to stderr in every shape, because a script reading stdout for an
answer is not the reader those lines are for.

- **`text`** — the default. The answer as it is written, so `$(shhh code -p
  …)` is the answer and nothing else.
- **`json`** — the whole transcript once the run is over: the outcome, the
  totals, and every message including the tool calls and their results.
  `--json` is the older spelling of this and goes on meaning it.
- **`jsonl`** — one JSON object per line, written while the run happens.

Naming both `--json` and a `--output` that disagrees with it is refused rather
than resolved, because either answer would be somebody's script quietly
reading the wrong stream.

The transcript also says when the answer it quotes is half of one. A reply cut
off at the model's output ceiling is continued once by the run itself, and a
second attempt that stopped at the ceiling too still stands — but it stands
labelled, because nothing in the words says the sentence was cut and a caller
that grades the answer would be grading half the work
([`providers.md`](providers.md#a-reply-says-why-it-stopped)). A whole answer
carries no such label, which is how every reader of this shape already read it
before there was one.

Where a run ended on the provider, both JSON shapes state the failure's class
beside the error text — the provider's own word for it, the one the failure
row on a screen would show: `unauthorized`, `rate limited`, `context too
long`. A status is one branch and the class is the reason behind it, so a
consumer that wants to log what happened, or to tell two `4`s apart, reads it
without a code having to be minted per class. It is absent for an ending that
was not a provider call at all — a failing suite, a standing refusal — which
is how the two are told apart without reading the sentence.

**The transcript says what the close did about the checks, in three answers
rather than two.** `passed` is the suite having run over the tree the turn
left and passed, `failed` is it having run and not passed, and `not-run` is a
turn that ran none of them — no suite configured, or nothing changed for one
to have an opinion about. The exit status cannot carry that third answer:
a turn that checked nothing and a turn whose checks passed both exit `0`, so
a caller that read the status as a verdict would be treating a tree nobody
looked at as a tree that passed. The backlog runner is that caller, and it
reads the word.

The checks run when the tree moved, whether or not a tool call is what moved
it. A turn whose change came from `gofmt -w`, a generator or a build that
writes its own manifest has changed the code without a mutating call in the
log, and a close that asked only the log would let exactly that work through
unchecked.

**The transcript also says which paths the run's own calls wrote**, in the
order they were written. The tree says what is changed and not who changed
it, so a caller that has to commit an unattended run's work — the backlog
runner, again — needs the run's own list to claim a file somebody else had
already left modified, and the tree to catch what no call went through.

The token totals state the cached share of the prompt as well as the prompt
and completion counts. It is billed at a fraction of the rest and cannot be
recovered from the other two figures, so a script pricing a night of runs
against a rate card needs it stated
([`providers.md`](providers.md#the-prompt-prefix-is-paid-for-once)).

### An answer can be held to a schema

`--output-schema <file>` on `shhh code -p` and `shhh chat --print` names a
JSON Schema the final answer must satisfy, so a script that wants data gets
data rather than a paragraph to grep. The schema closes the prompt the run is
given, so the model knows the shape before it writes anything, and the
answer is checked where the turn would end. An answer that does not satisfy
it is asked for once more, with the validator's own reasons, as the user
message a failing suite is handed back as; a second miss ends the run with
`4` and `error_class: schema`, and the record files the turn as failed. One
more attempt is the bound for the reason a ceiling gets one continuation: a
model that cannot produce the shape twice running is not going to on the
fifth, and there is nobody here to notice the turn being spent on it.

The checker reads four keywords — `type`, `required`, `properties` and `enum`
— and passes over the ones that only annotate (`title`, `description`,
`$schema` and the like). A schema that uses any other keyword is refused
before the run starts, naming it, and so is one that cannot be satisfied at
all, such as an `enum` with no value of its own `type`. A keyword the checker
skipped would be a promise the run said it kept and did not.

What the schema does to the three shapes: `.final` in the transcript and on
the stream's close line is the answer as JSON — an object where the schema
says object — rather than a string holding it, and `text` writes that value
to stdout once it has been checked rather than every attempt as it is
written, so a `$(...)` never captures the attempt that missed. `truncated`
does not appear: half an object is not an answer, so a reply cut at the
ceiling takes the continuation the run already makes, and one that is cut
again is a miss like any other. The backlog runner passes no schema — its
stages answer in marker lines — so none of this reaches it.

### The run says where it left off

Both JSON shapes name the slot the conversation was left in, the record row
that says what the run cost, and the literal command that opens the
conversation again. The transcript carries them once at the end and the
stream's close line carries the same three, because a consumer that acts on
the stream reads lines and never the transcript.

The command is spelled out rather than left to be assembled, and it names the
slot rather than saying `--continue`. That is the whole reason it is there: a
script that read a status and wanted to carry that run on had `--continue`,
which means "the most recent conversation on this machine" — and on a machine
running two of these, or working a backlog, that is whichever run finished
last. A name is a handle; the most recent is a race. The row id is the other
half of the join: it is what `shhh observe` prices, so a caller can put what a
run answered beside what it cost without matching on a timestamp — and it is
the same field, under the same name, that a hook is handed for the same
purpose ([`hooks.md`](hooks.md#the-payload-is-the-event-stream)), because
there is one vocabulary and a separate process reads one of the two.

The three are absent together on a run whose store never opened, because a
handle that opens nothing is worse than none.

### A run says what it read

An unattended run keeps the ledger a session keeps — one row per fetch, per
search and per page a server's tool handed back, recorded by the tool that did
the reading and never by the model ([`chat.md`](chat.md#what-was-read)) — and
both JSON shapes state it. The transcript gains a `sources` field holding the
rows in the order they were recorded; the stream writes each row as a `source`
line of its own as it lands, so a reader of the stream alone has the same
list. A row is the fields the sources screen draws one from: its `kind`
(`fetch`, `search`, or `mcp` for a page a server's tool handed back), the
`url` that answered, the search's `query`, the page's `title`, the `agent`
that read it, the `status` the address answered with, a search's `results`,
the `bytes` it brought back and the `evidence` entry holding the page.

It is there for the write-up nobody watched being written. A URL the answer
cites that no fetch row answered for with a success is cited and not read, and
a caller can now say so without having been in the room. A server's page
travels as `mcp` and never as a fetch: shhh made no request for it, so it is a
page the run was shown and not one a citation can be checked against.

**The field is an addition, not a change.** It is absent on a run that read
nothing — which is every run that has no web tools and no servers — so every
reader of the transcript written before it reads the same bytes it always
did, and a reader that ignores unknown fields reads a run that did read the
same way. A served session carries the same `source` line on its client's
stream, because what a client is sent is the line `--output jsonl` prints
([below](#something-else-can-drive-it)). The model is told nothing about any
of it: the ledger has no tool, and this is a reading of the ledger.

### What the run says it spent

Both shapes state the run's cost, not only its tokens. The close line of the
stream and the transcript each carry a `spend` object: `cost` in dollars (the
figure `usage.cost` already gives, each request at the rate its own prompt
fell in, and absent where nothing was priced), then `models`, one row per
model with its requests, token counts and its own `cost`, and `unpriced`, the
calls the price table had no price for, each with its model, how many
requests and why (`no price`, or `plan` for a request a plan paid for and no
price applies to). A script accounting for a night of runs adds `cost`; one
that wants to know whether the cap could see everything reads `unpriced`.
The cap is configured in cents and compared against `cost` as dollars.

`bounded_unpriced` names the models the run's bounded calls (the classifier,
the readings, the title) are sent to that have no price, whether or not one of
them has run. A capped run whose bounded calls are on such a model says so
once on stderr as it starts, because spend nothing can price is spend the cap
cannot stop and that should never be silent.

The fields are additions: every reader of the shapes written before them reads
the same bytes plus a field it ignores, and `usage.cost` keeps its meaning. A
served session's close line carries the same object. The model is told nothing
about any of it.

### What the cap does not bound

`provider.cost_cap_cents` is checked at two places. Before a request is sent,
the session's own requests are refused when the spend so far plus the least
the request can cost (its prompt at the model's input rate, or at the
long-context input rate where the prompt reaches the model's threshold)
already reaches the cap. At the gate every request passes through, a request
is refused once the recorded spend has reached the cap. Both refusals end the
run as a [cost cap](#the-exit-code-is-the-contract), not as an outage.

What remains over the cap is one request's output, plus any bounded call
running at the same moment: the answer is unknowable until the provider
reports it, and a classifier or reading started before the cap was reached
finishes. Each concurrent child agent's request meets only the
after-the-fact gate, so each of them can add one whole request. The prompt is estimated from the text the request carries and not
counted, the request's tool definitions are left out, and a cached prompt is
priced at the full input rate in the check, so it can stop a run slightly
before the bill would have. A model with no price cannot be dollar-capped at
all, which is what `unpriced` above says.

**The cap belongs to the process.** The ledger is held in memory and starts at
zero, so a run resumed with `--continue` or `--resume` has the whole cap to
spend again, whatever the conversation it picked up had already cost. A
script that wants one budget across resumes keeps the sum itself from the
`cost` each run states.

## The stream is the record as it happens

`jsonl` exists for the thing that has to act before the run is over: a lane in
a dashboard, a log that has to be tailed, a wrapper that kills a run which has
started doing something it should not.

Every line carries its kind, where in the run it happened, and its payload:
the answer arriving in pieces, a call the model asked for, what that call came
back with, an approval verdict, one of the loop's own safeguards firing, the
running totals, a child the run delegated to starting and ending, a page or a
search the run read ([above](#a-run-says-what-it-read)), and a close line
stating how the turn ended and the code the process is about to exit with.

**A child is two `agent` lines: one as it starts, one as it ends.** They are
the line a served session writes at every state change of a child, spelled the
same way, and the second carries how the child ended in the record's own word.
A script wants to know a child exists and how it came out; the changes between
are for a client drawing lanes, which is what a served session is for. A child
retried or spoken to again after it ended starts again, with a line of its
own.

**The words are the record's own.** A denial on the stream is spelled the way
the metrics tables spell it; so is a failed call's class, a compaction, a
retry, a turn's outcome. There is one vocabulary and the stream is a second
view of it, so a reader who has learned either one has learned both, and a
future hook receiving the same shapes on stdin needs no second dictionary. No
field that names a kind, an outcome or a reason ever holds prose the run
composed: a code you have to parse a sentence out of is not a code.

**A command's ending is a class, not a sentence to parse.** A result line's
`class` is where a command that never started names what it needed —
`harness-working-directory`, `harness-execution-shell`, `harness-containment`,
`harness-permission` or `harness-spawn`, the record's own codes
([`containment.md`](containment.md#a-command-that-never-started-names-what-it-needed))
— and where a command that ran and whose ending nobody could read is
`did-not-complete`. The two are kept apart because they send a reader to
different places: nothing ran in the first, so the machine is what to look
at, while in the second something did run and what it printed before the
wait broke is evidence about the command. The transcript's tool message says
the same on its first line, and so does the result a child reads and its lane
keeps, whether or not a mechanism contains the command.

Replaying the events rebuilds the conversation the transcript states at the
end — the same messages, the same calls, the same results. The two are
readings of one run rather than two accounts of it, so nothing has to read
both.

**The kinds are a closed set, and four are reserved.** The stream's kinds are
`text`, `progress`, `tool-call`, `tool-result`, `decision`, `signal`, `usage`,
`agent`, `source` and `close`, and the reserved `document/recommendation`,
`document/ripple`, `document/gate` and `document/score`.

The `document/*` family is for a session that one day reads a document and
says something about it: a recommendation, the other places a change ripples
to, a gate the document passes or fails, a score. Nothing writes them today
and a run's stream is unchanged. They are named now so a later client renders
one stream. Each line would carry a document object holding the document's
path, the subject it is about, a verdict in the record's own words and, for a
score, the number. They ride the session's event notification like every
other kind and are never a second notification. A kind is added by editing
this list and the set in `internal/observe/record` together.

## Everything the session has, unless somebody has to answer

An unattended run registers what a session registers: the same tools under the
same conditions, in one definition rather than a copy per surface. A copy
agrees on the day it is written, and after that the surface with the older one
quietly offers a tool it cannot dispatch, or fails to offer one the other has.

What it does not get is the things that need somebody there. Nothing pops a
browser for a page it published — there is no guarantee of a desktop, and the
URL reaches the transcript anyway. Durable memory proposes nothing, because a
proposal is confirmed by a person: an entry is a claim about you that outlives
the run, and there is no one here to say whether it is true.

A question the model puts to the reader is the same kind of thing, one step
earlier: the tool that asks is not registered at all where nobody can answer
it, so the model never sees a question it could only be refused. No flag
stands in for the reader here — `--yes` answers gated calls, and a question is
not one ([`coding-agent.md`](coding-agent.md#nobody-to-ask)).

Everything else is a gated call, and a gated call has answers that do not need
a person. `--yes` and `--allow` are the standing ones, the default is a
refusal, and a safety-flagged command is refused whatever the flags say
([`approvals-and-safety.md`](approvals-and-safety.md)), unless the run says
its machine is disposable ([below](#a-throwaway-machine-can-be-said-so)). What sits between "no
to everything the flags did not name" and "yes to everything" is auto mode,
below.

A conversation's reads never needed `--yes`. A fetch in `shhh chat --print`
is answered the way the conversation on screen answers it: a host on the deny
list is refused, and every other page is read unasked, because nothing it
brings back can change the tree or the machine
([`chat.md`](chat.md#a-conversation-has-one-mode)). A run that refused the
read the screen beside it allows would be the same session with two answers.
The flag is still accepted there, so a script that passes it keeps running; a
coding run's fetch is an external action and still takes it. Taking it does
not take a fetch past the host list: a `--yes` run reads `web.deny_hosts`
before the fetch is made, through the rules the screen asks
([one assembly, two doors](approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow)),
and the model is told what the screen tells it — that no URL on that host
will be fetched, so another path will not work either.

A flag the run cannot honour is a usage error rather than a silent no-op.
`--resume` with no chat named opens a picker, and a run with nobody in front
of it can neither draw one nor be answered — so it says so, instead of
starting from nothing while claiming to have resumed.

## Auto mode fails closed

`--mode auto` is the third answer. A call neither `--yes` nor `--allow`
covers goes to the same permission classifier a session's auto mode uses: a
small model, given the run's own conversation and the call being proposed, and
asked whether this is the work that was asked for. It can say yes, and then
the call runs.

**What it cannot say is "ask".** A session's auto mode falls back to a card
when the classifier times out, answers nothing usable, or is not configured;
here that card would be drawn at nobody, so the fallback is a refusal instead.
A classifier that is down is a run that gets nothing done, which is the right
way round: the other reading of a broken judge is a run doing whatever it
likes with no one watching.

The backstops in front of it do not move. The deny list, the containment
requirement and the safety table are read before the classifier is asked —
the first two through the same standing rules a session's screen asks
([one assembly, two doors](approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow)); a
directory outside the working scope, or one only a person may put in it, is
refused after a yes rather than before it, because a model judging one call is
not who widens what a run may reach. A command's redirect to a path under
the home directory, spelled `~`, `$HOME` or `${HOME}`, is read as that path,
so where it lies outside the working scope the run refuses it as it refuses
any other write there. `auto` is the only mode these surfaces
take: the other three exist to decide which calls stop to ask a person, which
is not a question with an answer here.

A served session takes the same flag, and it means the same thing — the
classifier answers, and no card is put to a client. That is the shape for a
server started beside something that is not watching it; left off, a client
answers every gated call one at a time, which is the ordinary way to drive one.

Text the model types into a running process is a third thing a run admits,
beside a command and a process start, and it is the one `--allow` and the
allowlist never answer: they are written about a command line, and typed text
has none. `--yes` answers it, as it answers every command; the classifier
judges it in auto mode; and a run given neither refuses it, with a result that
says input to a running process is denied by default
([the rule](approvals-and-safety.md#a-deny-list-is-answered-before-anything-can-allow)).

## A throwaway machine can be said so

Some refusals exist only because nobody is there to answer for the machine a
run is on. Inside a container that is itself the containment — a benchmark's
task image, a CI job's throwaway runner — there is nothing on the machine to
protect beyond the task, and those refusals stop work that was the task: a
recursive delete of a build directory, a file outside the task's directory, an
edit made with `sed -i`. `shhh code --print --disposable` says so, in one flag.

**It is a statement about the machine, not a wider `--yes`.** `--yes` answers
gated calls and is spent on surfaces that work on a person's real tree: every
backlog stage, every served client, every child. Folding "there is nothing
here to protect" into it would widen every script that already passes it, so
the flag stands apart and takes effect only beside `--yes` or `--mode auto`;
without one of them nothing it lifts would be answered, and it is a usage
error rather than a no-op. It has no configuration key and no environment
variable: a key would make every print run on the machine disposable, and a
variable would be inherited by every command, hook and stage the run starts.
It exists only on `shhh code`; a served session, a backlog run, a conversation
and a child never see it.

**It is refused where the machine is not what it says.** The run does not
start, and one sentence says why, where a containment mechanism is available
(bubblewrap that can run, or Seatbelt — a Mac always has it), under
`--sandbox`, `--require-sandbox` or `sandbox.require`, and from a command a
session started. The mechanism check is the one false positive worth naming:
a disposable virtual machine with a working bubblewrap is refused, and the
answer there is to contain the commands instead.

**What it lifts:**

- The working scope is the whole filesystem: the run grants the root the way
  a person's `--add-dir /` does, so nothing is outside it
  ([`containment.md`](containment.md#two-classes-of-directory-never-come-along)).
  A child of the run inherits that scope, as a child inherits any scope
  ([`subagents.md`](subagents.md#a-child-inherits-its-scope-not-more)); its
  own safety-table answer is unchanged.
- A command the safety table flags is answered by `--yes`, or judged by the
  classifier under `--mode auto`, instead of refused for want of a person.
  The allowlist answers none of them. A yes from `--yes` is recorded as
  `headless-disposable`, so the record can count how often the setting
  changed an answer.
- An edit written as a command runs the first time it is sent, instead of
  being answered with the editor
  ([`coding-agent.md`](coding-agent.md#the-built-in-tools-come-before-the-shell)).

**What it never lifts:**

- The rows that reach past the machine: a force push, because a remote's
  history is not this machine; `shhh trust`, because the checkout's trust is
  the person's answer; `shhh code --disposable` itself, so a command cannot
  start a run that lifts the refusals of the one it is in, whether or not it
  unset the session-command marker first; and SQL's `DROP` and `TRUNCATE`,
  because the database may be on another machine. The model reads that this
  reaches past this machine and nobody here can answer for it.
- The targets no session destroys: the filesystem root, the home directory,
  the workspace root, a directory that holds either of them, and a
  repository's git store
  ([`approvals-and-safety.md`](approvals-and-safety.md#some-targets-are-never-destroyed)).
  The rule refuses only what it can prove, so under the flag a delete whose
  target it cannot resolve — a variable, a substitution, a glob, targets fed
  on stdin through `xargs` — stays refused, and the model is told to name
  the path.
- A write whose path the shell builds, or that is relative to a directory an
  earlier command on the line moved to: nothing proves where it lands, so it
  is refused and the model is told to name the path absolutely.
- The deny mask, for a read, an edit, a command and a delete, and shhh's own
  configuration and records, which a command is kept off by the same check
  the editor is.
- A write to what the checkout's trust covers, the session-command marker,
  the secret scrub, a held checkout loading nothing, the deny lists, and auto
  mode's classifier failing closed: a classifier that cannot answer still
  refuses.

**It is said and recorded.** The run's first line on stderr names the
setting and what stays refused. The model is told, beside what its commands
run under, that the machine is disposable and that a force push is still
refused. The session's record carries it as a setting a comparison can split
on ([`sessions-and-memory.md`](sessions-and-memory.md#what-a-session-ran-under)),
and `--output json` and the stream's close line say `"disposable": true`.

## A run can delegate

Given an answer to the spawn card — `--yes`, or auto mode's classifier — an
unattended run can hand part of its job to a child, exactly as a session can:
a researcher that reads and reports, a writer that works in an isolated copy
of the checkout and hands back a patch. A run given neither is not offered the
roles at all, because a tool the run can only be refused is worse than one it
never saw.

The child works under the run's own policy rather than one of its own. There
is no second card to draw for the calls a child goes on to make, so the answer
to the spawn is the answer to the child: a `--yes` run's children write and
run commands, an auto-mode run's children reach the same classifier and the
same refusal, and a request a child's own policy still stops to ask about is
refused, because nothing here was given the standing to allow it. A writer's
patch is the one exception, and only where the run may write at all: the run
asked for the work and the tree is checked afterwards, so what is left to
refuse is a patch that overlaps one already landed, and one that changes a
file outside the paths its writer claimed — which are what get refused. A
writer that claimed no paths is not held to any.

A served session gets the roles unconditionally, because a client attached to
it can answer the spawn card the way it answers every other. A scripted
conversation gets none of them whatever it was given: the roles a conversation
may spawn are the ones that only read, and a persona is worth having for the
exchange with the person rather than for the paragraph it hands back — which
is exactly what a run nobody is reading does not have.

**A client driving a served session is shown the fan-out rather than left to
infer it.** Every state change the supervisor reports reaches it as one more
line on the event stream — which child, who spawned it, what it was asked for,
where it has got to, what it has spent and how it ended — which is the reading
shhh's own manager draws its rows from. A request a child routes up is put to
the client as an approval like every other, naming the child it came from, so
a card for a writer's command is not read as one the turn itself asked for.
And the client may redirect a child or end one, which are the two things a
person watching a fan-out does.

Where nobody is attached to be asked — a server in auto mode — a child's
request is answered by the scripted run's rule above instead: a writer's patch
that overlaps nothing already applied lands, and everything else is refused,
because nothing there was given the standing to allow it. A client that walks
away mid-turn is a different thing and gets the different answer: its child's
request is refused, on the same rule that refuses the turn's own calls the
moment there is nobody left to answer them.

Children are cancelled and their worktrees removed when the run ends, on the
same path everything else the run opened is released on, so a run that is
killed after spawning leaves nothing behind either.

**A child's line says where the child is, not only where the run is.** An
`agent` line is filed under the run's own `turn`, because that is the stream's
timeline; the child's own place is inside the agent object, as `child_turn`
and `child_round` — the turn of its own conversation it is on and the tool
round it last started within it, the same position its events are recorded
at. They are named apart because they count a different conversation: a
child spawned in the run's third turn is on its first, and news from it filed
under the run's number is filed against work the child never did.

**A child's line says whose steers it has had.** The agent object's `steers`
is the check's count this turn — how often the child was told it looks to have
left its task — and `lane_steers` and `parent_steers` beside it are the rest,
by the party that gave them: a person, at the lane or as a client over the
protocol, and the orchestrator that wrote the task. All three go back to zero
at the child's next turn, and `steer_from` names the last party to speak. They
are three counts rather than one because a total cannot be split back: a
client that is to say "1 yours" of a child steered once by the person and once
by the check needs the shares, not the sum.

**A failed child's line names its handoff apart from its reason.** The agent
object's `handoff` is the handle `resume_handoff` takes, and `detail` beside it
is why the child stopped and nothing else, so a client decides for itself
whether it has the room to draw an identifier.

## Something else can drive it

`shhh serve` is experimental: its `--help` says so, and the protocol is not
among the things a 1.x release keeps
([`../compatibility.md`](../compatibility.md#what-is-not-kept)).

A script starts a run, waits, and reads what it left behind. That is the whole
of the arrangement above, and it rules out everything that has to happen while
the run is going: a question put to somebody, a correction sent mid-turn, a
second window watching the same work.

`shhh serve` is the same agent with a protocol in front of it instead of a
terminal. It speaks JSON-RPC — one JSON object per line, over stdio or a unix
socket — and a client opens a session, starts a turn in it, steers or
interrupts that turn, and answers the calls the turn may not make unasked. The
events it receives while all that happens are the ones above, unchanged: the
same lines, the same words, forwarded rather than rewritten, so a client that
can read a run's output can read a session it is driving with the same code.

`--socket` names the unix socket to listen on; without it the server speaks on
stdin and stdout.

The socket is created mode 0600, so only the user who started the server can
connect. Another user can still see the path if its directory is readable, so
put it in a private directory; a directory `shhh` creates for it is 0700.

A command the session runs under a wrap mechanism (bubblewrap or Seatbelt)
cannot open the socket: the wrap masks it, as it masks the ssh agent's, for as
long as the server is listening
([`containment.md`](containment.md#a-contained-command-carries-almost-no-environment)).
Under a container, a socket inside the workspace is covered the same way, when
the container is created: a socket that starts listening after that is not
covered there, except in the directory terminal sessions keep their inboxes
in, which is covered whole. Under Seatbelt a command also cannot connect to another
session's socket in the directory terminal sessions keep their inboxes in, but
a served socket a person put somewhere else is out of reach only of the
session that listens on it. What holds in every case is that an answer is
taken only from a connection the request was put to, under an id the command
was never handed. Keep the socket outside the workspace. Without containment
the command is the user, and could already do anything the user can.

A terminal session listens too, on a socket of its own, and takes exactly one
of these calls there: a line of text from another session, which it reads as
a steer and which can do nothing else
([`sessions-and-memory.md`](sessions-and-memory.md#a-session-can-hand-another-a-line)).
A served session does not open that second door, because the protocol it is
already served over carries a steer, and a line that had to wait on a card
would have no screen to wait on.

A steer belongs to the turn it was sent to, wherever in that turn it lands.
One that arrives while the answer is being written has no round boundary left
in front of it, and is carried out as the rest of that turn rather than held
for whatever the client asks next — which would be a correction folded into
work it was never about, answered under a turn number nobody sent it to. A
turn is therefore one call and one close line, however many times the model
was asked inside it.

**A child of the turn is on the wire too, in three places.** A turn that
delegates reports every state change of every child as an `agent` event on the
stream, carrying the record a lane and a map are drawn from. A request a child
routes up to be answered for is put to the client under the child's name, so a
card can be filed against the agent that raised it rather than against the
turn. And the client takes two calls of its own: one that puts a message in
front of a child, which the child reads at its next round boundary, and one
that ends a child and the agents under it.

Ending a child is the client's and nobody else's. The orchestrator that
spawned it is not offered the same call, for the reason it is not offered the
same key on the screen
([`subagents.md`](subagents.md#three-can-steer-a-child-and-none-of-them-can-end-it)):
a redirect is cheap to be wrong about and a stop is not, and the party that
would be stopping a writer part-way has a roster line for evidence. Both calls
refuse a name no agent in the session answers to, and one that has already
finished, in the words the same two verbs answer shhh's own screen in.

There is no call that attaches to a child's conversation. What a lane draws
while the child runs is on the event stream already, and a transcript of a
child that has children of its own is a shape the protocol should not be the
first surface to invent.

Nothing about the run itself moves behind the protocol. It is assembled the
way an unattended run is — the same tools registered on the same conditions,
the same containment around a command, the same hooks at the same seams, the
same record written — because a second way to build a session is a second set
of answers to every question about what one may do. shhh's own screen has not
moved behind it yet, and is moving one capability at a time: each is reached
through a seam shaped like this protocol — requests out, the events above
coming back — whose first implementation is the session in the screen's own
process, and the stream is the first through it. One at a time so that each
step can be held against what it replaced and changes nothing a person sees;
the protocol's shape so that the day a served session stands on the far side
of the seam, the screen is already speaking this protocol rather than a
second one ([`architecture.md`](../architecture.md#one-agent-several-front-ends)).
Until then what the surface buys is that something else *can*, and the first
thing worth pointing at it is an adapter to a protocol somebody else's editor
already speaks.

A server has one working directory, which is the checkout it was started in.
Sessions on it are several conversations over that one tree, and each is
addressed by a name the server minted; a second client naming one is handed
the conversation so far and joins the audience for the rest of it. Two clients
on one session see one transcript, because there is one. Two *sessions* share
the tree and nothing of each other's — including what each has been shown of
that tree, so a file one session read and another rewrote is not evidence
that the first one's picture of it is current
([`approvals-and-safety.md`](approvals-and-safety.md#a-file-is-changed-from-what-was-read)).

**A session ends, and a session nobody is watching ends itself.** A client
that has finished with one says so, and what the session was assembled over —
its language servers, its subprocesses, the conversation's slot in the store,
whatever containment was built for it — is given back there rather than when
the process eventually exits. A turn still running is interrupted and then
waited for, because what a turn does as it ends is write its record and save
its conversation, and a client is told the session is over only once it is.

A client that simply disconnects gets the same thing on a delay. A session
outliving the connection that opened it is the whole point — it is what lets a
client drop and come back to work that carried on without it — so one with
nobody left watching is kept for a short grace and torn down after it if
nobody has come back. A client swapping connections, or an editor restarting
its adapter, finds the session it left. And a turn running holds the session
open whatever its clients are doing: the grace starts where the turn ends,
because a turn is work nobody may pull the store out from under.

**A served session keeps a standing account of itself**, because its slot is
one a person may open later with `--resume`, and a slot that kept only the
account some earlier session left would describe work this one overtook
([`sessions-and-memory.md`](sessions-and-memory.md#a-title-you-did-not-write)).
It is revised the way a session on a screen revises it: at a turn's close no
more often than every `summary.resume_interval_turns` turns, and once more
where the session ends when a turn has closed since then. Each reading is taken
before the save that carries it, so a turn's close line waits for it on the
turns it is due — one bounded request, the price of the slot saying how far
the session got.

## A client answers one call at a time

The approval queue belongs to the protocol and not to the client. A request is
put to everyone watching the session under an id the server minted, and an
answer names that id. There is no name for a request that has not happened, so
there is nothing for a client to approve a tier with in advance — no standing
yes, no `--yes`, no mode. Every gated call is one question and one answer.

The ids are random names, not counts, and they are handed only to the clients
a request is put to: the name is the capability, so a session's id is what
drives it and a request's id is what answers it. An answer is taken only from
a connection the request was put to; one from any other is refused, and the
refusal leaves the request open for the client that was shown it. A client that
comes back to a session — resuming it, or starting a turn in it — is shown
what is still waiting and may answer it then.

The answer is a decision, and a decision does not outrank a rule. What a
client allows still goes to the same approver a `--yes` run's calls go to, so
the deny list refuses it, an uncontained host refuses it where containment was
required, the safety table refuses a dangerous command, and the working scope
answers a write outside it — in that order, exactly as they answer a run
nobody is driving. A directory that can never be granted, or one that
is sensitive, is refused there whatever the client said; an ordinary one is
added, because the path was in the call the client was shown and answering yes
to the call is answering yes to where it writes. Containment, the checkout's
trust answer and the deny mask are the same whoever is at the other end. A
refusal, on the other hand, is final on its own: nothing behind it is
consulted, because an allowlist that could run a call the client had just
declined would make the question a formality.

An approval nobody is left to answer is a refusal. A client that disconnects
with a request outstanding does not leave the turn waiting for a decision that
is never coming.

A question is put to the client the same way, under its own id, and its
answer is not a decision but the reader's pick, note or words, in the shape
the card would have collected. A client that disconnects with a question
outstanding leaves it answered *nobody to ask* rather than the turn waiting,
on the same rule as the approval above it. A server told nobody is attached
never puts the question at all: the tool is not offered to a session in auto
mode, because the classifier that answers its approvals has no standing to
answer a question in the reader's place
([`coding-agent.md`](coding-agent.md#nobody-to-ask)).

## The backlog, worked without you

`shhh todo run` is the other unattended shape: not one question answered, but
one backlog item taken from research through to a commit — or the whole ready
list, one item at a time, with `--all`.

It is the same machine the session drives and it drives it the same way, with
the screen taken away. Each stage of a run is one print run in the checkout,
so a stage is a session and an item is a handful of them; nothing carries
between two stages except the item's checkpoint, which is what the checkpoint
has always been for. **Which print run is the step's own mode**: a stage that
changes the tree is a coding agent in auto, and a run whose every stage only
reads is a conversation from end to end, so a backlog of readings is worked
overnight without a coding agent ever starting. The reading stages of a run
that does write stay with the coding agent, because what they read is the
change that run made. What a stage produced is read out of its
transcript whatever status that process left, because a stage that ran out of
rounds still did work and the machine judges a stage on its answer.

One gate cannot be taken here. The pause asks a person, and there is nobody to
ask, so a run that reaches it stops with the questions written on the item
rather than guessing.

The two stages that need a second agent are taken. A review goes to a reader
of its own — a process given the item, the plan and the run's diff, and none
of the conversation that produced the work — because a run that grades itself
is the weakest reading of the work there is. A large item is divided into
lanes, and each lane is a process in an isolated copy of the checkout, all of
them at once; the patches land one at a time afterwards, so two lanes over one
file is an ending with evidence on it rather than a race
([`todo.md`](todo.md#a-large-item-is-built-in-lanes)). Both need git — one for
a diff to hand over, the other for a copy of the tree to work in — and outside
a repository the run reads and builds in its own turn instead, with the step
label saying so.

Everything else is unchanged — shhh runs the verification, shhh makes the
commit, and only paths the run itself changed are staged. A write-up's
*Sources* block is built from what each stage's own process said it read, in
the transcript field above, and never from the write-up's prose
([`todo.md`](todo.md#a-write-up-says-what-it-read)).

**A sprint is one thing in the record and one thing in the store.** The runner
opens a session row of its own and every stage's row hangs under it, so a
night of work is a tree that can be priced by item and by stage rather than
dozens of runs nothing relates
([`sessions-and-memory.md`](sessions-and-memory.md#a-sprint-is-one-tree)). And
the conversations those stages saved are taken away once the item has gone
through, and kept whole where it stopped, because the saved-chat list is where
a person's own work lives and a night of runs must not bury it.

The status is the run's own ending: `0` for an item that finished, `7` for one
that blocked. A sprint stops on the first block, so `7` from `--all` means the
list was not finished and the item that stopped it says why. A sprint that
dies with its process leaves a checkpoint, and the same command picks it up
([`todo.md`](todo.md#a-sprint-is-runs-with-a-session-between-them)).

## Related

- [`todo.md`](todo.md) — the backlog itself, and what a run does with an item
- [`coding-agent.md`](coding-agent.md) — the loop behind it, the round cap,
  and the checks it closes on
- [`sessions-and-memory.md`](sessions-and-memory.md) — the slot a run leaves
  behind, and the record it writes
- [`approvals-and-safety.md`](approvals-and-safety.md) — what policy will and
  will not allow where nobody can be asked
