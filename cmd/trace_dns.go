package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func newTraceDNSCommand() *cobra.Command {
	var input string
	var limit int
	var selected []string
	command := &cobra.Command{
		Use:   "dns --input <capture.pcap> [--response-records N,M] [--limit N]",
		Short: "Pair UDP DNS records from a local classic PCAP; emit redacted JSON without a model",
		Long: "Read one local classic PCAP and report matched single-question UDP DNS requests and responses on the same recorded interface. " +
			"Packet numbers are one-based record positions in the original capture. Percentiles are nearest ranks " +
			"of capture-point intervals, not application or server time. Missing replies do not establish failure. " +
			"Counts and percentile witnesses span the full eligible population before any preview. " +
			"No repository, model, provider, live capture or network access is used. Only numeric packet witnesses, " +
			"elapsed times, aggregate counts, scope and provenance are emitted; private matching fields stay local.",
		Example: "  codrax trace dns --input capture.pcap --response-records 20,41 --limit 4",
		Args:    cobra.NoArgs,
		// A local diagnostic must not initialize the root pipeline, its providers,
		// caches, outputs or settings, even when an inherited flag is supplied.
		PersistentPreRunE: func(c *cobra.Command, _ []string) error {
			var incompatible string
			c.InheritedFlags().VisitAll(func(f *pflag.Flag) {
				if f.Changed && incompatible == "" {
					incompatible = f.Name
				}
			})
			if incompatible != "" {
				return fmt.Errorf("trace dns is an offline command; inherited --%s is not applicable", incompatible)
			}
			return nil
		},
		RunE: func(c *cobra.Command, _ []string) error {
			if strings.TrimSpace(input) == "" {
				return errors.New("trace dns requires --input <capture.pcap>")
			}
			if limit < 1 || limit > pcapinput.MaxLimit {
				return fmt.Errorf("trace dns --limit must be between 1 and %d", pcapinput.MaxLimit)
			}
			if len(selected) > pcapinput.MaxLimit {
				return fmt.Errorf("trace dns selects at most %d response records", pcapinput.MaxLimit)
			}
			ordinals := make([]uint64, 0, len(selected))
			for _, value := range selected {
				n, e := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
				if e != nil || n == 0 {
					return errors.New("trace dns --response-records expects positive one-based packet numbers")
				}
				ordinals = append(ordinals, n)
			}
			r, e := pcapinput.StreamDNS(c.Context(), input, limit, ordinals)
			if e != nil {
				return e
			}
			body, e := json.Marshal(r)
			if e != nil {
				return e
			}
			if e = r.ValidateCurrentSource(); e != nil {
				return e
			}
			_, e = c.OutOrStdout().Write(append(body, '\n'))
			return e
		},
	}
	command.Flags().StringVar(&input, "input", "", "classic PCAP capture on local disk")
	command.Flags().IntVar(&limit, "limit", pcapinput.DefaultLimit, "maximum preview pairs and unanswered packet numbers per list (1..64; does not change totals)")
	command.Flags().StringSliceVar(&selected, "response-records", nil, "one-based original response packet numbers to look up independently of preview (comma-separated; max 64)")
	command.SetHelpFunc(func(c *cobra.Command, _ []string) {
		fmt.Fprintf(c.OutOrStdout(), "%s\n\nUsage:\n  %s\n\nExamples:\n%s\n", c.Long, c.UseLine(), c.Example)
		renderTraceHelpFlagGroups(c, []traceHelpFlagGroup{{title: "Offline input and receipt", names: []string{"input", "response-records", "limit", "help"}}})
	})
	return command
}

func init() { traceCmd.AddCommand(newTraceDNSCommand()) }
