# monet

[English](README.md) | [简体中文](README.zh-CN.md)

`monet` is a local coding agent CLI written in Go, inspired by tools like Claude Code and Codex.
It runs in your workspace, talks to OpenAI-compatible models, and helps with file inspection, patch-based edits, Git-aware changes, and optional shell execution.

## Highlights

- Interactive mode by default when stdin is a terminal
- One-shot mode with `-prompt` or positional arguments
- Pipe mode for script-friendly usage
- OpenAI-compatible provider support
- Patch-based file editing with local safety checks
- Optional shell execution behind `-allow-shell`
- Approval flow for risky actions
- Session resume, task logs, and local skills
- Chinese and English user-facing output

## Quick Start

Build the binary:

```bash
./scripts/build.sh
```

Run a one-shot prompt:

```bash
OPENAI_API_KEY=your-key \
./monet -base-url https://api.openai.com/v1 -model gpt-4.1-mini \
  -prompt "Summarize this repository and suggest next steps."
```

Run in interactive mode:

```bash
./monet -api-key "$OPENAI_API_KEY" -base-url https://example.com/v1 -model my-model
```

Use pipe mode:

```bash
echo "Summarize this repo" | ./monet -api-key "$OPENAI_API_KEY" -base-url https://example.com/v1 -model my-model
```

## How It Works

- If `-prompt` and positional prompt arguments are both absent:
  - terminal stdin: start interactive mode
  - piped stdin: read piped content as a one-shot prompt
- In interactive mode, Monet shows waiting and tool-running status, supports `/status`, `/pause`, `/cancel`, `/continue`, and `/retry`
- Risky actions such as `apply_patch`, `run_command`, `git_add`, and `git_commit` go through approval unless `-auto-approve` is enabled

## Common Flags

- `-base-url`: OpenAI-compatible API base URL
- `-model`: model name
- `-api-key`: API key
- `-root`: workspace root
- `-lang`: `zh` or `en`
- `-allow-shell`: expose shell execution to the model
- `-auto-approve`: auto-approve risky actions
- `-config`: explicit config file path
- `-session-file`: save session state for resume
- `-resume`: restore a saved session
- `-log-file`: write JSONL task logs
- `-skill`: enable one or more local skills
- `-request-timeout-sec`: provider request timeout

Run `./monet -h` for the full flag list.

## Config

Monet supports layered configuration:

1. built-in defaults
2. `~/.config/monet/config.json`
3. `<root>/.monet.json`
4. environment variables
5. command-line flags

Example:

```json
{
  "model": "gpt-4.1-mini",
  "language": "zh",
  "theme": "ocean",
  "session_file": ".monet/session.json",
  "request_timeout_sec": 300,
  "allow_shell": true
}
```

## Skills

Local skills live under `skills/<name>/SKILL.md`.

Example:

```bash
./monet -skill backend-review -prompt "Review the changes in api/"
```

Interactive skill commands:

- `/skill list`
- `/skill show`
- `/skill use <name>`
- `/skill clear`

## Sessions And Logs

- `-session-file <path>` saves session state after each successful turn
- `-resume` restores the saved session and active skills
- `-log-file <path>` appends structured JSONL task events

## Project Layout

```text
cmd/monet             CLI entrypoint
internal/agent        agent loop and orchestration
internal/console      interactive terminal UX
internal/config       config and env resolution
internal/llm/openai   OpenAI-compatible client
internal/policy       approval policy
internal/sessionstore session save/load
internal/skills       local skill loading
internal/tools        file, patch, git, and shell tools
```

## Status

This project is still an MVP, focused on a simple and reliable local coding workflow.

## License

MIT. See `LICENSE`.
