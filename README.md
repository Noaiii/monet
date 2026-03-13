# monet

`monet` is a small Go MVP for a local coding agent in the style of Claude Code or Codex.

It currently focuses on the core runtime:

- a CLI entrypoint
- an agent loop with tool calling
- an OpenAI-compatible chat completions client
- local file and search tools
- patch-based editing
- controlled shell execution

The project uses only the Go standard library.

## Docs

- `docs/system-design.md`: architecture, runtime flow, tool layer, and patch engine design
- `docs/requirements.md`: 中文需求文档，定义目标用户、功能需求、skill 需求和验收标准
- `docs/development-plan.md`: 中文开发计划，包含交互式 CLI、技能系统、审批和记忆路线图

## Project Layout

```text
cmd/monet            CLI entrypoint
internal/agent       agent loop and orchestration
internal/config      environment-backed configuration
internal/llm         provider types
internal/llm/openai  OpenAI-compatible client
internal/tools       local tools for files, search, edits, shell
```

## Usage

Set an API key and run a prompt:

```bash
OPENAI_API_KEY=your-key \
go run ./cmd/monet -prompt "Summarize this repository and suggest next steps."
```

If `-prompt` is omitted and there is no positional prompt argument, `monet` behaves like this:

- when stdin is a terminal, it enters interactive mode
- when stdin is piped, it reads the piped content as a one-shot prompt

Useful flags:

- `-root`: workspace root to operate in. Defaults to the current directory.
- `-model`: model name. Defaults to `gpt-4.1-mini`.
- `-base-url`: OpenAI-compatible API base URL. Defaults to `https://api.openai.com/v1`.
- `-allow-shell`: allow the model to execute shell commands in the workspace.
- `-max-steps`: maximum tool-call rounds before the agent stops.

Examples:

```bash
go run ./cmd/monet -prompt "List the main packages in this repo."
go run ./cmd/monet -allow-shell -prompt "Run the test suite and fix the failing test."
go run ./cmd/monet -root ../another-repo -prompt "Find all TODOs in the backend."
echo "Summarize this repo" | ./monet -api-key "$OPENAI_API_KEY" -base-url https://example.com/v1 -model my-model
./monet -api-key "$OPENAI_API_KEY" -base-url https://example.com/v1 -model my-model
```

## Current Tools

- `list_files`
- `read_file`
- `search_text`
- `apply_patch`
- `run_command` when `-allow-shell` is enabled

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

- This is an MVP. It does not yet include session checkpoints, approval flows, or context summarization.
- If you publish this module, you will likely want to replace the local module path in `go.mod`.
