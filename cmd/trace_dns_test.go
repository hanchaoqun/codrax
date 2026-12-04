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

func TestTraceDNSOfflineSurface(t *testing.T) {
	root := &cobra.Command{Use: "codrax", SilenceUsage: true, SilenceErrors: true, PersistentPreRunE: func(*cobra.Command, []string) error { return errors.New("network pipeline unexpectedly initialized") }}
	root.PersistentFlags().String("providers", "", "must not be used")
	trace := &cobra.Command{Use: "trace"}
	dns := newTraceDNSCommand()
	trace.AddCommand(dns)
	root.AddCommand(trace)
	help := commandHelpText(t, dns)
	if !strings.Contains(help, "--response-records") || strings.Contains(help, "--providers") {
		t.Fatal("offline help not isolated")
	}
	dir := t.TempDir()
	input := filepath.Join(dir, "PRIVATE_NAME.pcap")
	if err := os.WriteFile(input, []byte{0xd4, 0xc3, 0xb2, 0xa1, 2, 0, 4, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 0, 0, 101, 0, 0, 0}, 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	root.SetOut(&out)
	dns.SetOut(&out)
	root.SetArgs([]string{"trace", "dns", "--input", input, "--response-records", "17,21"})
	if e := root.ExecuteContext(t.Context()); e != nil {
		t.Fatal(e)
	}
	var result map[string]any
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result["capture_records"] != float64(0) || result["status"] != "complete" || result["view"] != "dns_transactions" ||
		strings.Contains(out.String(), "PRIVATE_NAME") {
		t.Fatalf("unexpected CLI result: %v %s", err, out.String())
	}
	files, e := os.ReadDir(dir)
	if e != nil || len(files) != 1 {
		t.Fatal("offline utility created a sidecar")
	}
	out.Reset()
	root.SetArgs([]string{"trace", "dns", "--input", input, "--providers", "unused"})
	if e := root.ExecuteContext(t.Context()); e == nil || !strings.Contains(e.Error(), "inherited --providers") || out.Len() != 0 {
		t.Fatalf("conflicting inherited flag silently ignored: %v", e)
	}
}
