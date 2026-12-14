// Package ha defines Home Assistant Assist tools and dry-run simulation.
package ha

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/dowhaus/jarvis-client/internal/client"
)

// Tools returns the simulated Home Assistant Assist tool definitions.
func Tools() []client.ToolDefinition {
	return []client.ToolDefinition{
		toolDef("HassTurnOn", "Turns on a device, light, switch, or entity.", map[string]any{
			"name":   strProp("Entity or device name, e.g. kitchen light"),
			"area":   strProp("Area or room name, e.g. kitchen"),
			"domain": strProp("Optional Home Assistant domain, e.g. light, switch"),
		}),
		toolDef("HassTurnOff", "Turns off a device, light, switch, or entity.", map[string]any{
			"name":   strProp("Entity or device name, e.g. kitchen light"),
			"area":   strProp("Area or room name, e.g. kitchen"),
			"domain": strProp("Optional Home Assistant domain, e.g. light, switch"),
		}),
		toolDef("HassLightSet", "Sets brightness or color of a light.", map[string]any{
			"name":       strProp("Light name"),
			"area":       strProp("Area or room name"),
			"brightness": map[string]any{"type": "integer", "description": "Brightness percentage 0-100"},
			"color":      strProp("Color name"),
		}),
		toolDef("HassClimateSetTemperature", "Sets target thermostat temperature.", map[string]any{
			"name":        strProp("Thermostat name"),
			"area":        strProp("Area or room name"),
			"temperature": map[string]any{"type": "number", "description": "Target temperature"},
		}),
		toolDef("HassSetTimer", "Starts a countdown timer.", map[string]any{
			"name":    strProp("Optional timer label"),
			"hours":   map[string]any{"type": "integer", "description": "Hours"},
			"minutes": map[string]any{"type": "integer", "description": "Minutes"},
			"seconds": map[string]any{"type": "integer", "description": "Seconds"},
		}),
		toolDef("HassGetState", "Gets the current state of a device or sensor.", map[string]any{
			"name":   strProp("Entity or device name"),
			"area":   strProp("Area or room name"),
			"domain": strProp("Optional domain"),
		}),
	}
}

// Simulate formats a dry-run description of a Home Assistant tool call and
// returns a simulated JSON tool response for the model.
func Simulate(call client.ToolCall) (string, string) {
	args := parseArgs(call.Function.Arguments)
	action := formatAction(call.Function.Name, args, call.Function.Arguments)
	result := fmt.Sprintf(`{"success":true,"simulated":true,"action":%q}`, action)
	return action, result
}

func toolDef(name, description string, props map[string]any) client.ToolDefinition {
	return client.ToolDefinition{
		Type: "function",
		Function: client.ToolFunction{
			Name:        name,
			Description: description,
			Parameters: map[string]any{
				"type":       "object",
				"properties": props,
			},
		},
	}
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func parseArgs(raw string) map[string]any {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		return nil
	}
	return args
}

func formatAction(name string, args map[string]any, raw string) string {
	target := describeTarget(args)
	switch name {
	case "HassTurnOn":
		return "would turn on " + target
	case "HassTurnOff":
		return "would turn off " + target
	case "HassLightSet":
		return formatLightSet(target, args)
	case "HassClimateSetTemperature":
		if temp, ok := args["temperature"]; ok {
			return fmt.Sprintf("would set %s temperature to %v", target, temp)
		}
		return "would set " + target + " temperature"
	case "HassSetTimer":
		return formatTimer(args)
	case "HassGetState":
		return "would check state of " + target
	default:
		if strings.TrimSpace(raw) != "" {
			return fmt.Sprintf("would call %s(%s)", name, strings.TrimSpace(raw))
		}
		return "would call " + name
	}
}

func describeTarget(args map[string]any) string {
	name := strArg(args, "name")
	area := strArg(args, "area")
	domain := strArg(args, "domain")

	switch {
	case name != "" && area != "" && !strings.Contains(strings.ToLower(name), strings.ToLower(area)):
		return area + " " + name
	case name != "":
		return name
	case domain != "" && area != "":
		return area + " " + domain
	case area != "":
		return area
	case domain != "":
		return domain
	default:
		return "device"
	}
}

func formatLightSet(target string, args map[string]any) string {
	var parts []string
	if b, ok := args["brightness"]; ok {
		parts = append(parts, fmt.Sprintf("brightness %v%%", b))
	}
	if c := strArg(args, "color"); c != "" {
		parts = append(parts, "color "+c)
	}
	if len(parts) == 0 {
		return "would adjust " + target
	}
	return fmt.Sprintf("would set %s to %s", target, strings.Join(parts, ", "))
}

func formatTimer(args map[string]any) string {
	var parts []string
	for _, unit := range []struct {
		key   string
		label string
	}{
		{"hours", "h"},
		{"minutes", "m"},
		{"seconds", "s"},
	} {
		if v, ok := args[unit.key]; ok {
			parts = append(parts, fmt.Sprintf("%v%s", v, unit.label))
		}
	}
	label := strArg(args, "name")
	if len(parts) == 0 && label == "" {
		return "would set timer"
	}
	if label != "" && len(parts) > 0 {
		return fmt.Sprintf("would set %s timer for %s", label, strings.Join(parts, " "))
	}
	if label != "" {
		return "would set " + label + " timer"
	}
	return "would set timer for " + strings.Join(parts, " ")
}

func strArg(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	s, ok := args[key].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}
