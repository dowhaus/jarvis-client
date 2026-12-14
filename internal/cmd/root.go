// Package cmd wires CLI flags and runs jarvis-client.
package cmd

import (
	"strings"

	"github.com/dowhaus/apprun"
	"github.com/dowhaus/jarvis-client/internal/chat"
	"github.com/dowhaus/jarvis-client/internal/client"
	"github.com/dowhaus/jarvis-client/internal/config"
	"github.com/dowhaus/jarvis-client/internal/ha"
)

// RootCmd registers CLI flags and returns the root command runner.
func RootCmd(c *apprun.Cmd) func() error {
	c.RegisterString("config", "c", "", "path to config.json")
	c.RegisterString("url", "", "", "LiteLLM OpenAI-compatible base URL")
	c.RegisterString("model", "m", "", "model name")
	c.RegisterString("api-key", "", "", "LiteLLM API key")
	c.RegisterString("system", "s", "", "system prompt")
	c.RegisterString("prompt", "p", "", "one-shot prompt (reads stdin if piped; otherwise starts REPL)")
	c.RegisterBool("show-thinking", "", false, "print reasoning_content before the reply")
	c.RegisterBool("no-tools", "", false, "disable simulated Home Assistant tools")

	return func() error {
		cfg, err := config.Load(
			c.GetString("config"),
			[]string{"."},
			config.Config{
				BaseURL:      c.GetString("url"),
				APIKey:       c.GetString("api-key"),
				Model:        c.GetString("model"),
				SystemPrompt: c.GetString("system"),
			},
		)
		if err != nil {
			return err
		}

		apiClient, err := client.New(cfg.BaseURL, cfg.APIKey, cfg.Model)
		if err != nil {
			return err
		}

		var tools []client.ToolDefinition
		if !c.GetBool("no-tools") {
			tools = ha.Tools()
		}

		showThinking := c.GetBool("show-thinking")
		ctx := c.Context()

		if prompt := strings.TrimSpace(c.GetString("prompt")); prompt != "" {
			return chat.RunOneShot(ctx, apiClient, cfg.SystemPrompt, prompt, tools, c.Stdout(), showThinking)
		}
		if c.HasPipedStdin() {
			data, err := c.ReadStdinBytes()
			if err != nil {
				return err
			}
			return chat.RunOneShot(ctx, apiClient, cfg.SystemPrompt, strings.TrimSpace(string(data)), tools, c.Stdout(), showThinking)
		}
		return chat.RunREPL(ctx, apiClient, cfg.SystemPrompt, tools, c.Stdin(), c.Stdout(), showThinking)
	}
}
