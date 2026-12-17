package cmd

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Override the root pipeline hook: offline receipt commands need no provider,
// workspace, cache or live capture. Reject rather than ignore an inherited option.
func offlinePCAPPreRun(c *cobra.Command, _ []string) error {
	var incompatible string
	c.InheritedFlags().VisitAll(func(f *pflag.Flag) {
		if f.Changed && incompatible == "" {
			incompatible = f.Name
		}
	})
	if incompatible != "" {
		return fmt.Errorf("trace %s is an offline command; inherited --%s is not applicable", c.Name(), incompatible)
	}
	return nil
}

func validateOfflinePCAPInput(c *cobra.Command, input string, limit int) error {
	if strings.TrimSpace(input) == "" {
		return fmt.Errorf("trace %s requires --input <capture.pcap>", c.Name())
	}
	if limit < 1 || limit > pcapinput.MaxLimit {
		return fmt.Errorf("trace %s --limit must be between 1 and %d", c.Name(), pcapinput.MaxLimit)
	}
	return nil
}

func writeOfflinePCAPReceipt(c *cobra.Command, result interface{ ValidateCurrentSource() error }) error {
	body, err := json.Marshal(result)
	if err != nil {
		return err
	}
	if err := result.ValidateCurrentSource(); err != nil {
		return err
	}
	_, err = c.OutOrStdout().Write(append(body, '\n'))
	return err
}

func offlinePCAPHelp(names ...string) func(*cobra.Command, []string) {
	return func(c *cobra.Command, _ []string) {
		fmt.Fprintf(c.OutOrStdout(), "%s\n\nUsage:\n  %s\n\nExamples:\n%s\n", c.Long, c.UseLine(), c.Example)
		renderTraceHelpFlagGroups(c, []traceHelpFlagGroup{{title: "Offline input and receipt", names: names}})
	}
}
