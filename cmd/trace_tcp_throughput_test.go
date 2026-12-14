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

func TestTraceTCPThroughputOfflineSurface(t *testing.T) {
	sub, _, err := rootCmd.Find([]string{"trace", "tcp-throughput"})
	if err != nil || sub == nil || sub.Parent() != traceCmd || sub.Name() != "tcp-throughput" {
		t.Fatal("missing throughput command")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "PRIVATE_NAME.pcap")
	header := []byte{0xd4, 0xc3, 0xb2, 0xa1, 2, 0, 4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 0, 0, 0x14, 1, 0, 0}
	if err := os.WriteFile(path, header, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--input", path, "--limit", "1"}, ""},
		{nil, "requires --input"},
		{[]string{"--input", path, "--limit", "65"}, "--limit must be"},
		{[]string{"--input", path, "--providers", "x"}, "inherited --providers"},
		{[]string{"--input", path + ".missing"}, "pcap_tcp_source_scan_failed"},
	} {
		root := &cobra.Command{Use: "codrax", SilenceErrors: true, SilenceUsage: true, PersistentPreRun: func(*cobra.Command, []string) { t.Fatal("initialized provider") }}
		root.PersistentFlags().String("providers", "", "")
		root.AddCommand(newTraceTCPThroughputCommand())
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetArgs(append([]string{"tcp-throughput"}, tc.args...))
		err := root.ExecuteContext(t.Context())
		if tc.want != "" {
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "PRIVATE_NAME") || out.Len() != 0 {
				t.Fatal("unexpected error or partial result", err)
			}
			continue
		}
		var r map[string]json.RawMessage
		if err != nil || json.Unmarshal(out.Bytes(), &r) != nil || string(r["view"]) != `"tcp_throughput"` || string(r["status"]) != `"complete"` ||
			string(r["window_count"]) != "0" || string(r["members"]) != "[]" || strings.Contains(out.String(), "PRIVATE_NAME") {
			t.Fatal("unusable or unsafe empty receipt", err)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatal("wrote into source directory")
	}
}
