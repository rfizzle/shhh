# MCP servers

The Model Context Protocol is how a tool that lives outside shhh — an
issue tracker, a documentation index, a database, a vendor's API — is
offered to a model as a set of callable tools with schemas. A server speaks
the protocol; a client connects, asks what the server has, and calls it.
shhh is a client. A session connects the servers the person defined, and
their tools join the toolset beside the file tools and the web, named for
where they came from.

Servers exist here because the useful tool for a job is often one nobody
would build into a shell assistant: the model that can read the ticket it is
fixing, or search the documentation of the framework it is using, wastes
fewer rounds guessing. The protocol is the way to give it that without
writing a tool per service.

## shhh speaks the protocol and nothing else

A server is a command to spawn or a URL to reach. shhh starts the command
and talks over its pipes, or sends requests to the URL with the headers it
was told to send. That is the whole of what it does, and it says all of the
protocol a client can be asked for: a server offers tools, prompts and
resources, and taking only the tools would leave the person pasting by hand
what the server was willing to write, and the model guessing at a document
the server was willing to hand over.

What it does not offer back is anything the server asks *of* it. Roots,
sampling and elicitation are requests to the client, shhh answers none of
them, and a handshake that advertised one would invite a request it would
drop.

What it deliberately does not do is authorise. A remote server that wants a
login — a browser redirect, a token exchange, a refresh — gets it from the
forwarder the person put in front of it: a local process that speaks stdio
to shhh and carries the authorisation on the other side. The forwarders
exist, they are what every other client uses, and a login flow inside shhh
would be a second implementation of one that already works, with its own
bugs, its own token cache and its own way of going stale. A server that
answers a request with "log in first" is reported as a server that did not
connect, with the way through named: a token sent with `shhh mcp add
--header`, or a local proxy that holds the session. A sign-in flow of its own
is not in 1.0.

The same rule gives the session's secrets one shape. A token goes in a
header or an environment variable as a reference to the environment, and
shhh sends what it resolved. It never learns what a token is for.

## Where a server is defined

A person's servers are their own: a section per server in the config file,
or a JSON catalog beside it in the shape every MCP client documents, so a
definition pasted from a vendor's README works as it is. A project's servers
travel with the checkout, in the same JSON shape, at the repository root or
under the project's own directory. A project definition shadows the
person's of the same name, the precedence every other harness applies and
what a person means when they copy a shared definition into a checkout to
change it.

`shhh mcp add <name>` writes a definition to the config file and `shhh mcp
remove <name>` takes it out. `--url` gives a remote server's endpoint, or a
command follows `--` for a local one; `--type` says stdio, http or sse where
it cannot be inferred. `--env Name=Value` adds to a stdio server's
environment and `--header Name=Value` is sent on every request, a token
referenced as `${VAR}`. `--disabled` writes the definition and starts
nothing, and `--read-only` is the person's statement that nothing the server
does needs an answer.

A definition that cannot be read is a line in the listing, never a reason
the session does not start. The rule is the skills catalog's, for the same
reason: a project file arrived with a clone, and the person opening the
session may not have written it.

A server's name has to survive being the head of every tool name the model
sees, so it is lowercase letters, digits and dashes and no longer than a
prefix can afford to be. A vendor's snippet does not know that: it was
written for clients whose names are labels, and it is titled
`Framelink Figma MCP`. In a JSON catalog such a name is normalised —
lowercased, the rest turned to dashes, cut to length — and the listing says
both spellings, because the promise is that a pasted snippet works as it is
and a server quietly answering to a name nobody wrote is worse than one that
does not start. In the person's own config file the name is a table header
they wrote and will read the refusal about, so it is refused rather than
changed: a heading silently meaning something else is a key they cannot find
again.

## A value in the file is a value in a backup

A definition names a token by reference — `${NAME}` — and the value comes
from the environment when the session starts. The config file is read by
more things than shhh, is synced and backed up, and is pasted into issues;
a token in it is a token in all of those places. The command that writes a
definition refuses a value that looks like a credential and says how to
write it instead.

A reference to a variable that is not set keeps the server from starting,
and the listing says which variable. The alternative — sending the header
with nothing after the word — fails at the far end, a round later, in the
server's words rather than shhh's.

## A server sees the masked environment

A stdio server is a program shhh starts on the person's machine, and it used
to be the one such program handed more than the commands the model runs get:
a command the model runs inherits the environment with the credential-shaped
names taken out of it, while an `npx` server installed from a README
inherited every one of them. The mask that covers the one now covers the
other. A server starts with the variables whose names end in `_KEY`,
`_SECRET` or `_TOKEN` withheld, plus whatever it declared.

