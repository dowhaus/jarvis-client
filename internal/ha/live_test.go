package ha_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dowhaus/jarvis-client/internal/client"
	"github.com/dowhaus/jarvis-client/internal/ha"
)

type stubDoer struct {
	fn func(req *http.Request) (*http.Response, error)
}

func (s stubDoer) Do(req *http.Request) (*http.Response, error) {
	return s.fn(req)
}

type errReaderCloser struct{}

func (errReaderCloser) Read([]byte) (int, error) { return 0, errors.New("read boom") }
func (errReaderCloser) Close() error             { return errors.New("close boom") }

func TestNewValidation(t *testing.T) {
	if _, err := ha.New("", "tok", nil); err == nil {
		t.Fatal("expected error for empty baseURL")
	}
	if _, err := ha.New("https://ha.test", "", nil); err == nil {
		t.Fatal("expected error for empty token")
	}
	c, err := ha.New("https://ha.test/", "tok", []string{"", "light"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(c.Tools()) == 0 {
		t.Fatal("expected non-empty tools")
	}
}

func TestFetchEntitiesAndFormatContext(t *testing.T) {
	c, err := ha.New("https://ha.test", "secret-tok", nil, ha.WithHTTPClient(stubDoer{
		fn: func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("Authorization") != "Bearer secret-tok" {
				t.Fatalf("unexpected auth header: %q", req.Header.Get("Authorization"))
			}
			if strings.HasSuffix(req.URL.Path, "/api/states") {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body: io.NopCloser(strings.NewReader(`[
						{"entity_id":"light.kitchen","state":"off","attributes":{"friendly_name":"Kitchen Lights"}},
						{"entity_id":"light.dining","state":"off","attributes":{"friendly_name":"Dining Lights"}},
						{"entity_id":"switch.porch","state":"on","attributes":{}},
						{"entity_id":"weather.home","state":"cloudy","attributes":{"friendly_name":"Home Weather","temperature":55,"temperature_unit":"°F","humidity":72}},
						{"entity_id":"climate.empty","state":"off","attributes":{"friendly_name":"Empty Climate"}},
						{"entity_id":"sensor.cpu","state":"42","attributes":{"friendly_name":"CPU"}}
					]`)),
				}, nil
			}
			if strings.HasSuffix(req.URL.Path, "/api/template") {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader("light.kitchen\tKitchen\nweather.home\tKitchen\nswitch.porch\t\ninvalid-line\n")),
				}, nil
			}
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(""))}, nil
		},
	}))
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}

	entities, err := c.FetchEntities(context.Background())
	if err != nil {
		t.Fatalf("FetchEntities failed: %v", err)
	}
	if len(entities) != 5 {
		t.Fatalf("got %d entities, want 5: %+v", len(entities), entities)
	}
	if entities[0].EntityID != "climate.empty" || entities[0].Attributes != nil {
		t.Fatalf("unexpected first entity: %+v", entities[0])
	}
	if entities[1].EntityID != "light.dining" || entities[2].EntityID != "switch.porch" || entities[2].Name != "switch.porch" {
		t.Fatalf("unexpected sorted entities: %+v", entities)
	}
	if entities[3].EntityID != "weather.home" || entities[3].Area != "" || entities[3].Attributes["temperature"] != float64(55) {
		t.Fatalf("unexpected weather entity: %+v", entities[3])
	}
	if entities[4].EntityID != "light.kitchen" || entities[4].Area != "Kitchen" {
		t.Fatalf("unexpected fifth entity: %+v", entities[4])
	}

	formatted := ha.FormatContext(entities, time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC))
	if !strings.Contains(formatted, "light.kitchen (Kitchen Lights, area: Kitchen): off") {
		t.Fatalf("unexpected formatted context:\n%s", formatted)
	}
	if !strings.Contains(formatted, "- switch.porch (switch.porch): on") {
		t.Fatalf("unexpected formatted context:\n%s", formatted)
	}
	if !strings.Contains(formatted, "- weather.home (Home Weather): cloudy (55°F)") {
		t.Fatalf("unexpected weather in formatted context:\n%s", formatted)
	}

	emptyFormatted := ha.FormatContext(nil, time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC))
	if !strings.Contains(emptyFormatted, "Available entities: (none)") {
		t.Fatalf("unexpected empty context:\n%s", emptyFormatted)
	}
}

