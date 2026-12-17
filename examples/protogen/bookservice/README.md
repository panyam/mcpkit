# BookService, protoc-gen-mcp Example

An MCP server generated from an annotated proto service. protokit's `protoc-gen-mcp` writes the
code, and `ext/protomcp` registers it with an mcpkit server. The service uses all three MCP
primitives, plus completion, sampling and elicitation.

## MCPKit Features Used

| Category | Feature |
|----------|---------|
| Extension | `ext/protomcp`, the mcpkit adapter for protokit's `protoc-gen-mcp` |
| Generator | [`protoc-gen-mcp`](https://github.com/panyam/protokit/tree/main/mcp) and its `runtime` package |
| MCP primitives | Tools, Resources (templates), Prompts, Completions, Sampling, Elicitation |
| Proto annotations | `mcp_tool`, `mcp_resource`, `mcp_prompt`, `mcp_service`, `mcp_sampling`, `mcp_elicit` from `buf.build/protokit/mcp` |

## What it shows

| Proto annotation | MCP primitive | Generated names |
|-----------------|---------------|-----------------|
| `mcp_tool` | Tool | `books_search` (with result summary + structured output) |
| `mcp_resource` | Resource template | `book://{book_id}`, `author://{author_id}/books` |
| `mcp_prompt` | Prompt | `books_summarize`, `books_recommend_books` |
| `mcp_service` | Namespace | All names prefixed with `books_` |

## Try it in your browser

[panyam.github.io/mcpkit/try/protogen-bookservice](https://panyam.github.io/mcpkit/try/protogen-bookservice/) runs this server in a
browser tab, with nothing to install. Search the catalog, read a book resource, and fill in a prompt.
The prompt's `book_id` argument offers completions from the server as you type.
It opens on the stateless wire, and a button switches to the older session wire.
`just serve-web` builds and serves the same page on `http://localhost:8788/`.

## Quick start

```bash
just generate   # Generate Go code from protos (buf runs protoc-gen-mcp with go run)
just run        # Start MCP server on :8080
```

`main.go` registers the generated code through the adapter:

```go
adapter := protomcp.New(srv)
if err := booksv1.RegisterBookServiceMCP(adapter, impl); err != nil {
	log.Fatal(err)
}
```

## Testing

```bash
go test -v .    # Run e2e tests (tool calls, resource reads, prompt listing)
```

## Prompts to try

- "Search for books about Go programming" calls the `books_search` tool
- "Tell me about book 1" reads the `book://{book_id}` resource
- "What books has author 1 written?" reads the `author://{author_id}/books` resource
- "Summarize the book collection" uses the `books_summarize` prompt
- "Recommend books for someone learning distributed systems" uses the `books_recommend_books` prompt

## Add to Claude Desktop

Add this to your `claude_desktop_config.json` (or VS Code MCP settings):

```json
{
  "mcpServers": {
    "bookservice": {
      "command": "go",
      "args": ["run", "."],
      "cwd": "/path/to/mcpkit/examples/protogen/bookservice",
      "transport": "streamable-http",
      "url": "http://localhost:8080/mcp"
    }
  }
}
```

Or if you've built the binary:

```json
{
  "mcpServers": {
    "bookservice": {
      "command": "/path/to/mcpkit/examples/protogen/bookservice/bin/bookservice",
      "transport": "streamable-http",
      "url": "http://localhost:8080/mcp"
    }
  }
}
```

## Screenshots

### Tools, resources, and prompts generated from proto annotations

![BookService Tools](screenshots/bookservice-tools.png)

### Search results for "Go programming"

![Search Results](screenshots/search-results.png)

## Add to Claude Code

```bash
claude mcp add bookservice --transport streamable-http http://localhost:8080/mcp
```

Or in `.claude/settings.json`:

```json
{
  "mcpServers": {
    "bookservice": {
      "type": "streamable-http",
      "url": "http://localhost:8080/mcp"
    }
  }
}
```

## Next steps

- [Getting started](../../getting-started/)
- [protoc-gen-mcp](https://github.com/panyam/protokit/blob/main/mcp/README.md)
- [ext/protomcp](../../../ext/protomcp/README.md)
