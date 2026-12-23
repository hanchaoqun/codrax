package llm

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hanchaoqun/codrax/internal/logging"
)

func openAIRequestLogDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	logger, err := logging.NewFromFlags(dir, "debug", false)
	if err != nil {
		t.Fatal(err)
	}
	previousLogger := logging.Default
	logging.SetDefault(logger)
	t.Cleanup(func() {
		logging.SetDefault(previousLogger)
		_ = logger.Close()
	})
	return dir
}

func TestHMCAttemptLogIdentity(t *testing.T) {
	dir := openAIRequestLogDir(t)
	var calls atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, _ := io.ReadAll(r.Body)
		if strings.Contains(string(payload), "attempt_id") {
			t.Error("local log identity leaked onto provider wire")
		}
		switch calls.Add(1) {
		case 1:
			// Empty stream: the next L1 attempt must get a fresh ID.
			w.Header().Set("Content-Type", "text/event-stream")
		case 2:
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
		case 3:
			cancel()
			<-r.Context().Done()
		case 4:
			io.WriteString(w, `{"choices":[{"message":{"content":"truncated"},"finish_reason":"length"}]}`)
		default:
			http.Error(w, "private failure body", http.StatusBadRequest)
		}
	}))
	defer server.Close()
	stream := NewOpenAIAdapter("k", "shared", server.URL, testAdapterOpts(AdapterOptions{Stream: true, RetryMaxAttempts: 2}))
	plain := NewOpenAIAdapter("k", "shared", server.URL, testAdapterOpts(AdapterOptions{RetryMaxAttempts: 1}))
	call := func(c context.Context, a *OpenAIAdapter, success bool) {
		t.Helper()
		_, err := a.Chat(c, []Message{{Role: "user", Content: "measure"}}, nil, ChatOptions{})
		if success != (err == nil) {
			t.Fatalf("success=%t, error=%v", success, err)
		}
	}
	call(context.Background(), stream, true)
	call(ctx, plain, false)
	call(context.Background(), plain, true)
	call(context.Background(), plain, false)
	files, err := filepath.Glob(filepath.Join(dir, "*.log"))
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one log file, got %v, %v", files, err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	records := regexp.MustCompile(`(?m)^\S+ (DEBUG|WARN) \[llm\] (request|response|failure|canceled): model=shared .*?\battempt_id=([1-9][0-9]*)\b`).FindAllStringSubmatch(string(raw), -1)
	want := []string{"failure", "response", "canceled", "response", "failure"}
	if len(records) != len(want)*2 || strings.Contains(string(raw), "private failure body") {
		t.Fatalf("expected paired local attempt metadata without provider body, got %d rows", len(records))
	}
	seen := make(map[string]bool)
	for i, terminal := range want {
		start, end := records[i*2], records[i*2+1]
		if seen[start[3]] || start[2] != "request" || end[2] != terminal || start[3] != end[3] || (i == 3 && end[1] != "WARN") {
			t.Fatalf("attempt %d: %v -> %v", i, start, end)
		}
		seen[start[3]] = true
	}
}

func TestOpenAIStreamTiming(t *testing.T) {
	dir := openAIRequestLogDir(t)
	for _, tc := range []struct {
		model, chunks, usage, wantKind, wantCached string
	}{
		{
			model: "tool",
			chunks: `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"emit"}}]}}]}` + "\n" +
				`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{}"}}]}}]}`,
			usage:      `{"prompt_tokens":96,"completion_tokens":7,"prompt_cache_hit_tokens":64}`,
			wantKind:   "tool_call_delta",
			wantCached: "64",
		},
		{
			model:      "content",
			chunks:     `{"choices":[{"delta":{"content":"answer"}}]}`,
			usage:      `{"prompt_tokens":96,"completion_tokens":7,"prompt_tokens_details":{"cached_tokens":0}}`,
			wantKind:   "content_delta",
			wantCached: "0",
		},
		{
			model:      "no_visible_output",
			chunks:     `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"emit"}}]}}]}`,
			usage:      `{"prompt_tokens":96,"completion_tokens":7}`,
			wantKind:   "none",
			wantCached: "unknown",
		},
	} {
		t.Run(tc.model, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, ": heartbeat\n\n"+
					"data: "+`{"choices":[{"delta":{"role":"assistant","reasoning_content":"thinking"}}]}`+"\n\n")
				if tc.chunks != "" {
					_, _ = io.WriteString(w, "data: "+strings.ReplaceAll(tc.chunks, "\n", "\n\ndata: ")+"\n\n")
				}
				_, _ = io.WriteString(w, "data: "+`{"choices":[],"usage":`+tc.usage+"}\n\ndata: [DONE]\n\n")
			}))
			defer server.Close()

			adapter := NewOpenAIAdapter("k", tc.model, server.URL, testAdapterOpts(AdapterOptions{Stream: true}))
			if _, err := adapter.Chat(context.Background(), []Message{{Role: "user", Content: "measure"}}, nil, ChatOptions{}); err != nil {
				t.Fatal(err)
			}
			files, err := filepath.Glob(filepath.Join(dir, "*.log"))
			if err != nil || len(files) != 1 {
				t.Fatalf("expected one log file, got %v, %v", files, err)
			}
			data, err := os.ReadFile(files[0])
			if err != nil {
				t.Fatal(err)
			}
			duration := `\d+`
			if tc.wantKind == "none" {
				duration = "unknown"
			}
			pattern := `\[llm/stream\] timing: model=` + tc.model +
				` ok=true started_at=\S+ first_output_kind=` + tc.wantKind +
				` ttft_ms=` + duration + ` after_first_output_ms=` + duration +
				` total_ms=\d+ input_tokens=96 output_tokens=7 cached_input_tokens=` + tc.wantCached + `\b`
			if !regexp.MustCompile(pattern).Match(data) {
				t.Fatalf("expected %s in logs:\n%s", pattern, data)
			}
		})
	}
}
