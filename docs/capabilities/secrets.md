# Secrets

A secret is a value the session may use and the model may never see: an API
key for the service being debugged, a database password, a token a script
needs. The model is told the secret's name and how to use it; the value goes
into every command the model runs, and comes out of everything the model
reads.

Secrets exist because the useful debugging session and the leak are the same
session. "Call the API with my key and tell me why it 400s" is exactly the
kind of thing the agent is for, and the obvious way to do it — paste the key
into the chat — puts it in the conversation, the provider's logs, the saved
session and the scrollback. Pretending the model does not need the key
means the user runs the commands by hand and pastes the output back, which
is the work the agent was supposed to do. The secret is how the key is
present without being visible.

## A secret is an environment variable

The model reaches a secret one way: as an environment variable of the
secret's name, in every command it runs. `curl -H "Authorization: Bearer
$API_KEY"`, `os.environ["API_KEY"]` in a script a command runs, `.env`-style
tooling that reads the process environment — all of it works, because that
is where the value is.

The variable is the deterministic form. The model is not offered a
substitution syntax to write into tool arguments, because a value
substituted into a `write_file` call is a value on disk in plain text, and
the file it landed in is one `read_file` away. An environment variable is
present only while the command runs and leaves nothing behind unless the
command itself writes it somewhere — and if it does, the scrub still applies
to whatever reads it back.

Every path a command takes carries the variable: plain, with live output,
contained under the OS mechanism, inside a disposable container (where the
name is passed explicitly, because a sandbox container starts with no host
environment at all), in a sub-agent's worktree, and in a long-running
process the model starts. A model-supplied variable of the same name cannot
shadow a secret in any of them. A path that missed the variable would fail
as "unset", the model would conclude the name was wrong, and the diagnosis
would go somewhere unhelpful.

## The value is scrubbed at every door

Nothing the model reads may contain a value. The scrub runs on every tool
result, every command's output — including the live tail on screen, because
the screen is the scrollback and the copy buffer — every message on its way
into the conversation, and every request on its way to a provider. The
conversation is the thing that gets saved, resumed, compacted and shown, so
it is scrubbed as it is written; the request is scrubbed again as it leaves,
because a resumed session or a front-end's own stream is a path around the
first door. Sub-agents have the same scrub on their own conversations.

A bounded request that is not a conversation is a door as well. Drafting a
toolchain declaration reads the checkout's build files and CI workflows, and a
workflow is exactly where an inline token sits; reading a session into
backlog items sends the backlog's titles and what was typed; drafting an
agent profile sends the brief and every note typed at it. Each passes its
whole text through the same scrub once, before the request is built.

Scrubbing at the executor rather than at one tool is deliberate. The command
that prints the key is the obvious case; `read_file` on the `.env` it lives
in, a web fetch that returns the page it was posted to, and a process
tool's log are the same leak through a different tool.

The copies that outlive the turn are scrubbed where they are written rather
than where they are read. The evidence store keeps the full original of a
reduced result as a file for a week, a long-running process spools its
output into the same store, a quality check's whole output is kept there
too, and a fetched page is cached on disk for the hour a second read of it
would cost a request; all four pass the scrub on the way in, so the spool,
the excerpt on screen and the buffer the model pages back hold the same
clean text. A value the model never saw but the disk kept is the leak that
lasts longest, and it is the one nothing on screen would report.

The record of what each turn changed is the one copy that is not scrubbed. It
holds each changed file as it was, because undo puts that content back and a
scrubbed copy would leave a placeholder in the person's own file. The model
never reads it, and it lives as long as its conversation does. A file the
person keeps a value in, a project's `.env`, can therefore sit in it until
the conversation's window prunes it.

The cached page is the one written from the deepest place — the fetcher
writes it before anything has read the page, so it is under every other
door. What is scrubbed there is the address as well as the text: a URL
carries whatever was put in its query string, and a token in one is a
secret written down twice.

A check is the least obvious of the three, because it is not a tool result
at all: it is the project's own linter or test command, and it runs with
shhh's own environment so that it can find its toolchain — which is the
same environment the values were loaded from. A check that echoes what it
was configured with prints them. Giving the checks a bare environment would
close that too, and would break every check that needs `PATH`; the vault
already answers this question, and its answer is that the value may be in
the process and the disk must not keep it.

What is scrubbed is more than the value. The base64, hex and URL-escaped
forms of it are replaced too, because `echo $KEY | base64` is the first
thing a model tries when told it cannot see something, and a fragment of the
value eight bytes or longer is replaced on its own, because `cut -c1-20`
prints a prefix, a wrapped terminal splits a token over two lines, and half
a key is still a key. What replaces it names the secret — `[secret:API_KEY]`
— so the model can tell that the key was there and was used, rather than
reading a blank as a failure and debugging the wrong thing.

The scrub is a pattern over text, and that is its limit. A value transformed
some other way — reversed, run through a cipher, printed one character per
line — is not recognised, and a value shorter than the fragment length is
only ever matched whole. The scrub keeps a model that is doing its job from
seeing the key by accident; it is not a proof against a model that has
decided to exfiltrate one. That is what approval is for: the command that
sends the key somewhere new is a command, and it is shown before it runs.

