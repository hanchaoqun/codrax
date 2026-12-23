package llm

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"sync/atomic"
	"testing"
	"time"
)

// Hold selected ClientHellos until cleanup. The timeout is produced by the
// real net/http transport, not an imitation of its unexported error type.
func localTLS412(t *testing.T, block func(int32) bool, handler http.HandlerFunc) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hellos atomic.Int32
	release := make(chan struct{})
	srv := httptest.NewUnstartedServer(handler)
	srv.TLS = &tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		if block(hellos.Add(1)) {
			<-release
		}
		return nil, nil
	}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	srv.Client().Transport.(*http.Transport).TLSHandshakeTimeout = 250 * time.Millisecond
	return srv, &hellos
}

func localAdapter412(url string, client *http.Client, stream bool) *OpenAIAdapter {
	a := NewOpenAIAdapter("k", "m", url, testAdapterOpts(AdapterOptions{Stream: stream, RetryMaxAttempts: 2}))
	a.httpClient, a.streamHTTPClient = client, client
	return a
}

func TestHMC412ChatTLSHandshakeBudget(t *testing.T) {
	for _, stream := range []bool{true, false} {
		for _, exhaust := range []bool{false, true} {
			t.Run(fmt.Sprintf("stream=%t/exhaust=%t", stream, exhaust), func(t *testing.T) {
				var posts, observed atomic.Int32
				srv, hellos := localTLS412(t, func(n int32) bool { return exhaust || n == 1 }, func(w http.ResponseWriter, r *http.Request) {
					posts.Add(1)
					if stream {
						fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
					} else {
						fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
					}
				})
				ctx := httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{
					TLSHandshakeDone: func(tls.ConnectionState, error) { observed.Add(1) },
				})
				retries := 0
				resp, err := localAdapter412(srv.URL, srv.Client(), stream).Chat(ctx, nil, nil, ChatOptions{
					OnRetry: func(attempt, max int, delay time.Duration, reason string) {
						retries++
						if attempt != 1 || max != 1 || delay < 0 || delay > time.Second || reason != "TLS handshake timeout" {
							t.Errorf("unexpected retry notification: %d/%d %v %q", attempt, max, delay, reason)
						}
					},
				})
				if retries != 1 || hellos.Load() != 2 || observed.Load() != 2 {
					t.Fatalf("retries=%d handshakes=%d observed=%d err=%v", retries, hellos.Load(), observed.Load(), err)
				}
				if exhaust {
					var ne net.Error
					if posts.Load() != 0 || !errors.Is(err, ErrAllRetriesExhausted) || !errors.As(err, &ne) || !ne.Timeout() ||
						IsStreamLevelRetryable(err) || IsRetryableDispatchError(err) || errors.Is(err, ErrStreamFirstByteTimeout) {
						t.Fatalf("expected terminal transport timeout, posts=%d err=%v", posts.Load(), err)
					}
				} else if err != nil || resp.Content != "ok" || posts.Load() != 1 {
					t.Fatalf("content=%q posts=%d err=%v", resp.Content, posts.Load(), err)
				}
			})
		}
	}
}

func TestHMC412ChatTLSNoReplay(t *testing.T) {
	for _, mode := range []string{"cancel", "certificate", "redirect", "partial-stream"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var posts atomic.Int32
			srv, hellos := localTLS412(t, func(int32) bool {
				if mode == "cancel" {
					cancel()
				}
				return mode == "redirect" || mode == "cancel"
			}, func(w http.ResponseWriter, r *http.Request) {
				posts.Add(1)
				w.Header().Set("Content-Length", "10000")
				fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
			})
			url := srv.URL
			if mode == "redirect" {
				src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					posts.Add(1)
					http.Redirect(w, r, srv.URL, http.StatusTemporaryRedirect)
				}))
				defer src.Close()
				url = src.URL
			}
			if mode == "certificate" {
				srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs = x509.NewCertPool()
			}
			retries, deltas := 0, 0
			_, err := localAdapter412(url, srv.Client(), true).Chat(ctx, nil, nil, ChatOptions{
				OnRetry:        func(int, int, time.Duration, string) { retries++ },
				OnContentDelta: func(string) { deltas++ },
			})
			if err == nil || retries != 0 || hellos.Load() != 1 || errors.Is(err, ErrAllRetriesExhausted) {
				t.Fatalf("retries=%d handshakes=%d err=%v", retries, hellos.Load(), err)
			}
			switch mode {
			case "cancel":
				if !errors.Is(err, context.Canceled) || posts.Load() != 0 {
					t.Fatalf("posts=%d err=%v", posts.Load(), err)
				}
			case "certificate":
				var certErr *tls.CertificateVerificationError
				if !errors.As(err, &certErr) || posts.Load() != 0 {
					t.Fatalf("posts=%d err=%v", posts.Load(), err)
				}
			case "redirect":
				var ne net.Error
				if posts.Load() != 1 || !errors.As(err, &ne) || !ne.Timeout() {
					t.Fatalf("posts=%d err=%v", posts.Load(), err)
				}
			case "partial-stream":
				if posts.Load() != 1 || deltas != 1 || !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Fatalf("posts=%d deltas=%d err=%v", posts.Load(), deltas, err)
				}
			}
		})
	}
}
