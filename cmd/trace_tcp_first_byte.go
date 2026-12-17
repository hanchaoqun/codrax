package cmd

import (
	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/spf13/cobra"
)

func newTraceTCPFirstByteCommand() *cobra.Command {
	var input string
	var limit int
	var lateStarts bool
	command := &cobra.Command{
		Use:   "tcp-first-byte --input <capture.pcap> [--late-starts] [--limit N]",
		Short: "Compare first observed reverse TCP data with the peer stream start in a classic SLL2 PCAP",
		Long: "For each eligible TCP opening, compare the first reverse data after the initiator’s first data and the first observed reverse stream byte at offset zero. " +
			"The default view stops at the first FIN (including its data) or RST. Use --late-starts for a separate roster of reverse stream starts " +
			"captured after a payload-free reverse FIN, within its sequence bound and later confirmed by an initiator ACK at FIN+1. " +
			"Use packet order for clock ties. Capture order does not establish send order. Missing evidence is not a timeout. This is not application response time or proof of a request and response. " +
			"The preview limit does not change totals or the full roster digest. No network addresses, ports or packet contents are exported. " +
			"This command reads a local capture without a repository, provider, live network or model.",
		Example:           "  codrax trace tcp-first-byte --input capture.pcap --limit 4\n  codrax trace tcp-first-byte --input capture.pcap --late-starts",
		Args:              cobra.NoArgs,
		PersistentPreRunE: offlinePCAPPreRun,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := validateOfflinePCAPInput(c, input, limit); err != nil {
				return err
			}
			if lateStarts {
				r, err := pcapinput.StreamTCPLateStarts(c.Context(), input, limit)
				if err != nil {
					return err
				}
				return writeOfflinePCAPReceipt(c, r)
			}
			r, err := pcapinput.StreamTCPFirstByte(c.Context(), input, limit)
			if err != nil {
				return err
			}
			return writeOfflinePCAPReceipt(c, r)
		},
	}
	command.Flags().StringVar(&input, "input", "", "classic SLL2 PCAP capture on local disk")
	command.Flags().BoolVar(&lateStarts, "late-starts", false, "show only ACK-confirmed reverse stream starts first captured after the reverse FIN")
	command.Flags().IntVar(&limit, "limit", pcapinput.DefaultLimit, "maximum roster members shown (1..64; does not change totals)")
	command.SetHelpFunc(offlinePCAPHelp("input", "late-starts", "limit", "help"))
	return command
}

func init() { traceCmd.AddCommand(newTraceTCPFirstByteCommand()) }
