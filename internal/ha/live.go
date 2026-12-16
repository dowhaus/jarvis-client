package ha

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/dowhaus/jarvis-client/internal/client"
	"github.com/dowhaus/sets"
)

// DefaultDomains lists the Home Assistant entity domains exposed to the model by default.
var DefaultDomains = []string{
	"light",
	"switch",
	"climate",
	"cover",
	"fan",
	"lock",
	"media_player",
	"scene",
	"script",
	"weather",
}

// HTTPDoer executes HTTP requests.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Entity represents a Home Assistant entity and its current state.
type Entity struct {
	EntityID   string         `json:"entity_id"`
	Domain     string         `json:"domain"`
	Name       string         `json:"name"`
	State      string         `json:"state"`
	Area       string         `json:"area,omitempty"`
	Attributes map[string]any `json:"attributes,omitempty"`
}

// Client fetches Home Assistant state and handles Assist-style tool calls.
type Client interface {
	FetchEntities(ctx context.Context) ([]Entity, error)
	Tools() []client.ToolDefinition
	ExecuteTool(ctx context.Context, entities []Entity, call client.ToolCall, update bool) (display string, result string)
	ProcessConversation(ctx context.Context, agentID, conversationID, text string) (reply string, newConversationID string, err error)
}

// Option configures a Home Assistant Client.
type Option func(*haClient)

// WithHTTPClient overrides the default HTTP client.
func WithHTTPClient(doer HTTPDoer) Option {
	return func(c *haClient) {
		if doer != nil {
			c.httpClient = doer
		}
	}
}

// WithMarshaler overrides the JSON marshaler used for payloads.
func WithMarshaler(fn func(any) ([]byte, error)) Option {
	return func(c *haClient) {
		if fn != nil {
			c.marshal = fn
		}
	}
}

type haClient struct {
	baseURL    string
	token      string
	domains    sets.Set[string]
	allowAll   bool
	httpClient HTTPDoer
	marshal    func(any) ([]byte, error)
}

type haState struct {
	EntityID   string         `json:"entity_id"`
	State      string         `json:"state"`
	Attributes map[string]any `json:"attributes"`
}

// New constructs a Home Assistant Client targeting baseURL with a long-lived access token.
func New(baseURL, token string, domains []string, opts ...Option) (Client, error) {
	trimmedURL := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmedURL == "" {
		return nil, errors.New("ha: baseURL is required")
	}
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("ha: token is required")
	}

	if len(domains) == 0 {
		domains = DefaultDomains
	}

	domainSet := sets.Make[string](len(domains))
	allowAll := false
	for _, d := range domains {
		norm := strings.ToLower(strings.TrimSpace(d))
		if norm == "" {
			continue
		}
		if norm == "*" || norm == "all" {
			allowAll = true
		}
		domainSet.Add(norm)
	}

	c := &haClient{
		baseURL:  trimmedURL,
		token:    strings.TrimSpace(token),
		domains:  domainSet,
		allowAll: allowAll,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		marshal: json.Marshal,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c, nil
}

func (c *haClient) FetchEntities(ctx context.Context) ([]Entity, error) {
	body, statusCode, err := c.doRequest(ctx, http.MethodGet, "/api/states", nil)
	if err != nil {
		return nil, fmt.Errorf("fetch ha states: %w", err)
	}
	if statusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("ha states returned HTTP %d: %s", statusCode, strings.TrimSpace(string(body)))
	}

	var states []haState
	if err := json.Unmarshal(body, &states); err != nil {
		return nil, fmt.Errorf("decode ha states: %w", err)
	}

	areas := c.fetchAreas(ctx)
	entities := make([]Entity, 0, len(states))
	for _, st := range states {
		domain, _, _ := strings.Cut(st.EntityID, ".")
		if !c.allowAll && !c.domains.Contains(domain) {
			continue
		}
		name := st.EntityID
		if fn, ok := st.Attributes["friendly_name"].(string); ok && strings.TrimSpace(fn) != "" {
			name = strings.TrimSpace(fn)
		}
		area := areas[st.EntityID]
		if domain == "weather" {
			area = ""
		}
		entities = append(entities, Entity{
			EntityID:   st.EntityID,
			Domain:     domain,
			Name:       name,
			State:      st.State,
			Area:       area,
			Attributes: pickAttributes(domain, st.Attributes),
		})
	}

	sort.Slice(entities, func(i, j int) bool {
		if entities[i].Area != entities[j].Area {
			return entities[i].Area < entities[j].Area
		}
		return entities[i].EntityID < entities[j].EntityID
	})
	return entities, nil
}

