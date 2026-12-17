# Skills

A skill is a folder of instructions for one kind of task: a `SKILL.md` that
says what the skill is for and how to do it, and beside it whatever scripts,
references and templates the instructions point at. The format is the Agent
Skills specification, so a skill written for any other coding harness works
here as it is, and one written here works there.

Skills exist because the useful instructions for a task are often long, and
most of them are irrelevant to most sessions. A project's documentation
conventions are two pages that matter when a comment is being written and
never otherwise. Put in the system prompt they cost every turn; left in a
document the model has to be told about, they are followed when someone
remembers. A skill is the middle: always announced, loaded when it applies.

## A skill is read in three tiers

Every skill costs the session a line — its name and what it is for — from
the first turn. That is the whole catalog, and it is how the model knows the
skill exists. When a task matches, the skill's full instructions enter the
conversation, once, and the files beside them are listed but not read; the
model opens the one the instructions send it to, with the file tools it
already has.

The tiers are the reason the mechanism scales. Twenty skills are twenty
lines until one is needed, not twenty documents.

What has been activated stays. Context trimming elides old tool results on
the assumption that they were consumed when they arrived, and a skill's
instructions are the one result that assumption is wrong about: they are
guidance for the rest of the session, and the failure of losing them is
silent — the model just stops doing what the skill said, and nothing on
screen says why. A compacted conversation is a different matter: the summary
replaces everything, the catalog is still in the prompt, and the model can
load the skill again.

## Where skills live

A project's skills travel with the checkout, under `.shhh/skills/`, or the
cross-harness `.agents/skills/` and `.claude/skills/`, at the checkout's root
— the nearest directory holding `.shhh/`, else the repository root. Those three
are what trust covers, so a skills directory in a package between the working
directory and the root is not loaded and is named once, on the start screen
and the doctor's trust row; the root's skills still load
([`approvals-and-safety.md`](approvals-and-safety.md#a-link-loads-only-into-what-trust-covers)).
A package in a monorepo that wants skills of its own gives itself a `.shhh/`
directory, which makes it the root for a session opened inside it, trusted on
its own. A user's skills live in the same three names beside the config file
and in the home directory, and apply to every project.

The project half of that search is not read at all until the checkout has
been trusted, once, as a whole
([`approvals-and-safety.md`](approvals-and-safety.md#a-checkout-declares-what-it-runs)).
A user's own skills are read either way, and the start screen names what was
withheld — a session quietly missing the skills a repository ships is one
whose behaviour nobody can account for.

A project skill shadows a user skill of the same name. That is the
precedence every other harness applies, and it is what a user means when
they copy a shared skill into a checkout and change it.

A skill that cannot be loaded is a diagnostic, not a failure of the session:
a `SKILL.md` with no description is skipped and named, a name that does not
match its folder is loaded and warned about. This is the opposite of the
rule for agent profiles, where a broken file stops the session, and the
difference is who wrote the file. A profile is the user's own configuration,
and a spawn with the wrong tools is a real risk. A skill is often somebody
else's, arrived with a clone, and a strict reader would reject skills that
every other harness accepts — the value of a shared format is being lenient
about the same things.

## shhh carries skills of its own

The binary carries a few skills about shhh itself: how to write a checkout's
quality gate, what belongs in its `.shhh/` directory, its global
configuration, and what shhh is and where it keeps things. A model asked to
set shhh up in a project knows nothing of shhh's own files, and without them
it searches the disk for an example or guesses at a shape. With them it
learns shhh the way it learns anything else: the list line stands in every
session, and the instructions arrive only when the task needs them, written
for this version of shhh. The quality gate's refusal for a checkout that has
no gate names the skill, so the model asked to add one is pointed at it at
the moment it needs it.

They are several narrow skills rather than one broad one because the list
line is the standing cost and the body is paid only on a match: a skill
about the gate is not loaded to answer a question about wordings. Each body
says what to do, with the commands and the file shapes, and is checked
against the code it describes, so the shape the model is taught is the one
that loads; why the gate works as it does stays in these documents. The two
about shhh as a whole, `shhh-global-config` and `shhh-about`, keep one rule
that stops them going stale: a value that differs between machines, such as a
path, a default or which provider is in use, is never written in the body,
which points at the command that prints it (`shhh config get`, `shhh config
list`, `shhh doctor --table`) instead.

They load whether or not the checkout is trusted, because they are the
binary's and not the repository's, and they list after every skill found on
disk. A skill of the same name in a project or in your own skills
directories replaces the built-in, the way a wording file replaces its
built-in text, and `shhh skills` notes the one it replaced. `shhh skills show
<name>` prints a skill's frontmatter, its location and its bundled files.

## The user can activate one too

The model decides a skill applies by reading the catalog. The user can decide
it first, naming the skill as a command with the task after it, and the
model receives exactly what it would have loaded itself, with the task in
its light. The transcript shows the command, not the two pages behind it:
those are the model's to read, and they were not what the user said.

## A skill cannot grant itself anything

The specification lets a skill list the tools it expects to be pre-approved.
shhh reads the field and shows it, and grants nothing from it. A skill is a
file in a checkout, and a file in a checkout is not a place a permission can
come from — the same clone that brings a skill could bring one that approves
the command it was written to run. What runs without asking is decided by
the mode, the grants and the allowlist, all of which the user set, and by
nothing a repository can add to. The checkout's skills are not even read
until the user has answered for the checkout. See
[`approvals-and-safety.md`](approvals-and-safety.md#a-checkout-declares-what-it-runs).

Loading a skill is itself a read. The instructions enter the conversation
without approval, the way a file the model opened would, and anything they
tell the model to *do* meets the same gates as an instruction the user typed.

## A skill can be proposed from what you kept doing

A skill is usually written by hand, by someone who noticed they kept giving
the same instructions. The session's record can notice it too: where the same
three commands were run in the same order in session after session in this
checkout, `/patterns` offers them as a skill
([`sessions-and-memory.md`](sessions-and-memory.md#memory-is-what-shhh-knows-about-your-project)).
The steps are the commands as they were run, which the code reads out of the
saved conversations; a cheap model is asked only for the skill's name and the
line saying when to use it, and when it cannot answer the commands name it.

Nothing is written until you have read the file. The card shows the
`SKILL.md` it would put under `.shhh/skills/<name>/` — frontmatter and the
steps, whole — and writes it on your yes, never over a skill already there.
Not now leaves the proposal for the next time you look; never writes your no
down so the same sequence is not offered again. A checkout you have not
trusted is offered no skill at all: its skills are not read
([where skills live](#where-skills-live)), so one written there would be a
file no session loads. A proposed skill grants nothing either — the commands
in it meet the same gates as any other, as every skill's do.

## Related

- [`coding-agent.md`](coding-agent.md) — what the session is told it has
- [`subagents.md`](subagents.md) — children see the same catalog
