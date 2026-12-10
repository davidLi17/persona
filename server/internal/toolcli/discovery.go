package toolcli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/nwverse/persona/server/internal/nodeclient"
	"github.com/nwverse/persona/server/internal/proto"
)

func toolCatalog(ctx context.Context) ([]proto.Tool, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	line, err := dial(ctx, map[string]any{"kind": "cli.tools", "pane": nodeclient.HookPane(os.Getenv),
		"codex_thread_id": os.Getenv("CODEX_THREAD_ID")})
	if err != nil {
		return nil, err
	}
	var reply struct {
		Tools []proto.Tool `json:"tools"`
		Error string       `json:"error"`
	}
	if err := json.Unmarshal(line, &reply); err != nil {
		return nil, fmt.Errorf("bad tool catalog: %w", err)
	}
	if reply.Error != "" {
		return nil, fmt.Errorf("%s", reply.Error)
	}
	slices.SortFunc(reply.Tools, func(a, b proto.Tool) int { return strings.Compare(a.Name, b.Name) })
	return reply.Tools, nil
}

func showTools(ctx context.Context, name, format string, stdout io.Writer, out failer) int {
	tools, err := toolCatalog(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return out.unreachable(ctx, err)
		}
		return out.fail(exitUnavailable, err.Error(), 0)
	}
	if name != "" {
		for _, tool := range tools {
			if tool.Name != name {
				continue
			}
			if format == "json" {
				if err := json.NewEncoder(stdout).Encode(tool); err != nil {
					return out.fail(exitFailed, err.Error(), 0)
				}
			} else {
				fmt.Fprintf(stdout, "%s\n\n%s\n\nParameters (JSON Schema):\n", tool.Name, tool.Description)
				var schema any
				if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
					return out.fail(exitFailed, err.Error(), 0)
				}
				enc := json.NewEncoder(stdout)
				enc.SetIndent("", "  ")
				if err := enc.Encode(schema); err != nil {
					return out.fail(exitFailed, err.Error(), 0)
				}
			}
			return exitOK
		}
		p := out.problem(exitUnavailable, "tool is not available for this session: "+name, 0)
		out.suggest(&p, tools)
		return out.emit(exitUnavailable, p)
	}
	if format == "json" {
		if err := json.NewEncoder(stdout).Encode(tools); err != nil {
			return out.fail(exitFailed, err.Error(), 0)
		}
	} else {
		for _, tool := range tools {
			purpose, _, _ := strings.Cut(strings.TrimSpace(tool.Description), "\n")
			fmt.Fprintf(stdout, "%s\t%s\n", tool.Name, purpose)
		}
	}
	return exitOK
}
