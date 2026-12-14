package ha_test

import (
	"strings"
	"testing"

	"github.com/dowhaus/jarvis-client/internal/client"
	"github.com/dowhaus/jarvis-client/internal/ha"
)

func TestTools(t *testing.T) {
	tools := ha.Tools()
	if len(tools) != 6 {
		t.Fatalf("len(Tools) = %d, want 6", len(tools))
	}
	for _, tool := range tools {
		if tool.Type != "function" || tool.Function.Name == "" {
			t.Fatalf("invalid tool definition: %+v", tool)
		}
	}
}

func TestSimulate(t *testing.T) {
	cases := []struct {
		name     string
		call     client.ToolCall
		wantLine string
	}{
		{
			name: "turn on named device",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassTurnOn", Arguments: `{"name":"kitchen light","area":"kitchen"}`},
			},
			wantLine: "would turn on kitchen light",
		},
		{
			name: "turn on name plus different area",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassTurnOn", Arguments: `{"name":"ceiling fan","area":"bedroom"}`},
			},
			wantLine: "would turn on bedroom ceiling fan",
		},
		{
			name: "turn off area domain",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassTurnOff", Arguments: `{"area":"living room","domain":"light"}`},
			},
			wantLine: "would turn off living room light",
		},
		{
			name: "turn off area only",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassTurnOff", Arguments: `{"area":"office"}`},
			},
			wantLine: "would turn off office",
		},
		{
			name: "turn off domain only",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassTurnOff", Arguments: `{"domain":"switch"}`},
			},
			wantLine: "would turn off switch",
		},
		{
			name: "turn off default",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassTurnOff", Arguments: ""},
			},
			wantLine: "would turn off device",
		},
		{
			name: "light set brightness and color",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassLightSet", Arguments: `{"name":"desk lamp","brightness":40,"color":"warm white"}`},
			},
			wantLine: "would set desk lamp to brightness 40%, color warm white",
		},
		{
			name: "light set without details",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassLightSet", Arguments: `{"name":"desk lamp"}`},
			},
			wantLine: "would adjust desk lamp",
		},
		{
			name: "climate with temp",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassClimateSetTemperature", Arguments: `{"name":"thermostat","temperature":70}`},
			},
			wantLine: "would set thermostat temperature to 70",
		},
		{
			name: "climate without temp",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassClimateSetTemperature", Arguments: `{"area":"hallway"}`},
			},
			wantLine: "would set hallway temperature",
		},
		{
			name: "timer with label and duration",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassSetTimer", Arguments: `{"name":"pasta","minutes":8,"seconds":30}`},
			},
			wantLine: "would set pasta timer for 8m 30s",
		},
		{
			name: "timer with label only",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassSetTimer", Arguments: `{"name":"tea"}`},
			},
			wantLine: "would set tea timer",
		},
		{
			name: "timer with duration only",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassSetTimer", Arguments: `{"hours":1}`},
			},
			wantLine: "would set timer for 1h",
		},
		{
			name: "timer empty",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassSetTimer", Arguments: `{}`},
			},
			wantLine: "would set timer",
		},
		{
			name: "get state",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassGetState", Arguments: `{"name":"front door"}`},
			},
			wantLine: "would check state of front door",
		},
		{
			name: "unknown tool with args",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "CustomTool", Arguments: `{"x":1}`},
			},
			wantLine: `would call CustomTool({"x":1})`,
		},
		{
			name: "unknown tool with invalid json and empty",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "CustomTool", Arguments: ""},
			},
			wantLine: "would call CustomTool",
		},
		{
			name: "invalid json falls back gracefully",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassTurnOn", Arguments: "{bad"},
			},
			wantLine: "would turn on device",
		},
		{
			name: "non-string arg ignored",
			call: client.ToolCall{
				Function: client.ToolCallFunction{Name: "HassTurnOn", Arguments: `{"name":123}`},
			},
			wantLine: "would turn on device",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			action, result := ha.Simulate(tc.call)
			if action != tc.wantLine {
				t.Fatalf("action = %q, want %q", action, tc.wantLine)
			}
			if !strings.Contains(result, `"simulated":true`) {
				t.Fatalf("unexpected tool result: %q", result)
			}
		})
	}
}
