package cmd

import (
	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/spf13/cobra"
)

func newTraceTCPOverlapsCommand() *cobra.Command {
	var input string
	var limit int
	command := &cobra.Command{
		Use:   "tcp-overlaps --input <capture.pcap> [--limit N]",
		Short: "Count repeated TCP data positions in a local classic SLL2 PCAP",
		Long: "Count positions already observed in earlier data in the same direction on the same interface. " +
			"Empty ACKs do not count. Each packet contributes its overlap with the union of earlier data ranges, even without PSH. " +
			"Only observations with an unambiguous opening can be retransmission candidates. Duplicate capture is possible; " +
			"this does not establish payload equality, a retransmission or packet loss. " +
			"The preview limit does not change totals or the full roster digest. No network addresses, ports or packet contents are exported. " +
			"This command reads a local capture without a repository, provider, live network or model.",
		Example:           "  codrax trace tcp-overlaps --input capture.pcap --limit 4",
		Args:              cobra.NoArgs,
		PersistentPreRunE: offlinePCAPPreRun,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := validateOfflinePCAPInput(c, input, limit); err != nil {
				return err
			}
			r, err := pcapinput.StreamTCPOverlaps(c.Context(), input, limit)
			if err != nil {
				return err
			}
			return writeOfflinePCAPReceipt(c, r)
		},
	}
	command.Flags().StringVar(&input, "input", "", "classic SLL2 PCAP capture on local disk")
	command.Flags().IntVar(&limit, "limit", pcapinput.DefaultLimit, "maximum overlapping packets shown (1..64; does not change totals)")
	command.SetHelpFunc(offlinePCAPHelp("input", "limit", "help"))
	return command
}

func init() { traceCmd.AddCommand(newTraceTCPOverlapsCommand()) }