func TestFetchEntitiesAllDomainsAndFallbacks(t *testing.T) {
	for _, tmplErr := range []string{"network", "http500", "readclose"} {
		c, err := ha.New("https://ha.test", "tok", []string{"*"}, ha.WithHTTPClient(stubDoer{
			fn: func(req *http.Request) (*http.Response, error) {
				if strings.HasSuffix(req.URL.Path, "/api/states") {
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader(`[{"entity_id":"sensor.temp","state":"70","attributes":{"friendly_name":"Temp"}}]`)),
					}, nil
				}
				switch tmplErr {
				case "network":
					return nil, errors.New("template net err")
				case "http500":
					return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader("err"))}, nil
				default:
					return &http.Response{StatusCode: http.StatusOK, Body: errReaderCloser{}}, nil
				}
			},
		}))
		if err != nil {
			t.Fatal(err)
		}
		entities, err := c.FetchEntities(context.Background())
		if err != nil || len(entities) != 1 || entities[0].EntityID != "sensor.temp" {
			t.Fatalf("case %s: entities=%+v err=%v", tmplErr, entities, err)
		}
	}

	badURL, _ := ha.New("://bad", "tok", nil)
	if _, err := badURL.FetchEntities(context.Background()); err == nil {
		t.Fatal("expected error for bad URL")
	}

	errCases := []struct {
		name string
		doer stubDoer
	}{
		{"net", stubDoer{fn: func(*http.Request) (*http.Response, error) { return nil, errors.New("boom") }}},
		{"read", stubDoer{fn: func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: errReaderCloser{}}, nil
		}}},
		{"http500", stubDoer{fn: func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader("nope"))}, nil
		}}},
		{"badjson", stubDoer{fn: func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{"))}, nil
		}}},
	}
	for _, tc := range errCases {
		c, _ := ha.New("https://ha.test", "tok", nil, ha.WithHTTPClient(tc.doer))
		if _, err := c.FetchEntities(context.Background()); err == nil {
			t.Fatalf("case %s: expected error", tc.name)
		}
	}
}

func TestExecuteTool(t *testing.T) {
	entities := []ha.Entity{
		{EntityID: "light.kitchen_main", Domain: "light", Name: "Kitchen Main", State: "off", Area: "Kitchen"},
		{EntityID: "light.kitchen_island", Domain: "light", Name: "Kitchen Island", State: "on", Area: "Kitchen"},
		{EntityID: "cover.office_blind", Domain: "cover", Name: "Office Blind", State: "open", Area: "Office"},
		{EntityID: "climate.hallway", Domain: "climate", Name: "Hallway Thermostat", State: "heat", Area: "Hallway"},
	}

	var calledURL string
	c, err := ha.New("https://ha.test", "tok", nil, ha.WithHTTPClient(stubDoer{
		fn: func(req *http.Request) (*http.Response, error) {
			calledURL = req.URL.String()
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("[]"))}, nil
		},
	}))
	if err != nil {
		t.Fatal(err)
	}

	disp, res := c.ExecuteTool(context.Background(), entities, client.ToolCall{
		Function: client.ToolCallFunction{Name: "HassTurnOn", Arguments: "{"},
	}, false)
	if !strings.Contains(disp, "invalid arguments") || !strings.Contains(res, `"success":false`) {
		t.Fatalf("unexpected invalid json result: disp=%q res=%q", disp, res)
	}

	disp, res = c.ExecuteTool(context.Background(), entities, client.ToolCall{
		Function: client.ToolCallFunction{Name: "HassGetState", Arguments: `{"area":"Kitchen"}`},
	}, false)
	if !strings.Contains(disp, "2 match(es)") || !strings.Contains(res, "light.kitchen_main") {
		t.Fatalf("unexpected HassGetState: disp=%q res=%q", disp, res)
	}
	disp, _ = c.ExecuteTool(context.Background(), entities, client.ToolCall{
		Function: client.ToolCallFunction{Name: "HassGetState", Arguments: `{"entity_id":"light.kitchen_main"}`},
	}, false)
	if !strings.Contains(disp, "1 match(es)") {
		t.Fatalf("unexpected HassGetState by entity_id: disp=%q", disp)
	}
	disp, _ = c.ExecuteTool(context.Background(), entities, client.ToolCall{
		Function: client.ToolCallFunction{Name: "HassGetState", Arguments: `{}`},
	}, false)
	if !strings.Contains(disp, "4 match(es)") {
		t.Fatalf("unexpected HassGetState empty args: disp=%q", disp)
	}

	dryCases := []struct {
		name string
		args string
		want string
	}{
		{"HassTurnOn", `{"area":"Kitchen","domain":"light"}`, "homeassistant.turn_on"},
		{"HassTurnOff", `{"entity_id":"light.kitchen_main"}`, "homeassistant.turn_off"},
		{"HassLightSet", `{"name":"Kitchen Main","brightness":50,"color_temp_kelvin":3000,"color":"warm"}`, "light.turn_on"},
		{"HassSetPosition", `{"name":"Office Blind","position":25}`, "cover.set_cover_position"},
		{"HassClimateSetTemperature", `{"name":"Hallway","temperature":70}`, "climate.set_temperature"},
		{"call_service", `{"domain":"scene","service":"turn_on","entity_id":"scene.movie","data":{"transition":2}}`, "scene.turn_on"},
	}
	for _, tc := range dryCases {
		disp, res = c.ExecuteTool(context.Background(), entities, client.ToolCall{
			Function: client.ToolCallFunction{Name: tc.name, Arguments: tc.args},
		}, false)
		if !strings.Contains(disp, "would call "+tc.name) || !strings.Contains(disp, tc.want) || !strings.Contains(res, `"dry_run":true`) {
			t.Fatalf("case %s: disp=%q res=%q", tc.name, disp, res)
		}
	}

	disp, _ = c.ExecuteTool(context.Background(), entities, client.ToolCall{
		Function: client.ToolCallFunction{Name: "call_service", Arguments: `{}`},
	}, false)
	if !strings.Contains(disp, "requires domain and service") {
		t.Fatalf("expected call_service validation error, got %q", disp)
	}

	disp, _ = c.ExecuteTool(context.Background(), entities, client.ToolCall{
		Function: client.ToolCallFunction{Name: "unknown_tool", Arguments: `{}`},
	}, false)
	if !strings.Contains(disp, "unknown tool") {
		t.Fatalf("expected unknown tool error, got %q", disp)
	}

	disp, res = c.ExecuteTool(context.Background(), entities, client.ToolCall{
		Function: client.ToolCallFunction{Name: "HassTurnOn", Arguments: `{"entity_id":"light.kitchen_main"}`},
	}, true)
	if calledURL != "https://ha.test/api/services/homeassistant/turn_on" || !strings.Contains(disp, "called homeassistant.turn_on") || !strings.Contains(res, `"success":true`) {
		t.Fatalf("unexpected live update result: url=%q disp=%q res=%q", calledURL, disp, res)
	}

	for _, tc := range []struct {
		name string
		doer stubDoer
		url  string
	}{
		{"badurl", stubDoer{}, "://bad"},
		{"net", stubDoer{fn: func(*http.Request) (*http.Response, error) { return nil, errors.New("net") }}, "https://ha.test"},
		{"http500", stubDoer{fn: func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader("nope"))}, nil
		}}, "https://ha.test"},
	} {
		errClient, _ := ha.New(tc.url, "tok", nil, ha.WithHTTPClient(tc.doer))
		disp, res = errClient.ExecuteTool(context.Background(), entities, client.ToolCall{
			Function: client.ToolCallFunction{Name: "HassTurnOff", Arguments: `{"entity_id":"light.kitchen_main"}`},
		}, true)
		if !strings.Contains(disp, "error calling") || !strings.Contains(res, `"success":false`) {
			t.Fatalf("case %s: disp=%q res=%q", tc.name, disp, res)
		}
	}

	marshalErrClient, _ := ha.New("https://ha.test", "tok", nil, ha.WithMarshaler(func(any) ([]byte, error) {
		return nil, errors.New("marshal boom")
	}))
	disp, res = marshalErrClient.ExecuteTool(context.Background(), entities, client.ToolCall{
		Function: client.ToolCallFunction{Name: "HassTurnOff", Arguments: `{"entity_id":"light.kitchen_main"}`},
	}, true)
	if !strings.Contains(disp, "marshal service payload") || res != "{}" {
		t.Fatalf("unexpected marshal error result: disp=%q res=%q", disp, res)
	}
}

