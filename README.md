# monet

`monet` is a small Go MVP for a local coding agent in the style of Claude Code or Codex.

It currently focuses on the core runtime:

- a CLI entrypoint
- interactive and one-shot execution modes
- an agent loop with tool calling
- an OpenAI-compatible chat completions client
- local file and search tools
- patch-based editing
- controlled shell execution
- local skill loading

The project uses only the Go standard library.

## Docs

- `docs/product-design.md`: 中文产品设计文档，定义产品定位、交互心智、信任模型和“简单可信赖”的设计原则
- `docs/system-design.md`: architecture, runtime flow, tool layer, and patch engine design
- `docs/requirements.md`: 中文需求文档，定义目标用户、功能需求、skill 需求和验收标准
- `docs/development-plan.md`: 中文开发计划，包含交互式 CLI、技能系统、审批和记忆路线图

## Project Layout

```text
cmd/monet            CLI entrypoint
internal/agent       agent loop and orchestration
internal/console     interactive terminal input handling
internal/config      layered defaults / config / env resolution
internal/contextmgr  session history compaction
internal/i18n        zh/en language catalog
internal/llm         provider types
internal/llm/openai  OpenAI-compatible client
internal/policy      approval policy and CLI approver
internal/sessionstore session save/load helpers
internal/skills      local skill discovery and prompt building
internal/tools       local tools for files, search, edits, shell
```

## Usage

Build the local binary:

```bash
./scripts/build.sh
```

Optional environment variables:

- `OUTPUT`: output path for the binary, defaults to `./monet`
- `PACKAGE`: Go package to build, defaults to `./cmd/monet`
- `GOCACHE`: Go build cache directory, defaults to `/tmp/monet-go-build-cache`

Set an API key and run a prompt:

```bash
OPENAI_API_KEY=your-key \
go run ./cmd/monet -prompt "Summarize this repository and suggest next steps."
```

If `-prompt` is omitted and there is no positional prompt argument, `monet` behaves like this:

- when stdin is a terminal, it enters interactive mode
- when stdin is piped, it reads the piped content as a one-shot prompt
- in interactive mode, Monet prints a waiting notice if the model response is slow
- in interactive mode, Monet also shows tool execution progress lines during long tasks

Useful flags:

- `-root`: workspace root to operate in. Defaults to the current directory.
- `-config`: optional config file path. When omitted, Monet will look for `~/.config/monet/config.json` and `<root>/.monet.json`.
- `-skills-dir`: skills directory. Defaults to `skills` under the workspace root.
- `-session-file`: optional path to save session state for later resume.
- `-log-file`: optional JSONL task log file.
- `-resume`: resume from the existing session file.
- `-skill`: activate a skill by name. Can be repeated or comma-separated.
- `-lang`: output language for CLI prompts and default answer preference. Supported values: `zh`, `en`.
- `-model`: model name. Defaults to `gpt-4.1-mini`.
- `-base-url`: OpenAI-compatible API base URL. Defaults to `https://api.openai.com/v1`.
- `-request-timeout-sec`: provider HTTP timeout in seconds. Defaults to 300.
- `-auto-approve`: automatically approve edit and shell actions.
- `-allow-shell`: allow the model to execute shell commands in the workspace. When omitted, `run_command` is not exposed to the model.
- `-max-history-messages`: keep only the most recent messages and compact older history into a session summary.
- `-max-steps`: maximum tool-call rounds before the agent stops.

Examples:

```bash
go run ./cmd/monet -prompt "List the main packages in this repo."
go run ./cmd/monet -allow-shell -prompt "Run the test suite and fix the failing test."
go run ./cmd/monet -root ../another-repo -prompt "Find all TODOs in the backend."
go run ./cmd/monet -skill backend-review -prompt "Review the backend changes in this repo."
go run ./cmd/monet -lang zh -prompt "总结这个仓库"
go run ./cmd/monet -session-file .monet/session.json
go run ./cmd/monet -session-file .monet/session.json -resume
go run ./cmd/monet -log-file .monet/task.log -session-file .monet/session.json
go run ./cmd/monet -config .monet.json
echo "Summarize this repo" | ./monet -api-key "$OPENAI_API_KEY" -base-url https://example.com/v1 -model my-model
./monet -api-key "$OPENAI_API_KEY" -base-url https://example.com/v1 -model my-model
```

