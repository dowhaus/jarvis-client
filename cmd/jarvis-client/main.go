package main

import (
	"github.com/dowhaus/apprun"
	"github.com/dowhaus/jarvis-client/internal/cmd"
)

func main() {
	app := apprun.NewCLI(
		cmd.RootCmd,
		"jarvis-client",
		"Interactive and one-shot CLI client for Jarvis via LiteLLM",
		apprun.WithNoDefaultFlags(),
	)
	app.Run()
}