func TestProcessConversation(t *testing.T) {
	t.Parallel()

	var gotPayload string
	c, _ := ha.New("https://ha.test", "tok", nil, ha.WithHTTPClient(stubDoer{
		fn: func(req *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(req.Body)
			gotPayload = string(b)
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"conversation_id":"conv-2","response":{"speech":{"plain":{"speech":" It is sunny. "}}}}`)),
			}, nil
		},
	}))

	reply, convID, err := c.ProcessConversation(context.Background(), "conversation.jarvis", "conv-1", "weather?")
	if err != nil || reply != "It is sunny." || convID != "conv-2" {
		t.Fatalf("ProcessConversation failed: reply=%q convID=%q err=%v", reply, convID, err)
	}
	if !strings.Contains(gotPayload, `"agent_id":"conversation.jarvis"`) || !strings.Contains(gotPayload, `"conversation_id":"conv-1"`) {
		t.Fatalf("unexpected payload: %s", gotPayload)
	}

	// Error cases: marshal, network, non-2xx, bad JSON
	marshalErrC, _ := ha.New("https://ha.test", "tok", nil, ha.WithMarshaler(func(any) ([]byte, error) {
		return nil, errors.New("marshal")
	}))
	if _, _, err := marshalErrC.ProcessConversation(context.Background(), "", "", "hi"); err == nil {
		t.Fatal("expected marshal error")
	}
	netErrC, _ := ha.New("https://ha.test", "tok", nil, ha.WithHTTPClient(stubDoer{
		fn: func(*http.Request) (*http.Response, error) { return nil, errors.New("net") },
	}))
	if _, _, err := netErrC.ProcessConversation(context.Background(), "", "", "hi"); err == nil {
		t.Fatal("expected network error")
	}
	httpErrC, _ := ha.New("https://ha.test", "tok", nil, ha.WithHTTPClient(stubDoer{
		fn: func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusInternalServerError, Body: io.NopCloser(strings.NewReader("fail"))}, nil
		},
	}))
	if _, _, err := httpErrC.ProcessConversation(context.Background(), "", "", "hi"); err == nil {
		t.Fatal("expected HTTP 500 error")
	}
	badJSONC, _ := ha.New("https://ha.test", "tok", nil, ha.WithHTTPClient(stubDoer{
		fn: func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("not-json"))}, nil
		},
	}))
	if _, _, err := badJSONC.ProcessConversation(context.Background(), "", "", "hi"); err == nil {
		t.Fatal("expected JSON decode error")
	}
}
