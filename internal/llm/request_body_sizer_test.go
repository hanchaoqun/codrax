package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// The size an adapter reports for a request's body is the size of the body
// it sends: both come from the one function that builds and marshals it.
func TestRequestBodyBytesIsTheBodyChatSends(t *testing.T) {
	messages := []Message{{Role: "system", Content: "teach <&> 中文"}, {Role: "user", Content: "ask"}}
	tools := []ToolSchema{{Name: "emit", Description: "emit it", Parameters: json.RawMessage(`{"type":"object","properties":{"a":{"type":"string"}}}`)}}
	for _, tc := range []struct {
		name  string
		opts  AdapterOptions
		chat  ChatOptions
		extra bool
	}{
		{"plain", AdapterOptions{}, ChatOptions{}, false},
		{"streamed with an output cap and a tool choice", AdapterOptions{Stream: true, MaxOutputTokens: 8192}, ChatOptions{ToolChoice: "required"}, false},
		{"provider fields", AdapterOptions{RequestExtra: map[string]any{"top_k": 3, "thinking": map[string]any{"type": "disabled"}}}, ChatOptions{ToolChoice: "required"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var bodies [][]byte
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				mu.Lock()
				bodies = append(bodies, body)
				mu.Unlock()
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":{"message":"sized only"}}`)
			}))
			defer server.Close()
			tc.opts.RequestTimeout, tc.opts.RetryMaxAttempts = time.Minute, 1
			adapter, err := NewOpenAIAdapterWithError("key", "model-x", server.URL, tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = adapter.Chat(context.Background(), messages, tools, tc.chat)
			if len(bodies) != 1 {
				t.Fatalf("the adapter sent %d bodies", len(bodies))
			}
			for name, sizer := range map[string]Adapter{"adapter": adapter, "telemetry": NewTelemetryAdapter(adapter, func(RequestTelemetry) {}),
				"fallback head": NewFallbackAdapter(adapter, &noSizerAdapter{})} {
				n, ok := RequestBodyBytes(sizer, messages, tools, tc.chat)
				if !ok || n != len(bodies[0]) {
					t.Fatalf("%s sizes the body at %d (ok=%v); the body sent is %d bytes", name, n, ok, len(bodies[0]))
				}
			}
			if other, _ := RequestBodyBytes(adapter, messages, tools, ChatOptions{}); tc.chat.ToolChoice != "" && other == len(bodies[0]) {
				t.Fatal("the tool choice is part of the body, so sizing without it must differ")
			}
		})
	}
	for name, adapter := range map[string]Adapter{"no sizer": &noSizerAdapter{}, "telemetry over no sizer": NewTelemetryAdapter(&noSizerAdapter{}, func(RequestTelemetry) {}),
		"fallback headed by no sizer": NewFallbackAdapter(&noSizerAdapter{}), "empty fallback": NewFallbackAdapter()} {
		if n, ok := RequestBodyBytes(adapter, messages, tools, ChatOptions{}); ok || n != 0 {
			t.Fatalf("%s cannot size a body, got %d ok=%v", name, n, ok)
		}
	}
}

type noSizerAdapter struct{}

func (*noSizerAdapter) Chat(context.Context, []Message, []ToolSchema, ChatOptions) (Response, error) {
	return Response{}, nil
}
func (*noSizerAdapter) ModelID() string               { return "none" }
func (*noSizerAdapter) MaxContextTokens() int         { return 1000 }
func (*noSizerAdapter) MaxOutputTokens() int          { return 0 }
func (*noSizerAdapter) RequestTimeout() time.Duration { return 0 }
func (*noSizerAdapter) RetryMaxAttempts() int         { return 1 }