Declaring is the `${NAME}` reference the design already asks for. A server
that needs a token names it in its own `env`, the value is read from the
environment at startup, and it is put back after the mask has run — the same
exemption a declared secret gets on the model's own commands. Without that,
the reference would be decorative: a server handed everything has no reason
to say what it needs.

The breakage is loud on purpose. A server that needed a variable nobody
declared fails to start, which is a row in the listing, and `shhh mcp show`
names what was withheld — so a server that works in a shell and not here is
one look rather than a bisect. `mcp.env_mask` turns it off for a vendor
snippet the person trusts. It is a key of its own rather than
`secrets.env_mask` read twice, because lending your credentials to commands
you watch the model run is not the same decision as lending them to a
program that arrived with a README.

Nothing is withheld from a remote server: shhh starts no process for one,
and what it sends is the headers the definition names.

## A checkout cannot start a process

A server definition in a project file is an instruction to run a command on
the person's machine, and it arrived with a clone. So a project server is not
started until the person has trusted the checkout it came with. The listing
shows it as waiting, says why, and offers the answer on the row. Once given,
the answer holds: an edit to the definition — a different command, a server
added — starts what the file now says, and the next session names `MCP
servers` among what changed, once, so a pull that rewrote a command line is
said rather than refused.

One answer rather than one per server, because a definition file is not the
only thing in a repository that runs as the person who cloned it: the skills,
the agent profiles and the quality suites do too, and being asked five times
about one clone teaches nobody anything the first question did not. What
that answer covers, where it is kept, and why the instruction files are
outside it are in
[`approvals-and-safety.md`](approvals-and-safety.md#a-checkout-declares-what-it-runs).

Trust granted in a session takes effect in the next one: the prompt that
names the servers was built when the session started, and a server that
joined without being named would be one the model does not know how to use.

## A server cannot vouch for itself

The protocol lets a server annotate a tool as read-only, or as
non-destructive. shhh reads the annotations, shows them, and grants nothing
from them. A server is a program somebody else wrote, often reached over a
network, and the only thing an annotation proves is that the server said
so. The specification itself says a client must not make decisions on
them from an untrusted server, and no server is trusted in that sense.

What decides is the person's word. A server marked read-only in their own
configuration runs the way a file read does, without asking. A project
file cannot mark its own server read-only; the word is ignored there and the
listing says so. This is the skills rule again — nothing in a repository can
pre-approve anything — applied to the one place a repository could try.

The same rule shapes how a server's own prose reaches the model. The
protocol lets a server send instructions at the handshake, and they go into
the request beside the person's own: they are the one thing a tool schema
cannot carry, and dropping them would leave the model guessing at a server
that told it how to be used. So they are quoted, under a line saying whose
words they are — a claim from the far end, not an instruction from the user
— and they are bounded, per server, by a fixed number of bytes. Unbounded,
a server that answers the handshake with its README owns the top of every
request for the rest of the session and pays for it out of the person's
context. The list of resources under it is bounded the same way, with a
count of what was left out and the reminder that the resource tool reads
any uri, listed or not. Both cuts read nothing but that one server's own
catalog, so the opening a session repeats every round does not move because
a different server changed.

## A prompt is a command

A server's prompts are the file-defined commands shhh does not have. Each
one is `/<server>:<prompt>` in a session: typing it asks the server to fill
the prompt in and starts a turn on what comes back, exactly as if the person
had typed the text themselves. The arguments the prompt declares complete
from the menu the way every other command's do, written `name=value`,
because the protocol describes an argument by name and prose rather than by
a schema and there is nothing else to offer.

A prompt is the person's turn and not the model's call, which is why it is
a command and not a tool, and why nothing about it is gated: they typed the
command, and the turn it starts is theirs. The transcript shows the command
they typed rather than the page the server wrote, the way an activated
skill's row does. It is also why the model is not told the prompts exist —
offering it something it has no way to invoke would cost a round to find
that out.

## A resource is a read

A server's resources are documents it will hand over: a file, a ticket, a
page of an index. One tool reads all of them — `mcp_resource`, a URI in and
the content out — and it runs the way `read_file` runs, without a card, in
every mode.

That is a decision about what a read is, not a concession to a server. A
resource read returns what the server holds and changes nothing, so it is a
read on the same terms a file read is; a server's annotation cannot promote
it, and the resources of a server the person did *not* mark read-only are
still reads, because the read-only mark answers "may this server act without
asking", and reading is not acting. Bytes that are not text come back as the
one-line notice a binary gets everywhere else here, saying what was left out
and how big it was.

There is one tool rather than one per server because a URI already says
where it lives, and because a tool per server would put the read behind
whichever tier that server's calls sit in — which is the thing this section
says it is not.

## A server may change what it offers

A server can say its lists have changed, and shhh listens: the new catalog
is fetched in the background and swapped in at a round boundary. Never
mid-round — a catalog that moved between a call and its result would change
what the result was an answer to.

What the swap reaches is everything read at the moment it is used: the
commands the person can type, the listings, and where a uri is looked up.
What it does not reach is anything the model was *told* about a server that
was already there — the tools it was offered and the block naming the
resources went into the request when the server joined, and neither is
taken back mid-session. So a prompt a server adds is typable on the next
line, and a resource it adds is the model's from the next session.

A server that answers after the session opened is the one thing that does
move what the model was told, and it moves it once, at a turn boundary:
from the turn after the server answers, its tools are in the request, the
block naming the servers names it, and the toolbox says what it brought —
together, because a block naming a server whose tools are not in the request,
or a toolbox written before the last registration, is the model told about a
tool it cannot reach. Never inside a round, and never from a list a join is
halfway through: the request reads the servers' tools as they stood at the
boundary. While every server is still starting the block is absent, because
a server the model is told about and cannot reach is a tool it will try to
call. A server's tools joining rewrites the prompt's prefix, so each one that
joins after the first request costs one cache rewrite; the transcript says it
joined, at the line that starts the turn. A child spawned before the join
keeps the servers it was handed, and the next child is handed the new one.

## A large server is taken in part

Some servers are catalogues. Ninety tools is not unusual for one that fronts
a whole product, and every one of them is a name and a JSON schema in the
prefix of every request for the life of the session — thousands of tokens
the person pays for on every round, and ninety more things for the model to
choose between when it wanted three.

So a definition may name the tools to register, by the names the server
itself uses, and everything it did not name stays off the session. The
selection is static: it is written where the definition is and does not
change while the session runs, which is the rule a server's own list of
tools already obeys — a session that could gain or lose a tool mid-turn is
one where a round's result belongs to a toolset that no longer exists. Because
it is applied in one place, everything downstream agrees: the tools the model
is offered, the ones that need an answer before they run, the one a card
previews and the one a call dispatches to are the same set, and a tool left
out cannot be reached by naming it.

What is left out is said rather than hidden. The listing's row counts the
tools registered and how many were not, and asking about the server alone
prints the whole catalog with the unregistered ones marked, which is where a
person reads a large server to decide what to name. A selection that matches
nothing therefore reads as a server with no tools and ninety outside it,
which is what a mistyped name looks like.

## A call is a command unless you said otherwise

A tool on a server the person did not mark read-only needs an answer before
it runs, in every mode that asks for one: it is a request to something shhh
cannot see the far side of, and a call that creates an issue or sends a
message is an act like a command, not a read like a file. The card says
where the call goes — a process on this machine, or a host the request
leaves for — what leaves with it, and what comes back. Auto mode asks its
classifier; plan mode refuses. The transcript draws the call with its own
glyph and the mutation rail, because shhh assumes the far end wrote
something, the way it assumes a command did.

A call on a read-only server is a read, and draws as one.

## What a conversation may reach

A conversation changes nothing, so it connects only the servers the person
marked read-only; the rest are listed as left out and the listing says why.
A child agent, which has no card to ask on, is handed the same read-only
servers and nothing else — the rule that already gives children the skills
catalog and the notebook, because a read is a read whatever the child's
tier.

That "nothing else" covers resources too. A resource read is a read, so a
child gets the tool; what it reaches through it is the read-only servers,
because the boundary a child was given is a set of servers and not a set of
verbs, and a URI learned from its task text must not be the way around it.

## A server that did not answer is a row

Every server starts connecting when the session starts, all of them at once,
each under its own timeout. The session somebody is watching does not wait
for any of them — not even the first message waits: a server with a cold
`npx` cache can take a minute and a half, and a session that opened only when
its slowest server had answered made every prompt pay for somebody else's
uptime. Its rail says what each one is doing instead: starting, with the
seconds it has been at it, then up or error the moment its connect ends. Its
tools reach the model at the next turn boundary
([a server may change what it offers](#a-server-may-change-what-it-offers)),
and the transcript says so there in one line. A server a second from
answering when the first message is sent costs one cache rewrite when it
joins, which is cheaper than a first send that pauses. The line for one
whose bound ran out carries the bound and the key that raises it — `mcp: tracker: did not start (no answer within 20s —
timeout_seconds) — its tools are not in this session`, or
`mcp.startup_timeout_seconds` where the session's own bound set it — and a
server that answered and then stopped answering before that boundary took it
gets a did-not-start line too, since it never joined. A run nobody watches —
a scripted run, a served session — waits for its servers before its first
round, because a first round without their tools is a worse answer nobody can
see was worse.

One that did not answer — did not start, listed no tools, asked for a login,
timed out — is a line at the next turn boundary (or, in a run that waited,
before it starts), and a row on the screen `/mcp` opens beside every other
place the session's tools came from, with what it costs and what would fix
it, and the session goes on without it. A failed server that stopped the
session would make the model's tools hostage to somebody else's uptime; a
failed server that was silently left out would be a tool the model was
told about and cannot reach.

The same listing is a command of its own, re-cut from the doctor screen:
one row per server, the transport as the verb, what it reaches, how many
tools it offers, and, for one that did not connect, the reason and the fix
on the row — including the offer to trust a project server that is waiting
on the person. Asking about one server alone prints what it said about
itself and everything it offers: its tools, its prompts as the commands they
became, and its resources by uri.

## A slow connect is said when it is paid

A server that connects is not a row, but in a run that waits for its servers
one that took more than five seconds to is a line before the run starts — the
session somebody watches waits for none, and its rail shows the seconds as
they pass — with its time and the two keys that
bound it, `mcp.startup_timeout_seconds` and `timeout_seconds` under the
server's own table: a server that costs ninety seconds before every prompt is
found on the next launch, not in a table weeks later. The line is a function
of the settled connect, so any surface that has one can say it. The record's
startup reading ranks the same servers across a window
([`sessions-and-memory.md#startup-and-waits-are-timed`](sessions-and-memory.md#startup-and-waits-are-timed)).

## A server that dies is noticed

A server that answered the handshake can still go: the process crashes, the
package the person is developing is rebuilt underneath it, the machine at the
far end of a remote transport goes away. What happens next used to be the
worst version of it — the model calls a tool of that server, waits, gets a
transport error it cannot read anything into, and calls it again, which costs
a round each time and, for a server nobody marked read-only, an approval card
in front of a person who has no idea why they are being asked.

So the first request that meets a dead transport marks the server, and every
request after it is answered on the spot without touching the pipe. What the
model reads is not the transport's words but what to do about them: the
server is no longer running, its tools are unavailable for the rest of this
session, do what you can without them and say what could not be done.

The distinction that decides this is the protocol's own and never a reading
of a message. A live server that dislikes a request answers with an error,
and a tool that fails is a result that says so — both mean the server is
there. What marks a server is a transport that will not carry another
request.

Nothing reconnects. A server that died mid-session took its state with it,
and a session that quietly started a second process would be answering with a
different server than the one the person configured; the next session starts
it again. The tools stay registered for the same kind of reason a catalog
never shrinks mid-session: the model was told about them, and a name that
simply vanished would come back as an unknown tool instead of the sentence
that says what happened.

The session says so once, at the next round boundary: the server's row in the
rail greys out with the tools it took with it, the listing's row carries the
reason, and a line joins the transcript beside the ones a server that never
started at all would have printed. Once, and not at every boundary after
that — a notice nobody can act on is wallpaper.

## A server is given a second to leave

Quitting closes every server together, not one after another. A stdio server
is told to go the way the protocol says: its stdin is closed. One that ignores
that is sent SIGTERM a second later, and killed a second after that, so the
longest a server can hold the quit is about two seconds, however many there
are. A grandchild that kept the server's stderr open cannot stretch the wait
past that. A remote server has no process of ours to end; its session is
simply closed.

## A call that hangs can be given up

A call to a server is the one request in a session that nothing else can
stop. The model asks for a tool by name and arguments; there is no context
travelling with it to cancel, so a server that accepts a call and then never
answers holds the turn for as long as the bound allows, with the interrupt
doing nothing.

Two things end it. Every call runs under a timeout — the session's
`call_timeout_seconds`, or a number written against the one server that is
genuinely slow — and what comes back names the server, the tool and the bound
it passed, because "the context was cancelled" tells a model nothing it can
act on and tells the person reading the transcript less. And the turn's own
cancel reaches every call in flight: pressing the interrupt gives them up
where it gives up a paced fetch's wait, rather than leaving the session to
sit out a timeout for an answer nobody is waiting for any more.

Neither marks the server. A call this session gave up on says nothing about
whether the server is still there, so the next one is tried the ordinary way.

## Related

- [`skills.md`](skills.md) — the same leniency about files, the same rule
  that a checkout grants nothing
- [`approvals-and-safety.md`](approvals-and-safety.md) — the tiers a server
  call is placed in
- [`chat.md`](chat.md) — why a conversation takes only read-only servers
- [`secrets.md`](secrets.md) — how a token stays out of the file and the
  transcript
