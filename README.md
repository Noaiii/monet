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