## The shapes it knows without being told

A secret has to be declared before it can be hidden by value, and the leak
that actually happens is the one nobody saw coming: a key sitting in a config
file the model reads, a bearer token in an API response, a private key printed
by a script that was only meant to check it exists. None of those were
declared, so none of them are values the vault can look for.

What they have instead is a shape. The credential families worth recognising
carry their own markers, because the services that issue them wanted them
findable in a leaked repository as much as anyone: AWS access keys begin
`AKIA` or `ASIA` and are twenty characters, every GitHub token issued since
2021 carries a prefix, GitLab's begin `glpat-`, Slack's begin `xox` or
`xapp-`, a private key is delimited by its own `BEGIN` and `END` lines, and a
JWT starts with a base64 JSON object. The API keys a coding session actually
meets are here for the same reason — `sk-ant-` for Anthropic (shhh's own
provider key included), `sk-` and `sk-proj-` for OpenAI, `AIza` for Google,
`sk_live_` and `rk_live_` for Stripe, `npm_` for npm, `SG.` for SendGrid —
because a key sitting in a project's `.env` is a key the model reads out loud.
Text matching one of those is replaced with `[redacted:aws-access-key]`,
`[redacted:anthropic-key]` and so on — the kind, because nothing at this point
knows whose credential it was.

Two of them need more than a prefix. `sk-` is three characters and also how a
kebab-case name starts, so length and alphabet do the work the marker cannot:
the bare form is `sk-` and then thirty-two or more characters with no hyphen
among them, which `sk-lint-rules-for-the-whole-repository` is not. And a token
nobody prefixed still has to travel in an `Authorization` header, so `Bearer`
followed by a long unbroken run is read as a credential and redacted along
with the word. That one is applied last, so a bearer token that is also a JWT
still comes back `[redacted:jwt]`, which tells the reader more.

The pass runs after the vault's own and never instead of it. A declared value
that also looks like a GitHub token comes out as `[secret:GITHUB_TOKEN]`, not
`[redacted:github-token]`, because the name is what lets the reader tell which
of their secrets was used; a session with nothing declared still gets the
shapes.

The table is small on purpose, and every entry in it is a marker the issuer
put there rather than a guess at how random a string looks. A pattern loose
enough to catch an unmarked secret is a pattern that redacts ordinary text,
and the cost of that lands somewhere unhelpful: a JWT is three base64 runs
separated by dots, which is also the shape of a Go import path and of a
version number, so the header prefix is required and `github.com/owner/repo`
survives. Text taken out of a build error is a model debugging something it
cannot read.

This is text matching with the same limit the rest of the scrub has. A
credential with no marker — a bare hex API key, a password — is not
recognised, and neither is a private key whose closing line never arrived
because the output was cut. Redaction is a floor under the accidents, not a
guarantee about a determined leak.

## A secret does not get committed

The scrub keeps a value out of what the model reads; it cannot keep one out of
what the model writes. A key the model put into a `.env`, a test or a script is
on disk in the clear, and the commit at the end of the turn is the one act that
cannot be taken back — once it is in history it is in every clone and every
push after it. So every commit shhh makes reads its own diff first, with the
same table of shapes.

**What is read is the lines the commit adds**, file by file: the file as it
will be committed against the same file before it, and a line counts as added
when the file did not already hold it. A credential that was already in
history is not this commit's to refuse, and a commit that refused every file
carrying an old one would refuse every commit in that repository until somebody
rewrote history — which is not a change a commit card can ask for.

**What is drawn is the kind and the line, never the value.** The commit card
gains a `secrets` field after `hooks` — `1 github token · config/dev.env:12` —
in the warning colour the classifier's refusal is drawn in, and pressing enter
on it is refused with `a secret is in the diff — remove it, or commit it on
purpose with [!]`. The same refusal stops the commit a backlog run ends with,
the unattended runner's, and the model's own through the write tool, whose
result names the kind, file and line so the model can take the value out and
stage the file again. Nothing that records the finding — the card, the
refusal, the receipt — ever holds the value, because each of them is a place
it would be copied to.

**The override is the person's and nobody else's.** While a finding stands,
the card offers `[!] commit with the secret — it stays in history`: one press,
recorded as the person's own allow, and the turn's receipt says `committed
with 1 secret, on your say` for as long as the row is there. The model has no
way past the refusal and neither does a run with nobody in front of it; they
stop, and the person decides.

**A fixture is not a leak.** A scrub's own tests, a documented example key and
a recorded API response carry credential shapes on purpose, so a checkout lists
them in `commit.secret_ignore`: path globs read the way an ignore file reads
one, a bare name matching any segment of the path and a name with a slash
matching from the root. A shape in a file the list names is still drawn on the
card, dim, and does not refuse the commit.

The limit is the table's: a credential with no marker is not recognised here
either, and a commit is read only where shhh makes it — a commit typed in a
shell of the person's own is theirs.

## The names that do not travel