func (c *haClient) fetchAreas(ctx context.Context) map[string]string {
	const tmplBody = `{"template":"{% for s in states %}{{ s.entity_id }}\t{{ area_name(s.entity_id) or '' }}\n{% endfor %}"}`
	body, statusCode, err := c.doRequest(ctx, http.MethodPost, "/api/template", strings.NewReader(tmplBody))
	if err != nil {
		slog.Debug("fetch ha areas", "err", err)
		return nil
	}
	if statusCode >= http.StatusBadRequest {
		slog.Debug("ha template returned error status", "status", statusCode)
		return nil
	}

	areas := make(map[string]string)
	for line := range strings.SplitSeq(string(body), "\n") {
		entityID, area, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		entityID = strings.TrimSpace(entityID)
		area = strings.TrimSpace(area)
		if entityID != "" && area != "" {
			areas[entityID] = area
		}
	}
	return areas
}

// FormatContext renders the Home Assistant entity list into a system prompt context block.
func FormatContext(entities []Entity, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Current time: %s\n", now.Format("2006-01-02 15:04 MST"))
	b.WriteString("You are connected to Home Assistant. Use the provided tools to control or query devices. Only reference entities listed below.\n")
	if len(entities) == 0 {
		b.WriteString("Available entities: (none)")
		return b.String()
	}
	b.WriteString("Available entities:\n")
	for _, e := range entities {
		state := e.State
		if temp, ok := e.Attributes["temperature"]; ok {
			unit, _ := e.Attributes["temperature_unit"].(string)
			state = fmt.Sprintf("%s (%v%s)", state, temp, unit)
		}
		if e.Area != "" {
			fmt.Fprintf(&b, "- %s (%s, area: %s): %s\n", e.EntityID, e.Name, e.Area, state)
		} else {
			fmt.Fprintf(&b, "- %s (%s): %s\n", e.EntityID, e.Name, state)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func pickAttributes(domain string, attrs map[string]any) map[string]any {
	if (domain != "weather" && domain != "climate") || len(attrs) == 0 {
		return nil
	}
	keys := []string{
		"temperature",
		"temperature_unit",
		"current_temperature",
		"humidity",
		"wind_speed",
		"wind_speed_unit",
		"hvac_action",
	}
	out := make(map[string]any)
	for _, k := range keys {
		if v, ok := attrs[k]; ok {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (c *haClient) Tools() []client.ToolDefinition {
	targetProps := map[string]any{
		"entity_id": strProp("Specific Home Assistant entity_id (e.g. light.kitchen_overhead)"),
		"name":      strProp("Friendly name of the device or entity"),
		"area":      strProp("Area or room name (e.g. Kitchen)"),
		"domain":    strProp("Entity domain (e.g. light, switch, climate)"),
	}

	return []client.ToolDefinition{
		toolDef("HassTurnOn", "Turns on a device, light, switch, scene, or script in Home Assistant.", targetProps),
		toolDef("HassTurnOff", "Turns off a device, light, or switch in Home Assistant.", targetProps),
		toolDef("HassLightSet", "Sets brightness, color, or color temperature of a light.", map[string]any{
			"entity_id":         targetProps["entity_id"],
			"name":              targetProps["name"],
			"area":              targetProps["area"],
			"brightness":        map[string]any{"type": "integer", "description": "Brightness percentage from 0 to 100"},
			"color_temp_kelvin": map[string]any{"type": "integer", "description": "Color temperature in Kelvin"},
			"color":             strProp("Color name"),
		}),
		toolDef("HassSetPosition", "Sets the position of a cover, blind, or valve.", map[string]any{
			"entity_id": targetProps["entity_id"],
			"name":      targetProps["name"],
			"area":      targetProps["area"],
			"position":  map[string]any{"type": "integer", "description": "Target position percentage from 0 to 100"},
		}),
		toolDef("HassClimateSetTemperature", "Sets the target temperature of a climate entity.", map[string]any{
			"entity_id":   targetProps["entity_id"],
			"name":        targetProps["name"],
			"area":        targetProps["area"],
			"temperature": map[string]any{"type": "number", "description": "Target temperature"},
		}),
		toolDef("HassGetState", "Gets the current state of matching Home Assistant entities.", targetProps),
		toolDef("call_service", "Calls an arbitrary Home Assistant service.", map[string]any{
			"domain":    strProp("Service domain (e.g. light, switch, homeassistant)"),
			"service":   strProp("Service name (e.g. turn_on, toggle)"),
			"entity_id": targetProps["entity_id"],
			"data":      map[string]any{"type": "object", "description": "Additional service data fields"},
		}),
	}
}

func (c *haClient) ExecuteTool(ctx context.Context, entities []Entity, call client.ToolCall, update bool) (string, string) {
	args := make(map[string]any)
	rawArgs := strings.TrimSpace(call.Function.Arguments)
	if rawArgs != "" {
		if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
			errMsg := fmt.Sprintf("invalid arguments for %s: %v", call.Function.Name, err)
			return errMsg, c.marshalJSON(map[string]any{"success": false, "error": errMsg})
		}
	}

	if call.Function.Name == "HassGetState" {
		matched := matchEntities(entities, args)
		display := fmt.Sprintf("queried HassGetState(%s) -> %d match(es)", formatLiveArgs(args), len(matched))
		return display, c.marshalJSON(map[string]any{"success": true, "entities": matched})
	}

	domain, service, serviceData, err := resolveServiceCall(call.Function.Name, entities, args)
	if err != nil {
		return err.Error(), c.marshalJSON(map[string]any{"success": false, "error": err.Error()})
	}

	if !update {
		display := fmt.Sprintf("would call %s(%s) -> %s.%s(%s)", call.Function.Name, formatLiveArgs(args), domain, service, formatLiveArgs(serviceData))
		return display, c.marshalJSON(map[string]any{
			"success":    true,
			"dry_run":    true,
			"would_call": fmt.Sprintf("%s.%s", domain, service),
			"data":       serviceData,
		})
	}

	if err := c.callService(ctx, domain, service, serviceData); err != nil {
		errMsg := fmt.Sprintf("error calling %s.%s: %v", domain, service, err)
		return errMsg, c.marshalJSON(map[string]any{"success": false, "error": err.Error()})
	}
	display := fmt.Sprintf("called %s.%s(%s)", domain, service, formatLiveArgs(serviceData))
	return display, c.marshalJSON(map[string]any{"success": true, "called": fmt.Sprintf("%s.%s", domain, service), "data": serviceData})
}

func resolveServiceCall(toolName string, entities []Entity, args map[string]any) (string, string, map[string]any, error) {
	data := make(map[string]any)
	matchedIDs := matchedEntityIDs(entities, args)
	if len(matchedIDs) == 1 {
		data["entity_id"] = matchedIDs[0]
	} else if len(matchedIDs) > 1 {
		data["entity_id"] = matchedIDs
	}

	switch toolName {
	case "HassTurnOn":
		return "homeassistant", "turn_on", data, nil
	case "HassTurnOff":
		return "homeassistant", "turn_off", data, nil
	case "HassLightSet":
		if v, ok := args["brightness"]; ok {
			data["brightness_pct"] = v
		}
		if v, ok := args["color_temp_kelvin"]; ok {
			data["color_temp_kelvin"] = v
		}
		if v, ok := args["color"]; ok {
			data["color_name"] = v
		}
		return "light", "turn_on", data, nil
	case "HassSetPosition":
		if v, ok := args["position"]; ok {
			data["position"] = v
		}
		return "cover", "set_cover_position", data, nil
	case "HassClimateSetTemperature":
		if v, ok := args["temperature"]; ok {
			data["temperature"] = v
		}
		return "climate", "set_temperature", data, nil
	case "call_service":
		domain, _ := args["domain"].(string)
		service, _ := args["service"].(string)
		if strings.TrimSpace(domain) == "" || strings.TrimSpace(service) == "" {
			return "", "", nil, errors.New("call_service requires domain and service")
		}
		if extra, ok := args["data"].(map[string]any); ok {
			maps.Copy(data, extra)
		}
		return strings.TrimSpace(domain), strings.TrimSpace(service), data, nil
	default:
		return "", "", nil, fmt.Errorf("unknown tool %q", toolName)
	}
}

func (c *haClient) callService(ctx context.Context, domain, service string, data map[string]any) error {
	payload, err := c.marshal(data)
	if err != nil {
		return fmt.Errorf("marshal service payload: %w", err)
	}
	path := fmt.Sprintf("/api/services/%s/%s", domain, service)
	body, statusCode, err := c.doRequest(ctx, http.MethodPost, path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	if statusCode >= http.StatusBadRequest {
		return fmt.Errorf("HTTP %d: %s", statusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func (c *haClient) doRequest(ctx context.Context, method, path string, reqBody io.Reader) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reqBody)
	if err != nil {
		return nil, 0, fmt.Errorf("build ha request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			slog.Debug("close ha response body", "err", closeErr)
		}
	}()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, 0, fmt.Errorf("read ha response: %w", err)
	}
	return body, resp.StatusCode, nil
}

// ProcessConversation sends text to Home Assistant's /api/conversation/process
// endpoint and returns the spoken reply and updated conversation ID.
func (c *haClient) ProcessConversation(ctx context.Context, agentID, conversationID, text string) (string, string, error) {
	payload := map[string]any{"text": text}
	if strings.TrimSpace(agentID) != "" {
		payload["agent_id"] = strings.TrimSpace(agentID)
	}
	if strings.TrimSpace(conversationID) != "" {
		payload["conversation_id"] = strings.TrimSpace(conversationID)
	}
	raw, err := c.marshal(payload)
	if err != nil {
		return "", "", fmt.Errorf("marshal conversation request: %w", err)
	}
	body, status, err := c.doRequest(ctx, http.MethodPost, "/api/conversation/process", bytes.NewReader(raw))
	if err != nil {
		return "", "", fmt.Errorf("conversation request: %w", err)
	}
	if status < 200 || status >= 300 {
		return "", "", fmt.Errorf("POST /api/conversation/process returned %d: %s", status, strings.TrimSpace(string(body)))
	}
	var resp struct {
		ConversationID string `json:"conversation_id"`
		Response       struct {
			Speech struct {
				Plain struct {
					Speech string `json:"speech"`
				} `json:"plain"`
			} `json:"speech"`
		} `json:"response"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", "", fmt.Errorf("decode conversation response: %w", err)
	}
	return strings.TrimSpace(resp.Response.Speech.Plain.Speech), resp.ConversationID, nil
}

func matchedEntityIDs(entities []Entity, args map[string]any) []string {
	if rawID, ok := args["entity_id"].(string); ok && strings.TrimSpace(rawID) != "" {
		return []string{strings.TrimSpace(rawID)}
	}
	matched := matchEntities(entities, args)
	ids := make([]string, 0, len(matched))
	for _, e := range matched {
		ids = append(ids, e.EntityID)
	}
	return ids
}

func matchEntities(entities []Entity, args map[string]any) []Entity {
	wantID, _ := args["entity_id"].(string)
	wantName, _ := args["name"].(string)
	wantArea, _ := args["area"].(string)
	wantDomain, _ := args["domain"].(string)

	wantID = strings.TrimSpace(wantID)
	wantName = strings.ToLower(strings.TrimSpace(wantName))
	wantArea = strings.ToLower(strings.TrimSpace(wantArea))
	wantDomain = strings.ToLower(strings.TrimSpace(wantDomain))

	var out []Entity
	for _, e := range entities {
		if wantID != "" && e.EntityID != wantID {
			continue
		}
		if wantDomain != "" && strings.ToLower(e.Domain) != wantDomain {
			continue
		}
		if wantArea != "" && !strings.Contains(strings.ToLower(e.Area), wantArea) {
			continue
		}
		if wantName != "" && !strings.Contains(strings.ToLower(e.Name), wantName) && !strings.Contains(strings.ToLower(e.EntityID), wantName) {
			continue
		}
		out = append(out, e)
	}
	return out
}

func formatLiveArgs(args map[string]any) string {
	if len(args) == 0 {
		return ""
	}
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%v", k, args[k]))
	}
	return strings.Join(parts, ", ")
}

func (c *haClient) marshalJSON(v any) string {
	b, err := c.marshal(v)
	if err != nil {
		slog.Debug("marshal tool json", "err", err)
		return "{}"
	}
	return string(b)
}
