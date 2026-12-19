package traceinput

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
)

func TestHMC432PacketOverlapsPreview(t *testing.T) {
	for _, link := range []uint32{147, pcapinput.LinkTypeLinuxSLL2} {
		body := hmc307PacketBytes()
		binary.LittleEndian.PutUint32(body[20:], link)
		path := hmc307PacketPath(t, "overlap.capture", body)
		m, err := Prepare(t.Context(), Options{InputPath: path, PreviewBytes: 1024})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(m.Preview(), "view=packet_tcp_overlaps") != (link == pcapinput.LinkTypeLinuxSLL2) ||
			strings.Contains(m.Preview(), "view=packet_tcp_handshakes") != (link == pcapinput.LinkTypeLinuxSLL2) ||
			len(m.Preview()) > 1024 || !strings.Contains(m.Preview(), "packet records not queried") ||
			!strings.Contains(m.Preview(), "packet_dns") || !strings.Contains(m.Preview(), "packet_target_ip") {
			t.Errorf("incorrect link navigation: %s", m.Preview())
		}
	}
}
