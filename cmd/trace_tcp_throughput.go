package cmd

import (
	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/spf13/cobra"
)

func newTraceTCPThroughputCommand() *cobra.Command {
	var input string
	var limit int
	command := &cobra.Command{
		Use:   "tcp-throughput --input <capture.pcap> [--limit N]",
		Short: "Measure TCP payload and new sequence bytes in five-second capture windows",
		Long: "Read a local classic SLL2 PCAP without a repository, provider, network or model. " +
			"Compare all observed payload with first-seen sequence positions per flow direction, across windows. " +
			"Only unique openings through the first FIN or RST identify the initiator and peer. Other traffic is counted separately. " +
			"Windows start at the earliest TCP data timestamp. The last ends at the latest data timestamp. Rates are null at zero duration. " +
			"These are capture rates, not application throughput or proof of delivery. No network addresses, ports or packet contents are exported.",
		Example:           "  codrax trace tcp-throughput --input capture.pcap --limit 4",
		Args:              cobra.NoArgs,
		PersistentPreRunE: offlinePCAPPreRun,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := validateOfflinePCAPInput(c, input, limit); err != nil {
				return err
			}
			r, err := pcapinput.StreamTCPThroughput(c.Context(), input, limit)
			if err != nil {
				return err
			}
			return writeOfflinePCAPReceipt(c, r)
		},
	}
	command.Flags().StringVar(&input, "input", "", "classic SLL2 PCAP capture on local disk")
	command.Flags().IntVar(&limit, "limit", pcapinput.DefaultLimit, "maximum windows shown (1..64; does not change totals or full digest)")
	command.SetHelpFunc(offlinePCAPHelp("input", "limit", "help"))
	return command
}

func init() { traceCmd.AddCommand(newTraceTCPThroughputCommand()) }
