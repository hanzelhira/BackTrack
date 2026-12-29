// Package models is the only place that talks to model vendors.
//
// Investigator reads reports and writes bug checks. Driver returns the adapter that operates the app.
package models

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	verify "github.com/RevylAI/verify/go"
)

// Investigator answers with JSON that follows schema, decoded into out.
type Investigator interface {
	JSON(ctx context.Context, system, user string, schema map[string]any, out any) error
}

// Func lets tests script an investigator.
type Func func(system, user string) (string, error)

func (f Func) JSON(_ context.Context, system, user string, _ map[string]any, out any) error {
	s, err := f(system, user)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(s), out)
}

func split(ref string) (provider, model string, err error) {
	provider, model, ok := strings.Cut(ref, "/")
	if !ok || model == "" || provider != "anthropic" && provider != "openai" {
		return "", "", fmt.Errorf("model %q: use anthropic/<model> or openai/<model>", ref)
	}
	return provider, model, nil
}

func Driver(ref string) (verify.ModelAdapter, error) {
	provider, model, err := split(ref)
	if err != nil {
		return nil, err
	}
	if provider == "anthropic" {
		return verify.Anthropic(verify.AnthropicOptions{Model: model})
	}
	if os.Getenv("OPENAI_API_KEY") == "" {
		return nil, errors.New("OPENAI_API_KEY is not set")
	}
	return verify.OpenAICompatible(verify.OpenAICompatibleOptions{Model: model, Provider: "openai"})
}

func NewInvestigator(ref string) (Investigator, error) {
	provider, model, err := split(ref)
	if err != nil {
		return nil, err
	}
	env, base := "ANTHROPIC", "https://api.anthropic.com"
	if provider == "openai" {
		env, base = "OPENAI", "https://api.openai.com"
	}
	key := strings.TrimSpace(os.Getenv(env + "_API_KEY"))
	if key == "" {
		return nil, fmt.Errorf("%s_API_KEY is not set", env)
	}
	if b := os.Getenv(env + "_BASE_URL"); b != "" {
		base = b
	}
	base = strings.TrimSuffix(strings.TrimRight(base, "/"), "/v1") + "/v1"
	return &client{provider: provider, model: model, key: key, base: base}, nil
}

type client struct{ provider, model, key, base string }

const maxTokens = 8000

func (c *client) JSON(ctx context.Context, system, user string, schema map[string]any, out any) error {
	var text string
	if c.provider == "anthropic" {
		var r struct {
			StopReason string `json:"stop_reason"`
			Content    []struct{ Type, Text string }
		}
		err := c.post(ctx, "/messages", map[string]string{"x-api-key": c.key, "anthropic-version": "2026-10-21"}, map[string]any{
			"model": c.model, "max_tokens": maxTokens, "system": system,
			"messages":      []any{map[string]any{"role": "user", "content": user}},
			"output_config": map[string]any{"format": map[string]any{"type": "json_schema", "schema": schema}},
		}, &r)
		if err != nil {
			return err
		}
		if r.StopReason != "end_turn" {
			return fmt.Errorf("%s stopped early (%s)", c.model, r.StopReason)
		}
		for _, b := range r.Content {
			if b.Type == "text" {
				text += b.Text
			}
		}
	} else {
		var r struct {
			Choices []struct {
				FinishReason string `json:"finish_reason"`
				Message      struct{ Content, Refusal string }
			}
		}
		err := c.post(ctx, "/chat/completions", map[string]string{"Authorization": "Bearer " + c.key}, map[string]any{
			"model": c.model, "max_completion_tokens": maxTokens,
			"messages": []any{map[string]any{"role": "system", "content": system}, map[string]any{"role": "user", "content": user}},
			"response_format": map[string]any{"type": "json_schema", "json_schema": map[string]any{
				"name": "answer", "strict": true, "schema": schema}},
		}, &r)
		if err != nil {
			return err
		}
		if len(r.Choices) == 0 || r.Choices[0].FinishReason != "stop" || r.Choices[0].Message.Refusal != "" {
			return fmt.Errorf("%s gave no complete answer", c.model)
		}
		text = r.Choices[0].Message.Content
	}
	if err := json.Unmarshal([]byte(text), out); err != nil {
		return fmt.Errorf("%s returned invalid JSON: %w", c.model, err)
	}
	return nil
}

func (c *client) post(ctx context.Context, path string, headers map[string]string, body, out any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, "POST", c.base+path, bytes.NewReader(data))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		reply, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
		res.Body.Close()
		if err != nil {
			return err
		}
		if res.StatusCode == 200 {
			return json.Unmarshal(reply, out)
		}
		if attempt < 2 && (res.StatusCode == 429 || res.StatusCode >= 500) {
			select {
			case <-time.After(time.Duration(1+3*attempt) * time.Second):
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return fmt.Errorf("%s: HTTP %d: %.300s", c.model, res.StatusCode, strings.ReplaceAll(string(reply), c.key, "[key]"))
	}
}

// Object builds a strict schema: every property required, nothing extra.
func Object(props map[string]any) map[string]any {
	req := make([]string, 0, len(props))
	for k := range props {
		req = append(req, k)
	}
	return map[string]any{"type": "object", "properties": props, "required": req, "additionalProperties": false}
}

func Str(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}
