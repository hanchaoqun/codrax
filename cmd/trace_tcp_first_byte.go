package cmd

import (
	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/spf13/cobra"
)

func newTraceTCPFirstByteCommand() *cobra.Command {
	var input string
	var limit int
	command := &cobra.Command{
		Use:   "tcp-first-byte --input <capture.pcap> [--limit N]",
		Short: "Compare first observed reverse TCP data with the peer stream start in a classic SLL2 PCAP",
		Long: "For each eligible TCP opening, compare the first reverse data after the initiator’s first data and the first observed reverse stream byte at offset zero. " +
			"Use packet order for clock ties. Missing evidence is not a timeout. This is not application response time or proof of a request and response. " +
			"The preview limit does not change totals or the full roster digest. No network addresses, ports or packet contents are exported. " +
			"This command reads a local capture without a repository, provider, live network or model.",
		Example:           "  codrax trace tcp-first-byte --input capture.pcap --limit 4",
		Args:              cobra.NoArgs,
		PersistentPreRunE: offlinePCAPPreRun,
		RunE: func(c *cobra.Command, _ []string) error {
			if err := validateOfflinePCAPInput(c, input, limit); err != nil {
				return err
			}
			r, err := pcapinput.StreamTCPFirstByte(c.Context(), input, limit)
			if err != nil {
				return err
			}
			return writeOfflinePCAPReceipt(c, r)
		},
	}
	command.Flags().StringVar(&input, "input", "", "classic SLL2 PCAP capture on local disk")
	command.Flags().IntVar(&limit, "limit", pcapinput.DefaultLimit, "maximum eligible openings shown (1..64; does not change totals)")
	command.SetHelpFunc(offlinePCAPHelp("input", "limit", "help"))
	return command
}

func init() { traceCmd.AddCommand(newTraceTCPFirstByteCommand()) }
