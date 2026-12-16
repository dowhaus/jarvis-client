# jarvis-client

Minimal Go CLI client for testing Jarvis (or any LiteLLM model route) from the terminal without MCP/agent tool bloat.

## Setup

Copy `cmd/jarvis-client/config.example.json` to `config.json` (gitignored) in the same directory or `~/.config/jarvis-client/config.json` and fill in your LiteLLM API key:

```sh
cd cmd/jarvis-client
cp config.example.json config.json
```

Alternatively, export `JARVIS_API_KEY` or `LITELLM_API_KEY`.

### Home Assistant Integration

To give the model live Home Assistant entities, areas, and Assist-style tools (`HassTurnOn`, `HassTurnOff`, `HassLightSet`, `HassSetPosition`, `HassClimateSetTemperature`, `HassGetState`, `call_service`), set `ha_url` and `ha_token` in `config.json`, export `HASS_URL` and `HASS_TOKEN`, or let `jarvis-client` read `~/.config/homeassistant/env` automatically.

By default, mutating Home Assistant tool calls run in **dry-run mode** and print `would call ...` without changing device state. Pass `--update` (`-u`) to execute real Home Assistant service calls.

## Usage

Interactive chat:

```sh
go run .
```

One-shot prompt:

```sh
go run . -p "what is the capital of Oregon?"
echo "say ok" | go run .
```

Flags:

- `--config`, `-c`: path to `config.json` (defaults to `./config.json` or `~/.config/jarvis-client/config.json`)
- `--url`: override `base_url`
- `--model`, `-m`: override `model` (default `jarvis`)
- `--api-key`: override `api_key`
- `--system`, `-s`: override `system_prompt`
- `--ha-url`: override `ha_url`
- `--ha-token`: override `ha_token`
- `--ha-domains`: comma-separated Home Assistant domains to expose (defaults to controllable domains; `*` for all)
- `--ha-agent`: Home Assistant conversation agent ID (e.g. `conversation.jarvis`) to test HA Assist directly via `/api/conversation/process`
- `--update`, `-u`: execute Home Assistant service calls instead of dry-run
- `--prompt`, `-p`: one-shot prompt (also reads piped stdin; omits both for REPL)
- `--show-thinking`: print `reasoning_content` when returned by the model
- `--no-tools`: disable simulated Home Assistant dry-run tools (enabled by default, printing `would ...` for any tool call)

## License

BSD 2-Clause License — see [LICENSE](LICENSE).
