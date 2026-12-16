// Package cmd wires CLI flags and runs jarvis-client.
package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/dowhaus/apprun"
	"github.com/dowhaus/jarvis-client/internal/chat"
	"github.com/dowhaus/jarvis-client/internal/client"
	"github.com/dowhaus/jarvis-client/internal/config"
	"github.com/dowhaus/jarvis-client/internal/ha"
)

// RootCmd registers CLI flags and returns the root command runner.
func RootCmd(c *apprun.Cmd) func() error {
	c.RegisterString("url", "", "", "LiteLLM OpenAI-compatible base URL")
	c.RegisterString("model", "m", "", "model name")
	c.RegisterString("api-key", "", "", "LiteLLM API key")
	c.RegisterString("system", "s", "", "system prompt")
	c.RegisterString("ha-url", "", "", "Home Assistant base URL (or set HASS_URL)")
	c.RegisterString("ha-token", "", "", "Home Assistant long-lived access token (or set HASS_TOKEN)")
	c.RegisterString("ha-domains", "", "", "comma-separated Home Assistant domains to expose (or * for all)")
	c.RegisterString("ha-agent", "", "", "Home Assistant conversation agent ID (e.g. conversation.jarvis) to test HA Assist directly")
	c.RegisterString("prompt", "p", "", "one-shot prompt (reads stdin if piped; otherwise starts REPL)")
	c.RegisterBool("show-thinking", "", false, "print reasoning_content before the reply")
	c.RegisterBool("no-tools", "", false, "disable Home Assistant tools")

	return func() error {
		var haDomains []string
		if rawDomains := strings.TrimSpace(c.GetString("ha-domains")); rawDomains != "" {
			for d := range strings.SplitSeq(rawDomains, ",") {
				if trimmed := strings.TrimSpace(d); trimmed != "" {
					haDomains = append(haDomains, trimmed)
				}
			}
		}

		cfg, err := config.Load(
			c.GetString("config"),
			[]string{"."},
			config.Config{
				BaseURL:      c.GetString("url"),
				APIKey:       c.GetString("api-key"),
				Model:        c.GetString("model"),
				SystemPrompt: c.GetString("system"),
				HAURL:        c.GetString("ha-url"),
				HAToken:      c.GetString("ha-token"),
				HADomains:    haDomains,
			},
		)
		if err != nil {
			return err
		}

		ctx := c.Context()

		if haAgent := strings.TrimSpace(c.GetString("ha-agent")); haAgent != "" {
			haClient, err := ha.New(cfg.HAURL, cfg.HAToken, nil)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(c.Stderr(), "Home Assistant Assist connected (agent=%s)\n", haAgent); err != nil {
				slog.Debug("write home assistant assist status", "err", err)
			}
			if prompt := strings.TrimSpace(c.GetString("prompt")); prompt != "" {
				return chat.RunHAOneShot(ctx, haClient, haAgent, prompt, c.Stdout())
			}
			if c.HasPipedStdin() {
				data, err := c.ReadStdinBytes()
				if err != nil {
					return err
				}
				return chat.RunHAOneShot(ctx, haClient, haAgent, strings.TrimSpace(string(data)), c.Stdout())
			}
			return chat.RunHAREPL(ctx, haClient, haAgent, c.Stdin(), c.Stdout())
		}

		apiClient, err := client.New(cfg.BaseURL, cfg.APIKey, cfg.Model)
		if err != nil {
			return err
		}

		systemPrompt := cfg.SystemPrompt
		var tools []client.ToolDefinition
		var onTool chat.ToolHandler

		if !c.GetBool("no-tools") {
			if cfg.HAURL != "" && cfg.HAToken != "" {
				haClient, err := ha.New(cfg.HAURL, cfg.HAToken, cfg.HADomains)
				if err != nil {
					return err
				}
				entities, err := haClient.FetchEntities(ctx)
				if err != nil {
					return err
				}
				update := c.GetBool("update")
				if _, err := fmt.Fprintf(c.Stderr(), "Home Assistant connected: %d entities loaded (dry-run=%v)\n", len(entities), !update); err != nil {
					slog.Debug("write home assistant status", "err", err)
				}

				if systemPrompt != "" {
					systemPrompt += "\n\n"
				}
				systemPrompt += ha.FormatContext(entities, time.Now())
				tools = haClient.Tools()
				onTool = func(callCtx context.Context, call client.ToolCall) (string, string) {
					return haClient.ExecuteTool(callCtx, entities, call, update)
				}
			} else {
				tools = ha.Tools()
			}
		}

		showThinking := c.GetBool("show-thinking")

		if prompt := strings.TrimSpace(c.GetString("prompt")); prompt != "" {
			return chat.RunOneShot(ctx, apiClient, systemPrompt, prompt, tools, c.Stdout(), showThinking, onTool)
		}
		if c.HasPipedStdin() {
			data, err := c.ReadStdinBytes()
			if err != nil {
				return err
			}
			return chat.RunOneShot(ctx, apiClient, systemPrompt, strings.TrimSpace(string(data)), tools, c.Stdout(), showThinking, onTool)
		}
		return chat.RunREPL(ctx, apiClient, systemPrompt, tools, c.Stdin(), c.Stdout(), showThinking, onTool)
	}
}
