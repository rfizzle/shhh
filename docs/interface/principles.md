# Interface principles

Five invariants and the grammar that follows from them. A surface that breaks
an invariant is wrong even when it looks right, and these are checked before
anything else about it.

Exact measurements — column widths, colour rungs, glyph assignments, the
artboards themselves — are what the goldens capture (see [`README.md`](README.md)),
not stated here. This page is what the rules are and why they hold.

## The five invariants

### Colour never carries meaning alone

Every state pairs its colour with a glyph or a word. A monochrome terminal, a
`NO_COLOR` environment, or a colour-blind reader loses decoration and never
loses information.

The rule is checkable rather than aspirational: cover the colours, and if two
states have become indistinguishable, the surface is wrong. It holds outside
the TUI too — help output and error blocks label themselves in words for the
same reason.

Two surfaces that once leaned on hue hold it now. The context meter's number
takes a word from the warn threshold up, `high` and then `critical`, so the
rung is readable with the fill's colour stripped. The occupancy grid draws
each category in a density of its own, from solid to faint, and the legend
leads each row with the same glyph. A meter's in-flight cells wear the
running triangle where the finished ones wear the block, and a planned delete
says `delete` where an edit wears the pencil.

Where a surface leads with severity, it says the severity three ways at once —
the border, the title, and the word. That looks redundant and is the reason
the surface survives contact with a terminal we did not anticipate.

### Weight tracks risk

A read is chrome. A mutation carries a rail. A decision gets a card.

Never the reverse: a card for a read is exactly as wrong as a bare row for a
recursive delete. The reader learns the weight of an event from how much of
the screen it takes, and that lesson is only useful if it is never violated —
one over-weighted read teaches them to ignore the signal.

The visible form of this is a single gutter column marking every row that
changed the machine. Scrolling back through a long session, the eye follows
the rail rather than reading rows left to right, and finds the moments that
mattered.

Commands always carry it. shhh cannot know whether a command wrote something,
so it assumes it did — a build and a test are marked alike, and the
conservative reading is the one that holds. Denials carry it too, because a
denial is a decision you took, and the rail is for finding decisions.

The accent follows the same order, and means *decide*. It is on screen where a
rail is — the rail itself and the glyph of the act beside it — where a card
puts a decision to you, on the gated mode's word, on an offer to start
something, and on the context meter once it is worth acting on. A read's glyph
is chrome, as is the glyph of any row that carries no rail; the verb beside it
still says which read it was, so nothing is lost but the colour. An accent on
every read is the over-weighted read above, repeated down the whole
transcript until the eye stops looking for the accent at all.

### Esc is always the safe answer

Every surface that holds the keyboard says what Esc will do. Where Esc is the
safe answer — it leaves, and nothing changes — the words for it are one of
three, and the list is closed:

- **`back`** — Esc leaves a screen or a picker, or backs out of the level open
  on one, and nothing is staged. Clearing a picker's query and closing its
  filter row are this act too: each is one step back.
- **`keeps waiting`** — Esc leaves a card that holds a decision. The decision
  is not answered and nothing is denied; the card is still there to answer. A
  card asking for an answer never says `back`, which there reads as
  dismissing it, and nothing on a card that waits reads as a deny.
- **The staged-work question** — Esc over staged work asks before it drops it
  (below). It is a confirm, not a gloss.

Either word may take a clause after it saying what is left as it was, where a
surface's no could be mistaken for its Esc — *keeps waiting — nothing is
committed*, *back — nothing restored*. The clause adds to the word; it never
replaces it.

A fourth wording is a fourth act for the reader to learn, and Esc is the one
key they must be able to press without reading. So the words are the last
thing a key row gives up: a row too narrow for its offers drops the others
first, and a row that packs onto several lines gives the way out a line of
its own before it gives up its words.

