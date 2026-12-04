package cmd

import (
	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/spf13/cobra"
)

func newTraceTCPHandshakesCommand() *cobra.Command {
	var input string
	var limit int
	command := &cobra.Command{
		Use:   "tcp-handshakes --input <capture.pcap> [--limit N]",
		Short: "Measure observed three-packet TCP handshakes in a local classic PCAP",
		Long: "Match an opening SYN, the reverse SYN+ACK and the following forward ACK on the same recorded interface. " +
			"Report their original packet numbers, both component intervals and the full interval at the capture point. " +
			"Only unambiguous three-packet observations count. This is not a connection success rate, application latency or time to first byte. " +
			"The preview limit does not change the total or the full roster digest. No network addresses, ports or packet contents are exported. " +
			"This command reads a local capture without a repository, provider, live network or model.",
		Example:           "  codrax trace tcp-handshakes --input capture.pcap --limit 4",
		Args:              cobra.NoArgs,
		PersistentPreRunE: offlinePCAPPreRun,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := validateOfflinePCAPInput(c, input, limit); err != nil {
				return err
			}
			r, err := pcapinput.StreamTCPHandshakes(c.Context(), input, limit)
			if err != nil {
				return err
			}
			return writeOfflinePCAPReceipt(c, r)
		},
	}
	command.Flags().StringVar(&input, "input", "", "classic PCAP capture on local disk")
	command.Flags().IntVar(&limit, "limit", pcapinput.DefaultLimit, "maximum three-packet observations shown (1..64; does not change totals)")
	command.SetHelpFunc(offlinePCAPHelp("input", "limit", "help"))
	return command
}

func init() { traceCmd.AddCommand(newTraceTCPHandshakesCommand()) }
