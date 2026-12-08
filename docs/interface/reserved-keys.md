# Reserved keys

Chords the desktop, the stock terminal, a multiplexer or the line discipline
take before shhh sees them, or that arrive as some other key. A chord on this
page is not a chord: a hint that offers it is a false offer on at least one
platform shhh runs on, so the register may not spend it and a keymap file
that names one is refused
([the keymap file](../capabilities/configuration.md#the-keymap-file)).

Inventory of 2026-09-05, read from the vendors' own lists (sources at the
end). The tables are written by `make docs` from the table in
`internal/ui/keys/reserved.go`, which is the declaration the register's test
and the keymap file's refusal both read; this page is it printed, and
`make docs-check` fails when the two drift. `TestRegister_OneSpellingPerAct`
(`internal/ui/keys/vocabulary_test.go`) holds the other half: every act has
one spelling in the register, so no hint, doc or drawing can offer a key the
register does not bind. Two places in the prose are
marked *verify*: a default known from use, not from a page.

## The draft spends chords only

A key that is live while the draft can take text has to be a chord, because a
bare one is a letter in the sentence being typed ([a key is inert until its
surface holds the
keyboard](principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard)).
Enter and esc are the exceptions and there is no third, so every offer the
input frame makes comes out of the free set at the end of this page — which is
why that set is short, and why it is worth keeping accurate. The key list is
the offer that moved for this rule: it was `?` on an empty draft, which is a
false offer the moment somebody starts a sentence with a question mark. It
has no chord now: `/help` and the palette open it, and a keymap file may give
it one.

An alt chord is the wrong answer for a key a reader reaches for when they are
lost. On the stock macOS terminals Option composes a character until the
profile is told to send the escape prefix, so an alt chord is dead there until
a box is ticked — which is why no key ships on alt at all
([below](#one-keyboard-on-every-platform)), and why the key list is on a ctrl chord
everywhere. Where an alt chord is bound on a Mac anyway, because a keymap
file put one there, `shhh doctor`'s keys row is what reads the setting and
says which box.

### A transcript row spends none

The offers a transcript row makes — try again, continue from here, a new key,
another provider, more rounds, let it run — answer the product rather than the
work, so they stay on keys, and the keys are bare letters behind the handover,
the way a card's are ([the row's side of it](surfaces.md#the-recovery-row)).
While the draft holds the keyboard the row draws its letters grey beside the
handover; the handover gives the row the keyboard, and its letters are live
until it is answered or esc gives the keyboard back. For as long as each offer
had a chord of its own they were the largest single claim on the free set —
`alt+r`, `alt+n`, `alt+e`, `alt+p`, `alt+m` and `alt+x` on Linux and Windows,
`f5` … `f9` and `shift+f9` on a Mac — and all of them went back to it.

A turn's review is not among them either. It is the changed-files row's own
open — clicked, or selected and opened with enter — because that is the
gesture that names the turn, and it gave back `alt+w`. Nor are undoing a turn,
committing it, running its checks again and reopening a blocked run's item:
each is a command now, or the model's to do when it is asked, and a commit's
card is reached through the handover on the selected changed-files row
rather than through a key of its own ([the turn's
close](surfaces.md#the-turns-close)). They gave back `alt+z`, `alt+g`,
`alt+k` and `alt+o`.

The alt letters the textarea holds — `alt+b`, `alt+f`, `alt+d` and the
case chords `alt+c`, `alt+l`, `alt+u` — are left to it for the reason the
readline chords are: the draft is a readline-shaped editor and those keys
reach it, so binding one takes a shell user's muscle memory to open something
they did not ask for.

## The settings screen borrows two chords

`ctrl+r` and `shift+tab` are the draft's history search and mode cycle, and
the settings screen spends them as its reset and its switch between the global file
and the project's. They are the screen's own while it is up and nobody's
while it is not: a screen that takes the whole terminal holds the keyboard,
so neither reaches the session underneath, and a key is inert until its
surface holds it ([a key is inert until its surface holds the
keyboard](principles.md#a-key-is-inert-until-its-surface-holds-the-keyboard)).
The register's rule of one binding per act and one act per binding holds on
each surface; it does not reach across two that never hold the keyboard
together.

## One keyboard on every platform

On Linux and Windows the terminal sends the escape prefix for alt and an alt
chord arrives. On a Mac the two stock terminals compose a character for
Option until a profile setting is ticked, so the same chord is an offer that
does nothing on the desktop shhh is most often run on — the `alt+t` alias and
the agent family were among them, which is how this was found.

So no key ships on alt, on any platform, and there is one keyboard: the same
register on every desk, with no table of moves for any of them. The agent
family is on the free set everywhere: the function row, which every terminal
delivers with nothing set (a laptop's top row sends it with the `fn` key
held) — the walk along the rail's map on `shift+f7` and `shift+f8`, back
first. The agent manager, the backlog, the mouse toggle and the key list
ship with no chord (`f12`, `ctrl+f`, `ctrl+x` and `ctrl+]` are free again):
the palette and a slash command reach each. The reasoning level is `ctrl+t` alone,
and the staged paste is reached through its chip and `/paste show` rather
than through a chord of its own ([a staged
attachment](surfaces.md#a-staged-attachment)). That one keyboard is what a
keymap file is applied over and what `shhh keys` measures a moved key
against, and one set of renders and one run of each scene describe it on
every desk.

The one thing that differs by desk is a sentence and not a key: the key
list's word moves, which are the line editor's own. On a Mac they are
`option+←` and `option+→`, which the stock terminals send as a word move with
nothing set, where `alt+b` and `alt+f` would compose a character; everywhere
else they are `alt+b` and `alt+f`.

A keymap file may put a key back on alt — the rules are the same five — and
then the doctor's keys row names the Option setting, because the chord is the
person's own and the setting is what it needs. The walk's shift+F spellings
are the agent family's keys not yet pressed at Terminal.app's default profile
(*verify*); iTerm2 and the Linux terminals report them as xterm does.

## What the encoding can carry

Before the list, the constraint that shapes it. shhh asks every terminal for
the enhanced keyboard protocols — xterm's modifyOtherKeys and the Kitty
keyboard protocol, both pushed on every render by the toolkit
(`internal/ui/chat/newline.go`). A terminal that grants them reports a
modified letter, enter, tab or space as itself: `ctrl+shift+t`,
`ctrl+enter` and `shift+enter` arrive named. Kitty, Ghostty, WezTerm, foot,
Alacritty and recent iTerm2 grant them. Terminal.app grants neither,
Windows Terminal grants neither (its own extended encoding is not one the
toolkit asks for), and tmux passes them through only when told to
(`extended-keys`). So a chord that exists only under the enhanced protocol
is a false offer on three of the terminals shhh is most often run in, and
the register's rule is that a shipped chord works in the legacy encoding:

- **A modifier on an arrow, a function key or a navigation key** (`pgup`,
  `pgdn`, `home`, `end`, `insert`, `delete`) is reported with any combination
  of shift, alt and ctrl by every terminal. Three-key chords that ship live
  here.
- **A modifier on a letter** is ctrl *or* alt in the legacy encoding, never
  both with shift: `ctrl+shift+x` arrives as `ctrl+x`, and `ctrl+x` for the
  letters `h`, `i`, `j`, `m`, `[` arrives as backspace, tab, newline, enter
  and esc.
- **A modifier on enter, tab or space** mostly does not arrive there:
  `shift+enter` and `ctrl+enter` are enter, `ctrl+space` is the NUL byte,
  which is why the newline has `ctrl+j` beside it and the rail names
  `shift+enter` as the key that works nearly everywhere rather than always.
- **Alt** arrives as an escape prefix — where the terminal sends one. The
  two stock macOS terminals do not by default (below).

So "we can always do three-key combos" is true of the arrow and function
rows everywhere, and true of the letters only on the terminals that grant
the protocols. The keyboard shhh ships stays in the legacy encoding, and so
does a keymap file: a shifted ctrl or alt letter is refused in a file too,
because the file travels with the reader to terminals that do not grant
the protocols, and nothing in it says which terminal it was written on.

## The inventory

<!-- BEGIN generated reserved keys — written by `make docs` from the table in internal/ui/keys/reserved.go; edit the table, not this. -->

### Tier A — the desktop takes it before the terminal sees it

| Chord | Taken by | On |
|---|---|---|
| `ctrl+up` | Mission Control | macOS |
| `ctrl+down` | the front app's windows | macOS |
| `ctrl+left`, `ctrl+right` | moving a space | macOS |
| `ctrl+space`, `ctrl+alt+space` | the input-source switcher | macOS |
| `ctrl+f2`, `ctrl+f3`, `ctrl+f4`, `ctrl+f5`, `ctrl+f6`, `ctrl+f7`, `ctrl+f8`, `ctrl+shift+f6` | keyboard focus to the menu bar, Dock, window, toolbar, floating window and status menus | macOS |
| `alt+tab`, `alt+esc` | the window switcher | Windows and GNOME |
| `alt+f4` | closing the window | Windows |
| `alt+space` | the window menu | Windows |
| `alt+f8` | the sign-in screen's password reveal | Windows |
| `ctrl+esc` | the Start menu | Windows |
| `ctrl+shift+esc` | Task Manager | Windows |
| `ctrl+alt+delete` | the security screen, or the power-off dialog | Windows and GNOME |
| `ctrl+alt+tab` | the app switcher, or focus to the top bar | Windows and GNOME |
| `shift+f10` | the context menu | Windows |
| `alt+f2` | the run-a-command window | GNOME |
| `ctrl+alt+up`, `ctrl+alt+down`, `ctrl+alt+left`, `ctrl+alt+right` | workspace switching | older GNOME and several other desktops |

### Tier B — the stock terminal takes it or retypes it

| Chord | Taken by | On |
|---|---|---|
| `ctrl+tab`, `ctrl+shift+tab` | the next and previous tab | Terminal.app and Windows Terminal |
| `ctrl+v`, `shift+insert` | paste | Windows Terminal |
| `ctrl+insert` | copy | Windows Terminal |
| `alt+enter` | full screen | Windows Terminal |
| `f11` | full screen | Windows Terminal and GNOME Terminal |
| `alt+up`, `alt+down`, `alt+left`, `alt+right` | pane focus | Windows Terminal |
| `alt+shift+up`, `alt+shift+down`, `alt+shift+left`, `alt+shift+right` | resizing the pane | Windows Terminal |
| `alt+shift+d`, `alt+shift+-`, `alt+shift++` | splitting the pane | Windows Terminal |
| `ctrl+shift+a`, `ctrl+shift+c`, `ctrl+shift+d`, `ctrl+shift+f`, `ctrl+shift+m`, `ctrl+shift+n`, `ctrl+shift+t`, `ctrl+shift+v`, `ctrl+shift+w`, `ctrl+shift+space`, `ctrl+shift+,` | select all, copy, duplicate the tab, find, mark mode, a new window, a new tab, paste, close the pane, the tab dropdown, the settings file | Windows Terminal |
| `ctrl+shift+up`, `ctrl+shift+down`, `ctrl+shift+pgup`, `ctrl+shift+pgdown`, `ctrl+shift+home`, `ctrl+shift+end` | scrolling the buffer | Windows Terminal |
| `ctrl+shift+1`, `ctrl+shift+2`, `ctrl+shift+3`, `ctrl+shift+4`, `ctrl+shift+5`, `ctrl+shift+6`, `ctrl+shift+7`, `ctrl+shift+8`, `ctrl+shift+9` | a new tab by profile | Windows Terminal |
| `ctrl+alt+1`, `ctrl+alt+2`, `ctrl+alt+3`, `ctrl+alt+4`, `ctrl+alt+5`, `ctrl+alt+6`, `ctrl+alt+7`, `ctrl+alt+8`, `ctrl+alt+,` | switching to a tab, and the defaults file | Windows Terminal |
| `ctrl+,`, `ctrl+0`, `ctrl++`, `ctrl+-` | settings and the font size | Windows Terminal and GNOME Terminal |
| `ctrl+shift+q`, `ctrl+shift+g`, `ctrl+shift+h`, `ctrl+shift+j` | close the window and the tab, find next and previous, clear the highlight | GNOME Terminal |
| `ctrl+pgup`, `ctrl+pgdown` | switching and moving tabs | GNOME Terminal |
| `alt+0`, `alt+1`, `alt+2`, `alt+3`, `alt+4`, `alt+5`, `alt+6`, `alt+7`, `alt+8`, `alt+9` | switching to a tab | GNOME Terminal |
| `ctrl+shift+left`, `ctrl+shift+right` | scrolling a line and jumping between commands | GNOME Terminal |
| `shift+pgup`, `shift+pgdown`, `shift+home`, `shift+end` | scrolling the buffer | GNOME Terminal, xterm and most Linux terminals |
| `f1`, `f10` | help and the menu bar | GNOME Terminal |

### Tier C — a multiplexer's prefix

| Chord | Taken by | On |
|---|---|---|
| `ctrl+b` | tmux's prefix | tmux |
| `ctrl+a` | screen's prefix | GNU screen |

### Tier D — the line discipline, and spellings that are another key

| Chord | Taken by | On |
|---|---|---|
| `ctrl+s`, `ctrl+q` | flow control | a cooked terminal, or an ssh hop that keeps it |
| `ctrl+\` | SIGQUIT | a cooked terminal |
| `ctrl+c`, `ctrl+z`, `ctrl+d` | interrupt, suspend and end of input | the line discipline |
| `ctrl+h`, `ctrl+i`, `ctrl+j`, `ctrl+m`, `ctrl+[`, `ctrl+@` | the same byte as backspace, tab, newline, enter, esc and NUL | every terminal |
| `shift+enter`, `ctrl+enter` | enter, without the enhanced keyboard protocol | Terminal.app, Windows Terminal and tmux |

### Kept on purpose

The chords the keyboard shhh ships spends although the list names them. Each is a code change beside a sentence, never a keymap file's decision.

| Chord | Why |
|---|---|
| `ctrl+c` | the interrupt is shhh's own in raw mode, and it is the one quit, escalating: stop the run, clear the draft, then press twice to quit |
| `ctrl+d` | end of input is shhh's own in raw mode, and reading mode pages half a screen down on it, the pager's own chord; it quits nowhere |
| `ctrl+j` | the newline's own byte, declared as the cover for shift+enter |
| `ctrl+s` | the save is shhh's own in raw mode, where a local terminal hands it over; on a cooked hop that keeps XON/XOFF it never arrives, and the keymap file moves the act |
| `ctrl+space` | its alias ctrl+y is the cover where the desktop takes it, which the register says beside it |
| `ctrl+v` | Windows Terminal's paste is what the chord means there, and pasted text arrives as a paste event |
| `ctrl+z` | the suspend is shhh's own in raw mode, and it hands the terminal back the way the shell would |
| `shift+enter` | the key nearly every terminal reports for a newline; ctrl+j covers the ones that do not |

<!-- END generated reserved keys -->

`ctrl+d` quits nowhere. It is end of input in a shell and a tmux chord, so a
key that quit the session on it would be a key a hand trained on either one
reaches by reflex; the one act it is spent on is reading mode's half page
down, the pager's own chord, where shhh holds the keyboard in raw mode. Quit
is `ctrl+c` alone: it cancels first (stops a run, clears a draft), then quits
on a second press of the same chord, and it is never a way back — esc is
([the input frame](surfaces.md#the-input-frame)).


## What is left

The Option key on macOS is the one row the table cannot settle from a page,
so it was settled at a keyboard. At Terminal.app's default profile on
2026-09-06, `alt+a`, `alt+[`, `alt+]` and `alt+t` typed `å`, `“`, `‘` and
`†`: "Use Option as Meta key" is off until a person ticks it, and every alt
chord shhh bound then — the agent family and the `alt+t` alias — was dead
there until they did. iTerm2's Left Option "Esc+" is believed to be off the same
way (*verify* — its default profile has not been pressed yet).

Every ctrl letter the terminal delivers is spent or the line editor's, so the
free set is function keys and modified navigation keys, and that is where the
chords that were on alt went on every platform ([one keyboard on every
platform](#one-keyboard-on-every-platform)); the tick is only a question for a chord a
keymap file put back on alt. What shhh
does about the tick: `shhh doctor` has a row for it, which on a Mac reads the setting from the profile Terminal.app
opens new windows with, or the profile the iTerm2 session is in, and says
which box turns it on — a profile that composes characters is a warning
naming the chords it costs, and the row is not checked at all off a Mac or
in a terminal whose preferences shhh does not read — and on a Mac with no
alt chord bound it has nothing to check and says so. It is the one surface
that names the setting. iTerm2's "Meta" is
not the tick: it sets the eighth bit on the byte, which is not the
escape prefix a chord is, and the row says so.

Free chords, spelled the way the decoder spells them and so the way a
keymap file must: `ctrl+^`, the plain function keys `f3` … `f9`,
and the modifier combinations on the arrow and navigation rows
the tables above do not name — `alt+pgup`, `alt+pgdown`, `alt+home`,
`alt+end`, `ctrl+home`, `ctrl+end`, `alt+shift+pgup`, `alt+shift+pgdown`,
`ctrl+alt+pgup`, `ctrl+alt+pgdown`. Every ctrl letter the terminal delivers
is spent or the line editor's (`ctrl+a`, `ctrl+e`, `ctrl+k`, `ctrl+u`,
`ctrl+w` stay with the textarea), which is why the agent walk is on the
function row. `ctrl+]` and `f12` went back to that set when the key list and
the agent manager gave up their chords to the palette. The agent walk spends
shift on `f7` and `f8`. The queue
spends `f2` — `draft.queued`, the input's key into what is queued for the
turn — because it is the one key on the row that already means "edit the
thing selected" to anyone who has renamed a file on a desktop, and the
palette spends it for the same reason as `select.palette.assign`, a key of
one's own for the selected row — the palette is a takeover, so the draft's
`f2` is never live while it is up; the queue's
own keys (`queue.move`, `queue.edit`, `queue.cancel`, `queue.back`) are
letters and the arrows, live only once it holds the keyboard. The key list
the chord opens spends nothing from the free set: its own keys
(`keylist.move`, `keylist.page`, `keylist.ends`, `keylist.close`) are the
arrows, the page keys, `home` and `end`, and esc — never a letter, because
every letter it is sent is its filter's. A takeover spends bare letters
because nothing else is listening: the profile drafter's draft step spends
`R` for `profile.refine_all`, one note for every section, a capital beside
`profile.refine` on enter. The manager spends `e` for `agent.edit`, which
opens a role's file now that enter opens it on the drafter — `e` is the letter
`backlog.edit` and `profile.edit` spend on the editor. The drafter's draft step
spends `m` for `profile.migrate` over a profile opened in the older shape; the
manager has no `m`. `m` is
`wait.fallback`'s on the retry countdown, a takeover never up at the same time
as either. Reading mode spends `c` for `reading.copy_block`, one code block of
the reply under the cursor; `row.continue` answers the same letter on a
dropped stream's row inside the same mode, and the two never stand on one row,
because a drop row is not a reply, so the row under the cursor says which one
the letter is.

One key at the input spends nothing from the free set because it takes an
arrow in the one state where the arrow does nothing: `draft.take_suggestion`
is `→` in the draft group, live only on an empty draft with a suggested next
step drawn in it, and it puts that step in the draft with the cursor at its
end. An empty draft has no cursor to move right past, so no reader's reflex
lands somewhere new; with a single character in the box the arrow is the
line editor's again ([the next step is offered, not
typed](../capabilities/chat.md#the-next-step-is-offered-not-typed)).

Reading mode spends the two bare arrows `←` and `→` for `reading.strip_left`
and `reading.strip_right`, which walk the cursor along an open card's strip.
They take nothing from the free set: they are bare arrows on a takeover, where
nothing else is listening, and the draft's `→` for `draft.take_suggestion` is
the input's, never up while reading mode holds the keyboard.

Nothing ships on alt, so every alt letter is left to a keymap file on Linux
and Windows — where it costs nothing — apart from the six the textarea holds
and `alt+0` … `alt+9`, which GNOME Terminal switches tabs with; on a Mac one
costs the Option setting, which the doctor's row then reads.

## Sources

- Apple, Mac keyboard shortcuts: https://support.apple.com/en-us/102650
- Apple, Mission Control and Spaces: https://support.apple.com/guide/mac-help/open-windows-spaces-mission-control-mh35798/mac
- Apple, Terminal keyboard shortcuts: https://support.apple.com/guide/terminal/keyboard-shortcuts-trmlshtcts/mac
- Microsoft, keyboard shortcuts in Windows: https://support.microsoft.com/en-us/windows/keyboard-shortcuts-in-windows-dcc61a57-8ff0-cffe-9796-cb9706c75eec
- Microsoft, Windows Terminal actions and default bindings: https://learn.microsoft.com/en-us/windows/terminal/customize-settings/actions
- GNOME Terminal keyboard shortcuts: https://help.gnome.org/users/gnome-terminal/stable/adv-keyboard-shortcuts.html.en
- GNOME Shell keyboard shortcuts: https://help.gnome.org/users/gnome-help/stable/shell-keyboard-shortcuts.html.en
- iTerm2, Keys profile preferences (the Option key): https://iterm2.com/documentation-preferences-profiles-keys.html
- tmux(1) and screen(1) for the prefixes; termios(3) for the line discipline
