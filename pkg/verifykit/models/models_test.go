package models

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBothProviders(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body = nil
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch {
		case r.URL.Path == "/v1/messages" && r.Header.Get("x-api-key") == "k":
			_, _ = io.WriteString(w, `{"stop_reason":"end_turn","content":[{"type":"thinking","thinking":""},{"type":"text","text":"{\"a\":\"yes\"}"}]}`)
		case r.URL.Path == "/v1/chat/completions" && r.Header.Get("Authorization") == "Bearer k":
			_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"a\":\"yes\"}"}}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	for _, p := range []struct{ env, ref, field string }{{"ANTHROPIC", "anthropic/x", "output_config"}, {"OPENAI", "openai/x", "response_format"}} {
		t.Setenv(p.env+"_API_KEY", "k")
		t.Setenv(p.env+"_BASE_URL", srv.URL)
		m, err := NewInvestigator(p.ref)
		if err != nil {
			t.Fatal(err)
		}
		var out struct{ A string }
		if err := m.JSON(context.Background(), "s", "u", Object(map[string]any{"a": Str("")}), &out); err != nil || out.A != "yes" {
			t.Fatalf("%s: %+v %v", p.ref, out, err)
		}
		if body[p.field] == nil {
			t.Fatalf("%s: schema not sent", p.ref)
		}
	}
}
