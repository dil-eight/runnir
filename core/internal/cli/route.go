package cli

import (
	"context"
	"encoding/json"

	corev1 "runnir/core/internal/gen/runnir/core/v1"
	"runnir/core/internal/mcp"
	"runnir/core/internal/mcptools"
)

// bothCores sends the local tools to the background Core or to the app's,
// whichever holds the run: a run started without the app goes on in the
// background Core after the app opens.
type bothCores struct{ background, app mcp.Bridge }

func (b bothCores) CallTool(ctx context.Context, request *corev1.McpBridgeCallToolRequest) (*corev1.McpBridgeCallToolResponse, error) {
	switch request.GetTool() {
	case mcptools.GetLocalRun, mcptools.StopLocalRun:
		// A run id the background Core does not hold is the app's.
		answer, err := b.background.CallTool(ctx, request)
		if err == nil && !answer.GetIsError() {
			return answer, nil
		}
	case mcptools.ListLocalRuns, mcptools.StartLocalRun:
		// While the workspace has a run going in the background Core, it
		// lists that run and keeps the workspace to it.
		if b.going(ctx, request) {
			return b.background.CallTool(ctx, request)
		}
	}
	return b.app.CallTool(ctx, request)
}

// going reports a run of the request's workspace that has not ended in the
// background Core.
func (b bothCores) going(ctx context.Context, request *corev1.McpBridgeCallToolRequest) bool {
	var arguments struct {
		Repository string `json:"repository"`
	}
	_ = json.Unmarshal([]byte(request.GetArgumentsJson()), &arguments)
	data, _ := json.Marshal(map[string]any{"repository": arguments.Repository})
	answer, err := b.background.CallTool(ctx, &corev1.McpBridgeCallToolRequest{Client: request.GetClient(),
		Tool: mcptools.ListLocalRuns, ArgumentsJson: string(data)})
	if err != nil || answer.GetIsError() {
		return false
	}
	var list struct {
		Runs []struct {
			FinishedAt string `json:"finished_at"`
		} `json:"runs"`
	}
	if json.Unmarshal([]byte(answer.GetStructuredJson()), &list) != nil {
		return false
	}
	for _, run := range list.Runs {
		if run.FinishedAt == "" {
			return true
		}
	}
	return false
}