Esc backs out one level and never destroys: it closes what is open, clears a
query, then leaves, asking first over staged work. On the draft it leaves the
text exactly as it is, however many times it is pressed. Ctrl+c is the one
destructive chord: on every surface it stops the run; over a sentence it
records the sentence in the draft history, so the up arrow brings it back, and
then clears it; and pressed twice on an empty draft it quits. The idle foot
does not name the quit: the key list (`/help`) does, and the first press states
it on the row, `[ctrl+c] again quits`, for as long as the window is open.

This is what makes the product safe to explore. A user who knows one key
always backs out without consequence will try things; one who has to read
carefully before every keystroke will not, and will eventually approve
something they did not read because reading everything is exhausting.

It is checkable in one sentence: Escape never abandons work. Find a screen
where a single Esc ends a running turn, throws away what was typed without
putting it back, or destroys something that cannot be got again, and the
invariant is broken there whatever the rail beside it promises. Ending a turn
belongs to a chord no reflex produces, and takes two presses of it.

A screen that stages work asks before Esc drops it. The question is the
one-line confirm over the same count the screen has been showing — *Discard 2
changes?* against a header reading *2 changes unwritten* — and declining it
leaves the screen and every edit exactly as they were. Which key was pressed
does not enter into it: a screen whose other way out abandons what its Esc
would have asked about has moved the hole rather than closed it. Esc without
staged work still leaves on the press, because there is nothing to put back.

The question is about what leaving would cost, so a screen whose staged work
leaving cannot lose asks where the work goes instead. Settings a running
session has already taken are the case: leaving keeps them on the session, so
Esc asks *Leave 2 changes on this session only?* with the write offered
beside it, and the row's reset is the way to give one back. Esc still never
does the irreversible thing unasked; it asks about the one choice left, and
declining it changes nothing.

### Fold, never hide

A collapsed group still counts what it swallowed — `▸ 6 reads · 2 searches`.
Nothing is dropped to save space.

The distinction is between *summarising* and *omitting*. A reader who knows
six reads happened can decide whether they matter; one who was shown nothing
does not know there was anything to decide. Density is achieved by folding,
and folding always leaves a count behind.

