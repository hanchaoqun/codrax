package traceinput

import (
	"encoding/binary"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
)

func TestHMC436PacketFirstBytePreview(t *testing.T) {
	for _, link := range []uint32{147, pcapinput.LinkTypeLinuxSLL2} {
		body := hmc307PacketBytes()
		binary.LittleEndian.PutUint32(body[20:], link)
		path := hmc307PacketPath(t, strings.Repeat("档", 16)+".capture", body)
		m, err := Prepare(t.Context(), Options{InputPath: path, PreviewBytes: 1024})
		if err != nil {
			t.Fatal(err)
		}
		preview := m.Preview()
		for _, name := range []string{"packet_tcp_throughput", "packet_tcp_first_byte", "packet_tcp_overlaps", "packet_tcp_handshakes"} {
			if strings.Contains(preview, "view="+name) != (link == pcapinput.LinkTypeLinuxSLL2) {
				t.Errorf("incorrect navigation for %s: %s", name, preview)
			}
		}
		if len(preview) > 1024 || !strings.Contains(preview, "packet records not queried") ||
			!strings.Contains(preview, "packet_dns") || !strings.Contains(preview, "packet_target_ip") {
			t.Errorf("lost bounded navigation: %s", preview)
		}
	}
}
