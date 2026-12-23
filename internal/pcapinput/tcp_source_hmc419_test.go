package pcapinput

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"testing"
)

func TestHMC419TCPSourceVersionReceipt(t *testing.T) {
	t.Run("handshakes", checkTCPSourceVersion(StreamTCPHandshakes))
	t.Run("first_byte", checkTCPSourceVersion(StreamTCPFirstByte))
	t.Run("late_starts", checkTCPSourceVersion(StreamTCPLateStarts))
	t.Run("overlaps", checkTCPSourceVersion(StreamTCPOverlaps))
	t.Run("throughput", checkTCPSourceVersion(StreamTCPThroughput))
}

func checkTCPSourceVersion[T any](scan func(context.Context, string, int) (T, error)) func(*testing.T) {
	return func(t *testing.T) {
		// The packet query envelope takes the value, not a pointer to a
		// mutable scanner, as its private receipt.
		type receipt interface {
			ValidateCurrentSource() error
			SourceVersionToken() string
		}
		body := hsCapture(
			hsPacket{iface: 3, flags: tcpSYN, seq: 4}.frame(),
			hsPacket{iface: 3, flags: tcpSYN | tcpACK, reverse: true, seq: 8, ack: 5}.frame(),
			hsPacket{iface: 3, flags: tcpACK, seq: 5, ack: 9, data: 2}.frame(),
		)
		path := putCapture(t, body)
		read := func() receipt {
			t.Helper()
			inventory, err := Stream(t.Context(), path, 1)
			if err != nil || inventory.ValidateCurrentSource() != nil {
				t.Fatal("invalid reference generation", err)
			}
			result, err := scan(t.Context(), path, 1)
			if err != nil {
				t.Fatal(err)
			}
			r, ok := any(result).(receipt)
			if !ok {
				t.Fatalf("%T does not implement the packet query receipt", result)
			}
			if r.ValidateCurrentSource() != nil || r.SourceVersionToken() == "" || r.SourceVersionToken() != inventory.SourceVersionToken() {
				t.Fatal("TCP receipt does not identify the scanned generation")
			}
			return r
		}
		old := read()
		token := old.SourceVersionToken()
		var restored T
		unbound := func() {
			t.Helper()
			r := any(restored).(receipt)
			if r.ValidateCurrentSource() == nil || r.SourceVersionToken() != "" {
				t.Fatal("unbound value acquired a live source identity")
			}
		}
		unbound()
		wire, err := json.Marshal(old)
		if err != nil || bytes.Contains(wire, []byte(token)) || bytes.Contains(wire, []byte(path)) {
			t.Fatal("private source escaped into public result", err)
		}
		if err := json.Unmarshal(wire, &restored); err != nil {
			t.Fatal(err)
		}
		unbound()
		// Same content and path, different file. A digest cannot distinguish
		// these generations, and a late lookup would relabel the old result.
		if err := os.Rename(putCapture(t, body), path); err != nil {
			t.Fatal(err)
		}
		if old.SourceVersionToken() != token || old.ValidateCurrentSource() == nil {
			t.Fatal("superseded TCP receipt changed identity or remained valid")
		}
		if read().SourceVersionToken() == token {
			t.Fatal("new scan reused the old receipt")
		}
	}
}