## Language

`monet` now supports bilingual user-facing output:

- `-lang zh`
- `-lang en`

If `-lang` is not set, Monet falls back to `MONET_LANG`. When that is also unset, it defaults from the local terminal locale when it looks Chinese, otherwise English.

This currently affects:

- CLI interactive text
- approval prompts
- default answer language preference injected into the agent system prompt

## Session Persistence

Monet can persist conversation state to a local file and resume it later.

- `-session-file <path>` saves the current session snapshot after each successful turn
- `-resume` restores the previous session snapshot and active skills from that file
- one-shot mode can also resume and extend a saved session

## Task Logs

Monet can write JSONL task logs for later inspection.

- `-log-file <path>` appends structured events to a log file
- current events include user turns, tool calls, tool results, and assistant responses

The same event stream now also drives interactive progress output for tool calls.

## Config File

Monet now supports a small JSON config file layer.

Lookup order:

1. built-in defaults
2. global config: `~/.config/monet/config.json`
3. workspace config: `<root>/.monet.json`
4. environment variables
5. command-line flags

If you pass `-config <path>`, Monet loads only that file instead of the auto-discovered ones.

Example workspace config:

```json
{
  "model": "gpt-4.1-mini",
  "language": "zh",
  "theme": "ocean",
  "session_file": ".monet/session.json",
  "log_file": ".monet/task.log",
  "request_timeout_sec": 300,
  "max_history_messages": 12,
  "max_steps": 8,
  "allow_shell": true
}
```

Current config-file fields:

- `base_url`
- `model`
- `language`
- `color`
- `theme`
- `skills_dir`
- `session_file`
- `log_file`
- `request_timeout_sec`
- `max_history_messages`
- `max_steps`
- `allow_shell`
- `auto_approve`

`OPENAI_API_KEY` remains environment/flag based by default.

## Skills

`monet` can load local skills from `skills/<name>/SKILL.md`.

Example:

```text
skills/
  backend-review/
    SKILL.md
    references/
    scripts/
    assets/
```

One-shot activation:

```bash
./monet -skill backend-review -prompt "Review the changes in api/"
```

Interactive commands:

- `/skill list`
- `/skill show`
- `/skill use <name>`
- `/skill clear`

On-demand skill resource tools:

- `list_skill_resources`
- `read_skill_resource`

## Approvals

`apply_patch`, `run_command`, `git_add`, and `git_commit` now go through an approval layer. For `git_commit`, the prompt also shows the current branch context and warns on `main`/`master` or detached HEAD.

- In interactive mode, Monet will ask before executing them.
- You can answer `y`, `n`, or `a` to always allow that tool for the current session.
- In non-interactive mode, approval-required actions are rejected unless you pass `-auto-approve`.

## Current Tools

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
- `run_command` when `-allow-shell` is enabled

`git_status` and `git_diff` are read-only and stay scoped to the current workspace path.
`git_add` stages only explicit workspace paths.
`git_commit` commits already staged changes and currently requires the workspace root to be the repository root.

## Patch Format

`apply_patch` accepts a patch string in this shape:

```text
*** Begin Patch
*** Add File: hello.txt
+hello
*** Update File: main.go
@@
-fmt.Println("old")
+fmt.Println("new")
*** Delete File: old.txt
*** End Patch
```

For updates, use hunks with lines prefixed by:

- space for unchanged context
- `-` for removed lines
- `+` for added lines

## Notes

- This is still an MVP. It has basic session history compaction, but does not yet include checkpointing or model-based summarization.
- If you publish this module, you will likely want to replace the local module path in `go.mod`.

## License

MIT. See `LICENSE`.
