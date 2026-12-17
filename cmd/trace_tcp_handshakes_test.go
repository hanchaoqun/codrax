package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestTraceTCPHandshakesOfflineSurface(t *testing.T) {
	cmd, _, err := rootCmd.Find([]string{"trace", "tcp-handshakes"})
	if err != nil || cmd == nil || cmd.Parent() != traceCmd || cmd.Name() != "tcp-handshakes" {
		t.Fatal("offline TCP handshake subcommand not registered")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "PRIVATE_NAME.pcap")
	header := []byte{0xd4, 0xc3, 0xb2, 0xa1, 2, 0, 4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 0, 0, 0x14, 1, 0, 0}
	if err := os.WriteFile(path, header, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		argv      []string
		errorText string
	}{
		{"empty_capture", []string{"--input", path, "--limit", "1"}, ""},
		{"needs_input", nil, "requires --input"},
		{"invalid_budget", []string{"--input", path, "--limit", "0"}, "--limit must be"},
		{"arguments_not_allowed", []string{"--input", path, "unexpected"}, "unknown command"},
		{"never_initialize_provider", []string{"--input", path, "--providers", "do-not-open"}, "inherited --providers"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := &cobra.Command{Use: "codrax", SilenceUsage: true, SilenceErrors: true, PersistentPreRunE: func(*cobra.Command, []string) error { t.Fatal("offline mode initialized a provider"); return nil }}
			root.PersistentFlags().String("providers", "", "test-only provider")
			trace := &cobra.Command{Use: "trace"}
			sub := newTraceTCPHandshakesCommand()
			trace.AddCommand(sub)
			root.AddCommand(trace)
			help := commandHelpText(t, sub)
			if !strings.Contains(help, "--limit") || strings.Contains(help, "--providers") {
				t.Fatal("offline help exposed global configuration")
			}
			var out bytes.Buffer
			root.SetOut(&out)
			sub.SetOut(&out)
			root.SetArgs(append([]string{"trace", "tcp-handshakes"}, tc.argv...))
			err := root.ExecuteContext(t.Context())
			if tc.errorText != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errorText) || out.Len() != 0 {
					t.Fatalf("wrong refusal: %v (output %q)", err, out.String())
				}
				return
			}
			var r struct {
				View, Status string
				TripleCount  *int `json:"triple_count"`
				Packets      *int `json:"packet_count"`
			}
			if err != nil || json.Unmarshal(out.Bytes(), &r) != nil || r.View != "tcp_handshakes" || r.Status != "complete" || r.TripleCount == nil || *r.TripleCount != 0 || r.Packets == nil || *r.Packets != 0 || strings.Contains(out.String(), path) {
				t.Fatalf("unexpected offline receipt: %v %s", err, out.String())
			}
		})
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal("wrote into capture directory")
	}
}

type stalePCAPReceipt struct{}

func (stalePCAPReceipt) ValidateCurrentSource() error { return errors.New("source changed") }

func TestOfflinePCAPWithholdsStaleReceipt(t *testing.T) {
	c := &cobra.Command{}
	var out bytes.Buffer
	c.SetOut(&out)
	if err := writeOfflinePCAPReceipt(c, stalePCAPReceipt{}); err == nil || out.Len() != 0 {
		t.Fatalf("stale result published: %v %q", err, out.String())
	}
}
