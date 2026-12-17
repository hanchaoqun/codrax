package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestTraceTCPLateStartsOfflineSurface(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "PRIVATE_NAME.pcap")
	header := []byte{0xd4, 0xc3, 0xb2, 0xa1, 2, 0, 4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 0, 0, 0x14, 1, 0, 0}
	if err := os.WriteFile(path, header, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		argv    []string
		failure string
	}{
		{[]string{"--input", path, "--limit", "1"}, ""},
		{nil, "requires --input"},
		{[]string{"--input", path, "--limit", "65"}, "--limit must be"},
		{[]string{"--input", path, "--providers", "disabled"}, "inherited --providers"},
		{[]string{"--input", path + ".missing"}, "pcap_tcp_source_scan_failed"},
	} {
		root := &cobra.Command{Use: "codrax", SilenceUsage: true, SilenceErrors: true, PersistentPreRunE: func(*cobra.Command, []string) error { t.Fatal("initialized provider"); return nil }}
		root.PersistentFlags().String("providers", "", "test provider")
		trace := &cobra.Command{Use: "trace"}
		sub := newTraceTCPFirstByteCommand()
		trace.AddCommand(sub)
		root.AddCommand(trace)
		help := commandHelpText(t, sub)
		if !strings.Contains(help, "--late-starts") || strings.Contains(help, "--providers") {
			t.Fatal("missing local flag or exposed global flag")
		}
		var buf bytes.Buffer
		root.SetOut(&buf)
		sub.SetOut(&buf)
		root.SetArgs(append([]string{"trace", "tcp-first-byte", "--late-starts"}, tc.argv...))
		err := root.ExecuteContext(t.Context())
		if tc.failure != "" {
			if err == nil || !strings.Contains(err.Error(), tc.failure) || strings.Contains(err.Error(), "PRIVATE_NAME") || buf.Len() != 0 {
				t.Fatal("unexpected rejection or partial publication", err)
			}
			continue
		}
		var receipt map[string]json.RawMessage
		if err != nil || json.Unmarshal(buf.Bytes(), &receipt) != nil || string(receipt["view"]) != `"tcp_late_stream_starts"` || string(receipt["status"]) != `"complete"` ||
			string(receipt["late_start_count"]) != "0" || string(receipt["members"]) != "[]" || len(receipt["ordered_late_starts_sha256"]) != 66 ||
			!bytes.Equal(receipt["ordered_late_starts_sha256"], receipt["ordered_openings_sha256"]) || strings.Contains(buf.String(), "PRIVATE_NAME") {
			t.Fatal("missing or unsafe empty receipt", err)
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal("wrote into capture directory")
	}
}
