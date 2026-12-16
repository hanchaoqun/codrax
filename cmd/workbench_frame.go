package cmd

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/spf13/cobra"
)

var flagWorkbenchFrame string

func init() {
	rootCmd.Flags().StringVar(&flagWorkbenchFrame, "workbench-frame", "", "analyze a Workbench single/double frame request and its evidence from one JSON file")
	var seedOutput string
	seedCmd := &cobra.Command{
		Use: "workbench-replay-seed <request.json>", Short: "Measure a Workbench replay rule on its seed frame and print JSON",
		Args: cobra.ExactArgs(1),
		// This read-only measurement has no provider or workspace dependency.
		PersistentPreRunE: func(*cobra.Command, []string) error { return nil },
		RunE: func(cmd *cobra.Command, args []string) error {
			req, err := readWorkbenchFrame(args[0])
			if err != nil {
				return err
			}
			selection, err := tool.PrepareWorkbenchFrame(cmd.Context(), req)
			if err != nil {
				return err
			}
			reply := map[string]any{
				"workbench_frame": map[string]any{"replay": selection.Workbench.Replay},
			}
			if seedOutput == "" {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(reply)
			}
			data, err := json.MarshalIndent(reply, "", "  ")
			if err != nil {
				return err
			}
			return os.WriteFile(seedOutput, append(data, '\n'), 0600)
		},
	}
	seedCmd.Flags().StringVarP(&seedOutput, "output", "o", "", "write the JSON receipt to a file (default: stdout)")
	rootCmd.AddCommand(seedCmd)
}

func readWorkbenchFrame(path string) (types.WorkbenchFrameRequest, error) {
	var req types.WorkbenchFrameRequest
	data, err := os.ReadFile(path)
	if err != nil {
		return req, err
	}
	if err := json.Unmarshal(data, &req); err != nil {
		return req, fmt.Errorf("read Workbench frame request: %w", err)
	}
	if err := tool.ValidateWorkbenchFrameRequest(req); err != nil {
		return req, err
	}
	return req, nil
}
