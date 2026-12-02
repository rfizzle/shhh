# Capabilities

What shhh can do, and why each thing exists. One document per capability;
none of them names a Go symbol (see [the rules](../README.md#the-four-rules)).

Extension happens at the seams rather than through a registry: every seam is a
file under the project directory — skills, hooks, MCP server definitions,
agent profiles, stage prompts, quality suites, the project's own settings, the
backlog profile — read only once you have said the checkout is trusted.

| Document | What it covers |
|---|---|
| [`generation.md`](generation.md) | Turning a sentence into a command, and everything around that decision |
| [`chat.md`](chat.md) | The conversation: answers, reads, delegates to read-only personas, changes nothing |
| [`coding-agent.md`](coding-agent.md) | The agent that edits, runs and checks its own work |
| [`subagents.md`](subagents.md) | Handing part of a job to a child agent |
| [`headless.md`](headless.md) | Driving it without the screen: the exit codes, the event stream, the protocol another client drives a session through, and what a run with nobody watching does not get |
| [`skills.md`](skills.md) | Folders of instructions for one kind of task, loaded when a task matches |
| [`mcp.md`](mcp.md) | Tools from outside: MCP servers the person defined, what they may do, and who may start one |
| [`hooks.md`](hooks.md) | Your own commands at the seams the session already has: before a tool, after it, at a turn's close, at a session's start |
| [`todo.md`](todo.md) | The project's backlog: items as files, what is ready, what is archived |
| [`secrets.md`](secrets.md) | Values commands can use and the model never sees |
| [`approvals-and-safety.md`](approvals-and-safety.md) | Deciding whether something runs, with the facts in hand |
| [`testing.md`](testing.md) | What a passing quality check proves, and where each test tier runs |
| [`evals.md`](evals.md) | Judging a change to a prompt by a check that decides, not by reading the transcript |
| [`benchmarks.md`](benchmarks.md) | Running a public benchmark (Terminal-Bench) against shhh, how a run is reproduced, and what is not measured yet |
| [`containment.md`](containment.md) | What an approved command can actually reach |
| [`providers.md`](providers.md) | The LLM backends, gateways, and how failures are classified |
| [`chatgpt-plan.md`](chatgpt-plan.md) | Signing in with a ChatGPT plan instead of an API key: what it costs, where the sign-in lives, how it stays fresh, and what the route cannot do |
| [`sessions-and-memory.md`](sessions-and-memory.md) | History, resumable sessions, durable memory, metrics |
| [`reports.md`](reports.md) | Answers that are pages: local graphical report views, stored and served |
| [`evidence.md`](evidence.md) | Reducing bulky tool output, and keeping the original retrievable |
| [`configuration.md`](configuration.md) | Settings, resolution order, and diagnostics |
