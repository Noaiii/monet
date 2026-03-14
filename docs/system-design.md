# System Design

## Overview

`monet` is a local coding agent runtime written in Go. Its current scope is a small, buildable MVP that can:

- run in interactive CLI mode or one-shot mode
- call an OpenAI-compatible chat completions API
- expose local tools to the model
- apply text patches to files in a workspace
- load local skills and inject their instructions into the active session
- route mutating actions through an approval policy
- localize CLI and approval output in Chinese or English
- optionally run shell commands inside that workspace

The project is intentionally small and uses only the Go standard library.

## Goals

- Keep the runtime simple enough to understand end to end.
- Preserve a clear separation between agent orchestration, model provider, and tools.
- Make local file operations safe by constraining all paths to a workspace root.
- Prefer patch-based edits over full-file rewrites.
- Provide a base that can later grow into approvals, memory, and richer execution policies.

## Non-Goals

- Multi-user service deployment
- Browser UI
- Distributed execution
- Persistent session storage
- Full unified diff compatibility
- Production-grade sandboxing

## High-Level Architecture

```text
+-------------+      +----------------+      +----------------------+
| CLI         | ---> | Agent Runtime  | ---> | OpenAI-Compatible    |
| cmd/monet   |      | internal/agent |      | Provider Client      |
+-------------+      +----------------+      +----------------------+
        |                    |
        |                    v
        |             +--------------+
        +-----------> | Tool Layer   |
                      | internal/tools
                      +--------------+
        |
        v
  +--------------+
  | Skill Store  |
  | internal/skills
  +--------------+
        |
        v
  +--------------+
  | Policy Layer |
  | internal/policy
  +--------------+
        |
        v
  +--------------+
  | I18N Layer   |
  | internal/i18n
  +--------------+
        |
        v
  +----------------+
  | Context Layer  |
  | internal/contextmgr
  +----------------+
```

The main execution path is:

1. The CLI parses flags and resolves the workspace root.
2. The CLI chooses interactive mode, `-prompt` mode, or stdin pipeline mode.
3. The CLI loads explicitly selected local skills from the skill store.
4. The CLI resolves the active output language and message catalog.
5. The CLI creates a session-scoped approver based on terminal mode and flags.
6. The runtime builds an LLM client and registers the available tools.
7. The agent session sends a system prompt plus the current conversation to the model.
8. The model either returns a final answer or a set of tool calls.
9. Before running a risky tool, the session asks the approval policy for permission.
10. Tool outputs are fed back into the conversation as `tool` messages.
11. The loop continues until the model returns a final answer or the step limit is reached.

## Component Breakdown

### CLI Layer

Location: `cmd/monet`

Responsibilities:

- parse runtime flags
- choose between interactive and one-shot execution
- load API settings from environment variables
- resolve the absolute workspace root
- load and activate explicit skills
- select the active UI language
- create session-scoped approval behavior
- create the agent runtime and start execution
- connect process cancellation to `SIGINT`

The CLI is intentionally thin. It should stay as a composition layer, not a business-logic layer.

### Agent Runtime

Location: `internal/agent`

Responsibilities:

- hold tool definitions and dispatch table
- create reusable conversation sessions
- construct the system prompt
- manage the conversation loop
- invoke the LLM client
- execute tool calls and append results back into the message history
- stop after a configurable maximum number of steps

The runtime is stateful per session within one invocation but not persistent across invocations.

### Skill Layer

Location: `internal/skills`

Responsibilities:

- discover local skills from a configured skills directory
- load `SKILL.md` by skill name
- extract a short description for listing and inspection
- build a system-prompt addition from the active skills

Current behavior:

- skills are activated explicitly through `-skill` or `/skill use <name>`
- a skill is currently defined by `skills/<name>/SKILL.md`
- active skills are injected into the session system prompt
- the injected skill prompt includes a lightweight resource manifest for `references/`, `scripts/`, and `assets/`
- skill resources can be listed and read on demand through dedicated tools

### Policy Layer

Location: `internal/policy`

Responsibilities:

- decide whether a tool call needs approval
- prompt the user before risky actions in interactive mode
- reject risky actions in non-interactive mode unless explicitly auto-approved
- remember session-scoped approvals for repeated tool usage

Current behavior:

- `apply_patch` requires approval
- `run_command` requires approval
- users can answer `y`, `n`, or `a` in interactive mode
- `-auto-approve` bypasses the prompt layer

### I18N Layer

Location: `internal/i18n`

Responsibilities:

- normalize the requested output language
- provide localized CLI and approval messages
- provide the default answer-language instruction for the agent system prompt

Current behavior:

- supports `zh` and `en`
- localizes interactive CLI text
- localizes approval prompts
- injects the preferred answer language into the agent system prompt

### Context Layer

Location: `internal/contextmgr`

Responsibilities:

- cap the number of recent messages retained in a session
- summarize older conversation turns into a compact system-prompt addition
- reduce unbounded growth in long interactive sessions

Current behavior:

- the session keeps only the most recent `max-history-messages`
- older messages are converted into a simple textual summary
- the summary is injected as `conversation_summary` in the session system prompt

This is a heuristic compactor, not a token-aware or model-based summarizer.

### Session Persistence Layer

Location: `cmd/monet`, `internal/agent`

Responsibilities:

- snapshot the in-memory session state into a JSON file
- restore prior messages and system additions on startup
- persist active skill selections alongside the session snapshot
- support resume for interactive and one-shot executions

Current behavior:

