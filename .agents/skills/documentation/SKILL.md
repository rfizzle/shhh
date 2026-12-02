---
name: documentation
description: shhh's delta on project-docs — which documents code cites (docs/interface/ and docs/capabilities/), the citation example, the goldens and make design as the record of visual specification, and where the model reads a rule (a definition's schema or description, a toolbox line, a prompt paragraph). Use alongside project-docs when writing a comment that cites docs/, or when a change moves what the model is told. The general rules (where a fact belongs, the citation convention, what a comment has to earn, work-item ids, references in data) are project-docs, not this skill.
---

# Documentation: shhh's delta

`project-docs` is the standard for the document set and for comments; read it
first. This skill holds only what shhh adds to it.

## What code cites

Two directories carry the decisions code cites:

| Where | Question it answers |
|---|---|
| `docs/capabilities/` | What can it do, and why does that exist? |
| `docs/interface/` | What must every surface obey? |

```go
// Commands always carry the mutation rail: shhh cannot know whether a command
// wrote something, so it assumes it did.
// See docs/interface/principles.md#weight-tracks-risk.
```

The goldens and `make design` are the record of exact visual specification:
what a surface looks like, exactly, is never written in prose in `docs/`.

## Where the model reads it

A tool, an argument, a refusal or a mode is something the model has to be
told, and it is told through three channels: the definition's schema or
description, the toolbox line, and a prompt paragraph. The base prompt names
no tool: the toolset depends on the machine, and a model promised a tool it
lacks tries to use it
(`docs/capabilities/coding-agent.md#the-agent-knows-what-this-machine-has`).

The line the model reads says what to do. The reason it says so goes in the
doc the line cites, like any other decision. The commonest failure is the
first channel written as a label — a property the model can see and cannot
judge when to pass:

```go
// Before: says what it is. The model passes it always or never.
"steps": {"type": "integer", "description": "Optional number of steps"},

// After: says when to pass it, and when not to.
"steps": {"type": "integer", "description": "Optional number of steps this task breaks into (max 20). Pass it when you can name the steps up front: the agent's lane then shows progress against it instead of a spinner. Leave it out rather than guessing — an invented denominator is worse than none."},
```

## Before you finish

- Does the change move what the model reads — a definition's schema or
  description, a toolbox line, a prompt paragraph? Then say which, and cite
  the section that holds the reason; if it moves none, say that.
