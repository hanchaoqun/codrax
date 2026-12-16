//go:build windows

package hitraceconv

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestManagedOutputWindowsExclusiveStreamChild(t *testing.T) {
	output, err := NewManagedOutputDirectory(t.TempDir(), "", "stream-*")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := output.Cleanup(); err != nil {
			t.Error(err)
		}
	}()
	f, err := output.CreateFile("input.trace")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if again, err := output.CreateFile("input.trace"); err == nil {
		again.Close()
		t.Fatal("replaced existing stream")
	}
	if err := os.Rename(output.Path(), output.Path()+"-moved"); err == nil {
		t.Fatal("rename bypassed managed directory guard")
	}
}

func TestManagedOutputWindowsPublishReadAndRollback(t *testing.T) {
	anchor := t.TempDir()
	output, err := NewManagedOutputDirectory(anchor, "", "trace-input-*")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := output.Cleanup(); err != nil {
			t.Error(err)
		}
	}()
	ledger, err := newConversionFileLedger()
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.cleanup()
	for _, leaf := range []string{"capture.systrace", "capture.tracebundle.json"} {
		path := filepath.Join(output.Path(), leaf)
		target, err := prepareSealedConversionPublicationTarget(path, ".output-*", anchor)
		if err != nil {
			t.Fatal(err)
		}
		defer target.Cleanup()
		if err := os.WriteFile(target.StagingPath, []byte(leaf), 0o600); err != nil {
			t.Fatal(err)
		}
		source, err := target.stagingDir.AdoptRegularChild(leaf, true)
		if err != nil {
			t.Fatal(err)
		}
		defer source.Close()
		if err := publishSealedConversionFileNoReplace(context.Background(), target, source, ledger); err != nil {
			t.Fatal(err)
		}
		if body, err := os.ReadFile(path); err != nil || string(body) != leaf {
			t.Fatalf("read held output %s: got %q, err=%v", leaf, body, err)
		}
		if err := os.WriteFile(path, []byte("changed"), 0o600); err == nil {
			t.Fatal("published file accepted a writer before commit")
		}
	}
	if err := ledger.cleanup(); err != nil {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(output.Path()); err != nil || len(files) != 0 {
		t.Fatalf("rollback left outputs %v, err=%v", files, err)
	}
}