- `-session-file` enables session state persistence
- `-resume` restores the previous session snapshot from that file
- interactive mode saves after successful turns and state-changing commands
- one-shot mode can continue from a saved session and write back the updated state

### Task Logging Layer

Location: `internal/tasklog`, `internal/agent`

Responsibilities:

- record structured task events as JSONL
- capture user turns, tool calls, tool results, and assistant responses
- keep logging optional so normal CLI usage stays lightweight

Current behavior:

- `-log-file` enables append-only task logs
- the agent emits structured events through a lightweight sink interface
- the default logger writes one JSON object per line for easy grep and offline analysis
- interactive mode can attach a console reporter to the same event stream for live tool progress output

### LLM Provider Layer

Location: `internal/llm`, `internal/llm/openai`

Responsibilities:

- define provider-agnostic request and response types
- translate internal message and tool definitions into provider payloads
- submit requests to an OpenAI-compatible API
- decode normal assistant messages and tool calls

The abstraction is deliberately narrow. It currently supports one operation: create a chat completion with optional tools.

### Tool Layer

Location: `internal/tools`

Responsibilities:

- define a stable tool interface
- expose JSON-schema-like tool definitions to the model
- validate inputs for each tool
- enforce workspace path boundaries
- return plain-text tool outputs that are easy for the model to consume

Current tools:

- `list_files`
- `read_file`
- `search_text`
- `list_skill_resources`
- `read_skill_resource`
- `git_status`
- `git_diff`
- `git_add`
- `git_commit`
- `apply_patch`
- `run_command`

## Workspace Safety Model

All file-oriented tools resolve user-provided paths relative to a configured workspace root.

Rules:

- relative paths are joined to the workspace root
- absolute paths are allowed only if they still resolve inside the workspace root
- any path that escapes the root is rejected
- some large or binary files are skipped or rejected

This is a minimal local safety model, not a hardened sandbox.

## Edit Model

The runtime prefers patch-based edits instead of raw full-file replacement.

### Patch Tool

Location: `internal/tools/patch.go`

Supported actions:

- `Add File`
- `Update File`
- `Delete File`
- `Move to`

Patch structure:

```text
*** Begin Patch
*** Update File: internal/agent/agent.go
@@
 func run() error {
-    return old()
+    return new()
 }
*** End Patch
```

Design choices:

- patches are text-oriented and intentionally simpler than full unified diff
- each update hunk is matched using its old block, built from context lines and removed lines
- the engine rejects ambiguous matches instead of guessing
- writes are done through a temporary file plus rename

This design favors correctness and predictable behavior over diff format completeness.

## Shell Execution Model

Location: `internal/tools/shell.go`

`run_command` is optional and must be enabled through the CLI flag `-allow-shell`.

Current behavior:

- commands run in the workspace root
- execution is bounded by a timeout
- stdout and stderr are captured
- output is truncated to a fixed maximum size

This is useful for build, test, and inspection loops, but it is not yet approval-gated.

## Git Inspection Model

Location: `internal/tools/git.go`

`git_status`, `git_diff`, `git_add`, and `git_commit` provide Git-aware workflow support for the current workspace.

Current behavior:

- all Git commands execute `git` in the workspace root
- `git_status` and `git_diff` can be limited to a file or subdirectory inside the workspace
- `git_diff` supports staged and unstaged views
- `git_add` stages only explicit workspace paths
- `git_commit` operates only when the workspace root is the repository root
- Git output is truncated to avoid blowing up context
- non-repository workspaces return a clear error
- `git_add` and `git_commit` are approval-gated

## Request and Message Flow

The runtime internally uses a provider-neutral message model:

- `system`
- `user`
- `assistant`
- `tool`

When the provider returns tool calls, the runtime:

1. appends the assistant message containing those tool calls
2. executes each tool call in order
3. appends each tool result as a `tool` message
4. sends the expanded conversation back to the provider

This loop is small but sufficient for the classic inspect-edit-run-answer workflow, and the session can carry history across multiple interactive turns.

## Error Handling

The runtime currently uses simple fail-fast behavior:

- invalid CLI input returns an error immediately
- provider request failures stop the run
- unknown tools are returned to the model as tool errors
- tool execution errors are turned into plain-text `ERROR:` payloads
- exceeding the maximum step count returns an error

This keeps the control flow explicit, but it does not yet provide retries, rollback, or recovery points.

## Testing Strategy

The current test suite focuses on tool correctness:

- path escape rejection
- text search
- patch add, update, move, and delete flows
- ambiguous patch rejection

This is appropriate for the MVP because the tool layer contains most of the mutation risk.

## Known Limitations

- No persistent session memory
- No streaming responses
- No rich interactive terminal UX
- No context compaction or summarization
- No git-aware change planning
- No retry or resume support
- Patch matching is simpler than a full diff engine
- Approval is currently session-local and terminal-oriented

## Planned Evolution

The next logical layers are:

1. Approval policy
   Require confirmation before file mutations and shell execution.
2. Session state
   Add checkpoints, resumable runs, and lightweight memory.
3. Context management
   Summarize prior steps and select only relevant files.
4. Richer patch semantics
   Improve hunk matching and diff interoperability.
5. Better execution UX
   Add streaming output, progress events, and interactive review.

## Directory Map

```text
cmd/monet
  CLI entrypoint

internal/agent
  conversation loop and tool dispatch

internal/config
  environment-backed runtime settings

internal/llm
  provider-neutral request and response types

internal/llm/openai
  OpenAI-compatible HTTP client

internal/tools
  file, patch, search, and shell tools

docs
  project documentation
```