A standing block earns its rows. Where a surface watches something that is
normal most of the time — the inspector rail beside a healthy session — the
normal is said once and briefly, and a block appears when it has an exception
to report and goes when the exception is settled: normal is quiet, exceptions
speak. That is not hiding, because what the quiet surface leaves out is a
figure with a home of its own one step away, and an exception is never what
it leaves out ([the inspector rail](surfaces.md#the-inspector-rail)).

### A key is inert until its surface holds the keyboard

There is one keyboard and there are several things that would like it, so
every screen says which one has it. The surface holding the keyboard names
itself in a labelled rail. The surfaces that do not offer the one key that
hands the keyboard over, live, and render anything else they answer in the
grey that says it is not an offer yet.

Which surface holds it decides what a key *is*, and that gives the rule a
companion about the draft: while the draft can take text, every live binding
is a chord — ctrl, alt, shift, or a function key — except enter and esc. Those
two are the exceptions because no sentence is made of them: enter sends what
was typed and esc goes back, and they mean that on every surface in the
product. A bare key is live only inside a surface that holds the keyboard —
reading mode after esc, a card after the handover, a picker, a takeover screen
— and it is live there because nothing else is listening.

`?` is the one key every surface that holds the keyboard answers the same
way: with that surface's whole register, and the glyph legend under it. That
is what lets a surface's own row of offers stay short — whatever it leaves out
is one keystroke away, on every surface, in one shape. Where the draft holds
the keyboard `?` is a character, so the same list is on a chord there, and the
rail names that chord instead.

The `?` list and the keys screen (`/help`) are the same register read two
ways, and they differ on purpose. The `?` list is one surface's keys, a dozen
rows at most, over the surface it was opened from: there is nothing to search,
so it has no query, and the key that opened it, or esc, puts the surface back.
The keys screen is every surface's keys at once, so it opens with a filter and
leaves only on esc, because every letter is the query's.

The reason is the hand and not the parser. A letter pressed in the middle of a
sentence is a letter, and a keyboard that sometimes commits, kills, denies or
opens on one is a keyboard nobody can type on without watching the screen for
what has just appeared on it. So beside a live draft a chord is not the more
careful of two ways to offer a key; it is the only one there is.

What that leaves a surface to draw while it waits is the chord, not the
letters. A decision that lands mid-sentence draws the one key that hands the
keyboard over and nothing else it answers: until that key is pressed its
letters go into the sentence, and drawing them greyed asked a reader to tell
two kinds of bracket apart in the one moment they are least free to look. They
come back whole the instant the card has the keyboard, which is the only state
in which they are true.

That one key is drawn as every chord that reaches it. The handover's own chord
is one a desktop can take before the terminal sees it — macOS spends it on the
input-source switcher, and the [reserved list](reserved-keys.md) says so — and
nothing the program can read says the press was taken rather than never made,
so the card cannot choose the spelling that will arrive. It names both, the
chord that works everywhere else first and its cover beside it, because the
card is where somebody whose first chord did nothing is already looking; a
cover named only in the key list is found after the sentence it was for has
been abandoned.

The same fact decides which chords ship at all. A chord is an offer only on a
keyboard that delivers it, and the stock macOS terminals do not deliver alt
until a profile setting is ticked, so no key ships on alt on any platform:
what was on alt went to the function row, which every terminal delivers, or
became a command, or a bare letter behind the handover ([one keyboard on
every platform](reserved-keys.md#one-keyboard-on-every-platform)). There is
one keyboard, the same on every desk, and every hint reads the one register,
so what a surface prints is what the reader's keyboard delivers wherever they
are sitting.

A row of the transcript is the other shape this takes, and it answers the
same way. An act that answers the product — try again, continue, a new key,
another provider, more rounds, let it run — is a bare letter reached through
the handover, never a chord of its own. The selected row draws its letters
grey beside the handover while the draft holds the keyboard; the handover
gives the row the keyboard the way it gives a card the keyboard, the letters
are live from then on, and answering the row or esc gives the keyboard back.
A chord per offer was a second spelling of each act on every row that made
one, and it spent the free set on keys whose one job was to stand for a
letter. An act on the
work is not a row offer at all: it has a command, and the model has a tool.

One press goes to one row, and the row is the one the reader can see is
selected. With nothing selected the handover reaches no row but the one that
says it is the target, and a selected row that does not make an offer does not
pass the key on to one that does.
An offer that fell to the newest row was a key drawn on every turn a session
had closed, each copy promising to act on a turn it would not have acted on;
a key that names its target by where the reader has put the selection cannot
be read two ways. So a row nobody has selected draws nothing live: a
recovery row keeps its offers grey beside the key that hands the keyboard
over, because they are how the reader gets out of it, and a turn's close draws
none, because the same keys on every turn said nothing about which turn they
meant. The pointer is what makes that cheap: it selects a row from the prompt
without taking the keyboard from the sentence being typed.

Invariant 3 depends on this one: Esc can only be the safe answer if it reaches
the surface you believe you are answering. The same rule is what stops a
transcript key from firing while you are typing that letter into a sentence.

It is checkable the same way: cover the colours, and if two surfaces are on
screen and neither names the keyboard's owner *in words*, the screen is
under-specified.

A live key has a colour of its own, and it is quieter than the information
around it. A key is how to act on what the screen says, not something the
screen is saying: a reader learns the keys once and stops reading them, and a
row of offers drawn as loud as a heading competes with every fact on the screen
for the rest of the session. So the colour is chosen to be told from the words
beside it and from the grey of a key that is not live yet, and no more than
that. Nothing else is drawn in it, which is what keeps a bracket in that colour
a promise that the press will be answered.

Every key in the product is declared once, in a single register, so a hint and
its handler cannot disagree. Declaring it once is also what lets it move: a
[keymap file](../capabilities/configuration.md#the-keymap-file) rewrites the
declaration before anything draws, so a moved key is offered and answered in
the same place it always was. What the file may not do is break the rule the
register exists to hold — one surface, one keystroke, one act — or put an act
that ends something under a key a reader presses to move. A file that did
either is refused whole, because a keyboard half-moved is one no document
describes.

Declared once means answered once. A handler asks which declaration a press
is, never which letter it was, and that goes for a key offered in two
directions as well: which way the pointer goes is read from the declaration's
own order rather than from the arrow's name, so a moved key moves the pointer
and not only the hint. It is checkable by moving one: a file that puts the
supporting screens' pointer on a chord makes the chord move it and leaves `j`
inert, on every screen at once.

A pointer is exempt — clicking a row opens it the
way Enter would, without taking the keyboard from anyone. It opens it by a
different route, because the two inputs have different things to spend: the
key has one row under its cursor and reaches a row's depths by being pressed
again, while a click names a cell and so reads which half of the row it landed
in — the row line toggles, the body under it opens whole. What a click must
never do is arrive somewhere the same click cannot leave, which is what a
pointer walking the key's cycle would do the moment the third press took the
screen. No modifier stands in for the distinction: shift-click belongs to the
terminal, which keeps it for its own selection and hands the application
nothing.

The prompt's own chords may act on the pane through the pointer — reading
mode's cursor, drawn while the draft holds the keyboard — and the keyboard
does not move: the chords are declared on the input, and what one does to a
row is what the mode's key does to it, by the same handler. A row's letters
are not reachable that way, because at the prompt a letter is text; the
handover is what makes them keys.

A chord the desktop, the terminal or a multiplexer takes before shhh sees it
is not a chord, and the register's [reserved list](reserved-keys.md) says
which those are: the keyboard shhh ships spends none of them without a
sentence beside it, and a keymap file that moves a key onto one is refused.

A row is a target only where the pointer names exactly one thing and that
thing already has a key. That is what makes the rail's list of changed files
and its map of sessions clickable — each row names one path, one session, and
the keyboard reaches both by name — and it is what leaves the rest of the rail
inert. A heading names a block rather than anything in it; a summary, a plan,
a backlog and a list of tool sources are readings whose rows have no act of
their own; a meter has nothing to open. Each of those does have a surface a
command opens, and that is the point: a row that took the whole screen would
be somewhere the same click could not leave.

#### A surface typed into keeps the draft's rule

The draft was the one surface that takes typing, and the rule above was
written for it. The editor pane is the second: a file open over the feed,
where every key is a character of the file. It holds the keyboard the way a
takeover does — nothing beside it is listening — and keeps the draft's rule
while it does, because what it is holding the keyboard for is text. Every
keystroke a sentence produces is the file's, `?` and `y` included; the keys it
answers are chords, enter, which is a line, and esc, which hands the keyboard
back. So nothing it draws offers a bare letter: its key list is on the draft's
chord, and its own row offers the save and the way out.

A question it asks stops the typing until it is answered. Esc over a buffer
that differs from the disk does not leave and does not throw the change away;
the foot row asks, and while it asks a letter is a key again, because nothing
is being typed — `[y]` discards, the save chord saves and leaves, and esc goes
back to editing. The register holds both halves: a surface it marks as typed
into answers no key a sentence produces and answers esc, and a keymap file
that moved one of its acts onto a letter is refused the way a letter at the
draft is.

## The grammar

What follows from the invariants, as mechanics.

### One interaction panel

Anything that needs keys renders in the bottom panel, replacing the input
while it is active. The transcript stays visible above it. The panel may take
at most 40% of the terminal, and the viewport shrinks to make room and
restores afterwards.

One panel is what makes invariant 5 tractable. With two places a decision
could appear, "which surface has the keyboard" becomes a question the reader
has to answer from context rather than from position.

### The transcript is passive

Anything rendered into history is stored as data and re-rendered on resize.
Only the selected row responds to keys, and selecting is an explicit mode.

This is why the input keeps every letter. A transcript that answered keys
directly would take `g`, `u`, `r` and `e` away from the sentence being typed —
and the sentence is the primary thing the user is doing.

### One grid

Every line of activity — a tool call, a command, a sub-agent, a failure — is
the same row with the same fields in the same columns: what
kind of act it was, which act, what it touched, what came of it, how long it
took.

Fixing the fields is what lets a reader scan one column instead of parsing
sentences. Six rules follow from fixing them:

- **The target is the call's subject, and never the tool that carried it.**
  The column beside it already says which act this was, so a target that
  names the tool again has spent the widest field on the one fact the row had
  already stated — and left the suite, the file or the process it was
  actually about unsaid. A tool whose arguments lead with an operation rather
  than a subject is the case that gets this wrong: the operation is the verb,
  and what it was done to is the target. Where a call has no subject at all —
  arguments that broke before they named anything — the row says that, which
  is a different fact from the row being about the tool and the one that tells
  the reader where the mistake was.
- **The target leads with what the call was about, not where it was made.**
  A search's target is its pattern and then its scope — `steeringItem
  ./internal/ui/chat` — because a column led by the directory turns twenty
  questions about one package into twenty identical rows, and identical rows
  are what both a reader and a summariser judging drift read as a run going
  in circles. A read or a write is the other way round: the file is the
  subject there, and the pattern-first order would bury it.
- **The count is of what the call found, not of what it printed.** A search
  answers with several lines of context around every match and a notice when
  it stopped at its cap, so a count of lines reported a truncated fifty-match
  answer as `298 matches` — six times the finding, and exhaustive-sounding at
  the moment the tool was saying it had been cut short. A truncated result
  says so on the row instead, as `50+`, because "there is more of this" is the
  one thing worth knowing about an answer that stopped early. Where a count of
  findings cannot be had — output a foreign tool shaped — the field says what
  it does know and calls it that.
- **Only the target grows, and only the account gives way.** When the row is
  too narrow, the target clips; the outcome does not, because the outcome is
  the reason to read the row. The single exception is the account of a call
  nobody was asked about — what allowed it — which the row drops rather than
  squeeze the target past what still names the act: the mode that allowed it
  is on the frame as well, and the target is nowhere else.
- **No row is wider than its pane.** The order above decides what a row gives
  up to another field; this decides what it gives up to the terminal. A row
  whose fixed fields and outcome are already wider than the screen has
  nothing left to give, so the outcome's tail clips too — the head of the
  field, the word that says what happened, is what survives. The alternative
  is not a longer row: it is a row the terminal breaks wherever it runs out,
  over the top of whatever is drawn in the column beside it, which costs the
  reader the grid the row was for. A notice, being prose rather than fields,
  wraps instead.
- **Duration is a field, not a suffix.** Below the threshold it renders blank
  rather than as a zero, because a column of zeroes is noise. Something that
  never ran renders as a dash, which is not the same claim as zero.
- **Detail bodies indent; they do not re-grid.** Output that a program painted
  itself is re-painted into the palette on the way in, so nothing arrives with
  colours of its own.

A surface that needs a field the grid does not have is a card, not a row. That
is the escape hatch, and it is deliberately expensive.

### A colour is three values and a ground

A token is written once for every colour profile a terminal can report —
truecolor, 256 and sixteen — rather than written once and degraded. A
downsampler gets the greys right and the hues wrong in the way that costs the
most: at sixteen colours the nearest match to a warning and to a thing in
motion is the red a failure already owns, so three states arrive as one hue on
the profile invariant 1 exists for.

Five of the palette's tokens are the terminal's own theme colours by choice — the
diff's two verdicts, the hunk heading, the block heading, and the crest. A user
who set their green is looked at all day in their green, and the design's own
hex is what a terminal that can show it gets.

Four of the tokens are grounds rather than inks — the selection, a diff's two
intraline tints, and the band, a ground one step off the screen's that a step
card rests on so the transcript reads as cards rather than as a run of lines.

The ground is the other half of a colour. A table is chosen against a ground
and is legible only on it: the same grey that is chrome on a black terminal is
gone on a white one, and body text chosen to lead on one ends up behind the
chrome on the other. So there is a table per ground, the terminal is asked
which it has rather than assumed to have the dark one, and the two chrome
greys swap their relative weight between them — what is faint is what has
least contrast with the ground, which is the lighter grey on one and the
darker grey on the other.

The dark theme paints the ground it was chosen against by default, and the
others only if asked. The dark band is not a step off whatever ground happens
to be under it: it is half of a pair the design draws, a band on a screen,
and a pair holds only where both halves are drawn. Left on the terminal's own
background, the same band is a card on one terminal and nothing on another —
on a terminal whose background is the band's own grey there is no card at
all — and no step the binary could take off a ground it cannot read would be
the design's card either. So the dark theme sends both, the ground and the
band, as colours of the same kind, and the terminal draws the pair as sent. A
reader can still turn the ground off and keep their terminal's: the
background belongs to them and to every other program on that screen, which
is why the light and CharmTone themes, whose bands are steps off their
grounds rather than half of a pair, leave it alone until asked.

The ground is the whole binary's, not the chat's. Every screen that takes the
terminal — the session, every surface over it, and the screens a command
opens on its own, from the saved-chat browser and the history to the settings
and the doctor — stands on the same ground, painted the same way, and asks the
terminal the same question about its own background before it chooses a
table. A ground that stopped at the chat's edge would make leaving it a jump
in colour on every terminal whose own background is not the theme's, which is
the very terminal the ground is painted for. It holds from the first frame:
the one drawn at launch, before the terminal has said how large it is, is
painted as far as it reaches like every later one, or starting a session
would flash from the terminal's colour to the ground. The switch is one
switch for the same reason: turned off, no screen paints it.

Every ink a table writes text in clears 4.5:1 against the table's ground and
against its band: the hints, the key legend, the counts and the status line
are instructions the interface gives, and the faintest grey on the screen is
still text. The signal inks (add, delete, hunk, accent, info, spin, code and
key) are held to it too: a diff's colour is read, not just seen. The floor is under the hierarchy, not instead of it — chrome stays
the faintest grey, content above it, body above that — and Bright clears it on
the selected row's ground as well. A named palette whose published tones fall
under it records the shortfall in the departures rather than leaving it
unsaid.

The exact rungs are the goldens'. What is fixed here is that there are
three of them, that five defer to the terminal, that the dark ground is
painted and the others are asked for, and that no surface may reach for a
colour outside the palette.

### Closed vocabularies

The verbs a row can use, the outcomes it can report, and the classes a failure
can be are each a fixed list. Something that maps onto none of them is a bug
in the list, not a new entry invented at the call site.

Closed vocabularies are what make the transcript scannable at all: a reader
learns a dozen words once, rather than re-reading each row to find out what
this one decided to call itself. An unmapped value renders as itself and is a
signal the list has gone stale.

The labels, key captions and fixed sentences a surface draws are closed the
same way, and their words are the reader's rather than the product's: each is
a word a person who has never read these documents already knows. A key
caption is one verb in the second person — `[enter] add to this turn`, not
`queues steering` — and a label says what happened in plain terms: `changes no
files`, not `writes nothing`; `context`, not `ctx`, wherever the columns allow
it. The product's own nouns — a steer, a changeset, a hunk, the classifier's
target — belong in these documents and not on the screen. The lists
themselves are spelled in [the surfaces](surfaces.md).

A state is spelled once. Running, done, failed, cancelled, refused and waiting
each have one glyph, one colour and one word, and every row, close, agent row
and screen draws them from the same table, so a state learned on a tool row is
the state on a turn's close. `ok` and `✓` stay two states because they are two
claims: a command returned, and a check passed. A stopped request is `■ cancelled`, a mark of its own, because a refusal is
`⊘` and a deny must never read as "you cancelled it". Seven marks are still
shared by a family of states and told apart by the word drawn beside them
([departures](departures.md#seven-marks-stand-for-a-family-of-states)). A surface's exception —
a read's glyph is chrome, a fan-out lane keeps its kind glyph, a turn's close
draws `∗` for a finished turn — is a parameter on that surface and not a second
table.

### Two denials are not one denial

"You said no" and "a rule said no" are different facts and are reported
differently — different colour, different word, same glyph. Neither is
confusable with "it failed", which is a third thing.

Collapsing them loses the only information the reader needs next: whether to
change their mind or change their configuration.

### A stat that cannot be reported is left out

A turn that called no tools reports no tool count. A session that cannot price
its tokens reports its tokens. Nothing is reported as a zero it did not
measure.

A fabricated zero is worse than a gap, because a gap is legible as a gap.

### Density is one ladder

How much the screen explains is one setting — `/ui verbosity`, kept as
`appearance.verbosity` — with three rungs, and every surface reads its rung
from this table rather than deciding its own density. The default is
`normal`.

| Rung | Cards | Glosses | Summary rows | Vitals | Thinking | Resolved queue lines | Step cards | Activity feed |
|------|-------|---------|--------------|--------|------------|----------------------|------------|---------------|
| `low` | the offers row only, and the esc offer never drops | none | none | mode · context · spend | off | folded to a count | closed, its header alone: one row on the band with no padding rows, inset as a normal header is; enter or a click opens it like any card | no compose row, no counts on a row |
| `normal` | the readings: one row and its footnote | the ones about this call | the rows with something to say | the rail as the frame draws it | prose, whole | as the surface draws them | closed, header, body and footer on padding rows; enter or a click opens it | the compose row while a round writes its calls |
| `high` | every hint row | every gloss | every reading | every field | prose, whole | as the surface draws them | open, its calls in groups under the receipt's verbs, each with its bounded body; a card of one call shows that call's row; enter or a click closes it to the padded card | the compose row while a round writes its calls |

A rung is inclusive of the ones below it: whatever `low` draws, `normal`
draws, and whatever `normal` draws, `high` draws. A surface that draws
something from one rung up asks whether the setting reaches that rung, which
is why adding a surface to the ladder is one cell of this table and not a
setting of its own.

The reason is the first session. Each surface that chose its own density
chose it alone, and a reader meeting every hint row, every gloss and every
vitals field at once meets all of them at the density of the most talkative.
One ladder is also one place to turn the screen down, rather than a
different command for every surface that talks too much.

Two things no rung reaches. The esc offer is on a card at every rung, `low`
included, because a card that stopped saying what Esc does breaks
[the first invariant a reader relies on](#esc-is-always-the-safe-answer) —
which is why `low` is not the default either. And nothing a rung takes off
the screen is lost: a fold still counts what it swallowed
([fold, never hide](#fold-never-hide)), and a reader's own open or fold on
a row or a step's card outranks the rung: a card they opened or closed stays
as they left it when the rung changes.

A step's card has two depths at every rung, closed and open, and no rung has
a folded state: the header alone is what `low` draws a closed card as, never
a shape a reader's press lands in at `normal` or `high`. The closed card
at `low` keeps the inset a normal header has — the pointer column, the rail
column and the glyph before the words — because text set against the band's
edge reads as bordered rather than padded.

### Motion can be stilled

Nothing on the screen moves with no event behind it, for a person who has
turned that off: `/ui still on` for the session, `appearance.still` for every
one after it. A person who finds moving text distracting or harmful is owed
one switch, not a list of them.

With it on, a spinner is the state table's mark for working, the one `▸`,
with its word beside it; a label does not arrive or glint, a counter lands at
its figure in the frame it changes, and a field draws no blinking caret of its
own. Nothing is scheduled to repaint a spinner at all, so a stilled screen
that nobody touches writes nothing. A clock that counted time is redrawn
whenever something else redraws its row and otherwise no more often than every
ten seconds, so the reading is never more than that stale.

The switch is one question, asked by everything that moves, so a new
animation has one thing to ask and a test that fails until it does. The
terminal's own cursor blink is the terminal's and out of this rule's reach.

The other half of the rule holds with the switch off as well: motion never
says a state alone. Wherever a spinner turns, a word beside it names what is
happening, and a state a spinner once stood for reads the same when it stands
still ([colour never carries meaning alone](#colour-never-carries-meaning-alone)
is the same rule for hue).
