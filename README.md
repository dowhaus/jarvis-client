# jarvis-client

Minimal Go CLI client for testing Jarvis (or any LiteLLM model route) from the terminal without MCP/agent tool bloat.

## Setup

Copy `config.example.json` to `config.json` (gitignored) or `~/.config/jarvis-client/config.json` and fill in your LiteLLM API key:

```sh
cp config.example.json config.json
```

Alternatively, export `JARVIS_API_KEY` or `LITELLM_API_KEY`.

## Usage

Interactive chat:

```sh
go run ./cmd/jarvis-client
```

One-shot prompt:

```sh
go run ./cmd/jarvis-client -p "what is the capital of Oregon?"
echo "say ok" | go run ./cmd/jarvis-client
```

Flags:

- `--config`, `-c`: path to `config.json` (defaults to `./config.json` or `~/.config/jarvis-client/config.json`)
- `--url`: override `base_url`
- `--model`, `-m`: override `model` (default `jarvis`)
- `--api-key`: override `api_key`
- `--system`, `-s`: override `system_prompt`
- `--prompt`, `-p`: one-shot prompt (also reads piped stdin; omits both for REPL)
- `--show-thinking`: print `reasoning_content` when returned by the model
- `--no-tools`: disable simulated Home Assistant dry-run tools (enabled by default, printing `would ...` for any tool call)

## License

BSD 2-Clause License — see [LICENSE](LICENSE).
