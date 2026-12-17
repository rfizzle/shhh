# Compatibility

What shhh promises not to break. The promise is made from 1.0 and holds for
every 1.x release; a change that breaks it waits for 2.0. It is short on
purpose, so that each line of it can be kept.

## What is kept

Within 1.x, these do not break:

- **Documented commands and flags.** A command or flag this documentation
  names is not removed, and does not change meaning. A new command or flag may
  appear in any release.
- **The exit codes of a headless run**, as
  [`capabilities/headless.md`](capabilities/headless.md#the-exit-code-is-the-contract)
  states them.
- **The shapes of `--output json` and `--output jsonl`.** A field may be added.
  A field is never removed and never changes its type.
- **Config keys.** A key a release reads keeps its meaning and its type. The
  keys are listed in
  [`capabilities/configuration.md`](capabilities/configuration.md#every-setting).
- **The keymap file and the providers file.** A file written for one 1.x
  release is read by every later one, to the same effect. See
  [the keymap file](capabilities/configuration.md#the-keymap-file) and
  [providers](capabilities/providers.md#a-gateway-is-a-provider-with-addresses-inside-it).
- **The store.** Any 1.x release opens a store an earlier 1.x release wrote. An
  older 1.x release opens a store a newer one has migrated and works for what
  it knew:
  [`capabilities/sessions-and-memory.md`](capabilities/sessions-and-memory.md#an-older-build-opens-a-newer-store).

## What is not kept

These change in any release, and a change to one is not a break:

- **The screen**: layout, wording, colour, keys drawn on it, and the goldens
  that record them.
- **What the model reads**: the wording of a refusal, a prompt, a tool
  description.
- **The classifier's verdicts.** A model decides them, and a model's answer is
  not the same twice.
- **The session record's vocabulary**: the names and values `shhh observe`
  reads.
- **Hidden flags**, and anything marked experimental.
- **MCP sign-in.** shhh does not carry one in 1.0, and
  [`capabilities/mcp.md`](capabilities/mcp.md#shhh-speaks-the-protocol-and-nothing-else)
  says what to put in front of a server that needs it.

## What is marked experimental

A command that is not ready to be promised says so in its `--help`, where a
person meets it, and is outside what is kept for as long as it says so.

- **`shhh serve`**, and the protocol it speaks, are experimental for 1.0.

## How a covered thing is retired

A covered command, flag, key or file is retired in two steps. A release
announces the retirement in the changelog. The thing is removed only in a
major version, and not before.

A renamed setting is retired the same way: from 1.0 its old spelling keeps
working, with a notice naming the new one, until the next major version
([how](capabilities/configuration.md#a-renamed-key-keeps-working)).

## A fix for a bypass can change behaviour

A fix that closes a bypass of an approval, the deny list, the containment or
the secret scrub may change behaviour in a patch release, even where the
behaviour was covered above. The changelog announces it. A promise to keep a
way past a safety rule would be a promise to keep a defect.

## Commands and flags are named

Every command and flag the built binary lists in its `--help` is named in a
document in this tree, or is covered by the mark above. The
[capabilities](capabilities/README.md) documents are where each one is
described, beside the reason it exists.
