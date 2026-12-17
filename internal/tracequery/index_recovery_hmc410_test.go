package tracequery

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHMC410FullFirstRecoveryScope(t *testing.T) {
	data := strings.Repeat("noise-9 (9) [001] .... 0.100000: cpu_frequency: state=1000000 cpu_id=1\n", 4)
	for _, tc := range []struct {
		name              string
		explicit, replace bool
		cap, want         int
	}{
		{"full only", false, false, 100, 0},
		{"smaller caller budget", true, false, 1, 1},
		{"refused budget", true, false, 100, 2},
		{"changed source", true, true, 0, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "small.ftrace")
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			opts := BuildOptions{AllowWindowedParse: true, TimeStartSet: tc.explicit, TimeEndSet: tc.explicit, TimeEnd: 1, MaxEvents: tc.cap}
			calls := 0
			idx, err := BuildIndexFullFirst(context.Background(), path, 2, opts, func(got BuildOptions) (*Index, error) {
				calls++
				if got.MaxEvents != tc.want || got.TimeStart != 0 || !got.TimeStartSet || !got.TimeEndSet || got.TimeEnd != 1 {
					t.Fatalf("wrong retry scope: %+v", got)
				}
				if tc.replace {
					if err := os.WriteFile(path, []byte(data+data), 0600); err != nil {
						t.Fatal(err)
					}
				}
				return &Index{}, nil
			})
			switch {
			case !tc.explicit:
				if calls != 0 || idx != nil || SoleIndexLimit(err) == nil {
					t.Fatalf("unscoped: calls=%d, result=%v, error=%v", calls, idx != nil, err)
				}
			case tc.replace:
				if calls != 1 || idx != nil || err == nil || SoleIndexLimit(err) != nil {
					t.Fatalf("source drift: calls=%d, result=%v, error=%v", calls, idx != nil, err)
				}
			default:
				if calls != 1 || idx == nil || err != nil {
					t.Fatalf("recovery: calls=%d, result=%v, error=%v", calls, idx != nil, err)
				}
			}
		})
	}
}