The other half is by name, and it happens before the command runs rather than
after it. A developer's machine exports credentials the session was never
told about, and a command the model runs inherits all of them by default —
which means the model can read any of them, and any of them can be sent
somewhere by a script it wrote. `secrets.env_mask`, on unless turned off,
takes the variables whose names end in `_KEY`, `_SECRET` or `_TOKEN` out of
the environment every assistant command inherits.

The same mask covers the other program shhh starts on the person's machine,
a stdio MCP server, under a key of its own
([`mcp.md`](mcp.md#a-server-sees-the-masked-environment)).

A secret the user declared is exempt: `secrets.env` and `--secret` name the
credentials that were meant to be lent, and those are put back by name after
the mask has run. Three suffixes and not a cleverer rule, because the mask has
to be explainable in one sentence both to the person turning it off and to the
model that just found a variable unset — which is why the system prompt says
the mask is there. Unset with no explanation looks exactly like a machine that
was never configured, and the model would go and fix the wrong thing.

### A masked variable is asked for by name

Knowing why a variable is unset is half of it; the other half is what the
model does next. Left to itself it asks for the value — "paste your
`GITHUB_TOKEN` and I'll set it" — and a person who does puts the credential
into the conversation, where it is sent to the provider with every request
after it. That is the one outcome the vault exists to prevent, reached by the
most helpful-sounding sentence available.

So the prompt names the way through and forbids the other one. In a session
with somebody at the keyboard, the model names the variable and asks for
`/secret set NAME`, which reads the value from the person's own environment
and hands it to commands without showing it to anyone. A `-p` run, a served
session and a sub-agent have nobody who can answer that, so they name the
variable in what they report and it is declared before the work is run again.
Neither asks for the value.

The long-running processes the model starts never had the problem: the process
tool builds its child's environment from nothing, naming `PATH` and `HOME`,
and the session's declared secrets are handed to it explicitly.

The mask is not containment. It reduces what a command can pick up by
accident; a command that reads `~/.aws/credentials` is reading a file, and
that is a question for what a command may reach and for the approval in front
of it.

## Where a value comes from

Values come from the environment, or from the user's hands, and never from
a file shhh owns. Config names secrets — `secrets.env` lists variables to
declare in every session — and reads their values from the environment at
start, because a config file is read by more things than shhh and a token in
it is a token in a backup. A variable the config names and the environment
lacks is a warning and not a secret: config is standing policy, and a
laptop without the variable set should still open a session.

The provider's own key and the search backend's key are written the same
way. `provider.api_key_env` and `web.search_api_key_env` name a variable and
the value is read from the environment at start, which is what makes the
file safe to keep in a dotfiles repository and safe to hand to somebody
debugging a setup. The named variable is read ahead of the older
`provider.api_key` and `web.search_api_key`, which hold the key itself and
stay for one release; a variable that is named and not exported resolves to
nothing rather than falling back to the key beside it, because a session
that quietly kept working off the copy is a session that never tells you the
move did not take.

`shhh doctor` warns on a file that holds a key, in the words of what that
costs — the file is a copy of the key, and so is every backup and clone of
it — with the export and the `config set` under it. `shhh config` and `shhh
config list` show a variable-naming key as the name and whether this machine
exports it, which is the half of the answer the file cannot give.

The first-run card keeps first run one paste long and still prefers the
name. A key pasted into it that is already exported under one of the
variables the dialects read is saved as that variable's name, because
somebody who exported a key and then pasted the same key meant one
credential and not two. A key that is nowhere else is written as itself —
refusing would be turning a first run into an errand — and the card says on
one line that the file now holds it and which variable to move it to.

`--secret NAME` on `shhh chat` and `shhh code` declares one for this run,
reading it from the environment; unlike config, a name the environment
lacks is an error, because the user asked for it here and now. `--secret
NAME=value` gives the value on the command line, which the shell's history
and every process listing will remember — the form to prefer is the bare
name. On `shhh chat`, which runs no command, there is no `$NAME` to hand a
value to, so the declaration only keeps the value out of what the model reads
and what the session saves, and its help says so.

`/secret set NAME` in a session does the same mid-conversation, and it is
the form that matters most: the model has just asked for a key it does not
have, and the answer is one command away rather than a restart. A secret
added this way is announced to the model as a user message, because the
system prompt that named the others was written before this one existed
and the model has no other way to learn the name. The announcement goes with
the conversation it was made in, so a new session — `/new`, or the pressure
card's — names the secrets in its system prompt as the vault stands, not as
it stood at launch. `/secret set NAME=value`
is accepted and kept out of input recall, so an up-arrow never puts the
value back on screen. `/secret forget NAME` removes one; what was already
scrubbed stays scrubbed, since the placeholders in the conversation are
only text.

The model is told what is there. The system prompt carries the names, the
one way to use them, and what the placeholder means — never a value, never a
length, never a prefix that would narrow a guess.

## Related

- [`approvals-and-safety.md`](approvals-and-safety.md) — the command that
  would send a secret somewhere is still a command, and is still shown
- [`containment.md`](containment.md) — what a command holding the value can
  reach
- [`configuration.md`](configuration.md) — where `secrets.env` lives
