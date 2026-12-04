package openrouter

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/diogoap/evcc-planner/internal/rejected"
)

func request() Request {
	return Request{
		Model: "test/model", System: "Answer in JSON.", User: "Plan the week.", SchemaName: "plan",
		Schema: map[string]any{"type": "object"}, MaxTokens: 8000, Where: "Settings → Charging → AI mode",
	}
}

func TestCompleteRequestAndResponse(t *testing.T) {
	var body map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		json.Unmarshal(data, &body)
		json.NewEncoder(w).Encode(map[string]any{
			"model":   "test/model",
			"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": "```json\n{\"ok\":true}\n```"}}},
			"usage":   map[string]any{"prompt_tokens": 1200, "completion_tokens": 300},
		})
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL + "/", APIKey: "secret", HTTP: srv.Client()}
	content, usage, err := c.Complete(context.Background(), request())
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer secret" || body["model"] != "test/model" {
		t.Errorf("auth %q, model %v", auth, body["model"])
	}
	msgs := body["messages"].([]any)
	if len(msgs) != 2 || msgs[1].(map[string]any)["content"] != "Plan the week." {
		t.Errorf("messages = %v", msgs)
	}
	// No optional parameters that would rule out providers (temperature is
	// not supported by recent Claude models), and a token cap.
	for _, k := range []string{"tools", "plugins", "temperature", "top_p"} {
		if _, ok := body[k]; ok {
			t.Errorf("request must not use %s", k)
		}
	}
	if body["max_tokens"] != float64(8000) {
		t.Errorf("max_tokens = %v", body["max_tokens"])
	}
	rf := body["response_format"].(map[string]any)
	js := rf["json_schema"].(map[string]any)
	if rf["type"] != "json_schema" || js["strict"] != true || js["name"] != "plan" ||
		body["provider"].(map[string]any)["require_parameters"] != true {
		t.Errorf("structured output not requested strictly: %v", rf)
	}
	// Code fences are stripped.
	if content != `{"ok":true}` || usage.PromptTokens != 1200 || usage.CompletionTokens != 300 || usage.Model != "test/model" {
		t.Errorf("content %q, usage %+v", content, usage)
	}
}

func TestCompleteErrorsHideTheKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Authorization") {
		case "Bearer bad":
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":{"message":"No auth credentials found","code":401}}`))
		case "Bearer routing":
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"error":{"message":"No endpoints found that can handle the requested parameters.","code":404}}`))
		case "Bearer long":
			w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"content":"{\"plan\""}}]}`))
		default:
			w.Write([]byte(`{"choices":[]}`))
		}
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, APIKey: "bad", HTTP: srv.Client()}
	_, _, err := c.Complete(context.Background(), request())
	if !rejected.Is(err) || err.Error() != "openrouter: API key rejected (HTTP 401): No auth credentials found" ||
		strings.Contains(err.Error(), "bad") {
		t.Errorf("error = %v", err)
	}
	c.APIKey = "routing"
	if _, _, err := c.Complete(context.Background(), request()); err == nil ||
		!strings.Contains(err.Error(), "choose another OpenRouter model under Settings → Charging → AI mode") {
		t.Errorf("routing error = %v", err)
	}
	c.APIKey = "long"
	if _, _, err := c.Complete(context.Background(), request()); err == nil || !strings.Contains(err.Error(), "cut off at 8000 tokens") {
		t.Errorf("truncation error = %v", err)
	}
	c.APIKey = "empty"
	if _, _, err := c.Complete(context.Background(), request()); err == nil || err.Error() != "openrouter returned no choices" {
		t.Errorf("no choices error = %v", err)
	}
}
