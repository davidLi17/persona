package toolcli

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/nwverse/persona/server/internal/proto"
)

// Only continue formats whose paging/section arguments are known. Unknown
// truncation gets a hint, never an invented command or a repeated write.
func continuation(name string, args json.RawMessage, res proto.ToolResult) (hint, next string) {
	var page struct {
		NextCursor string `json:"next_cursor"`
		Truncated  bool   `json:"truncated"`
	}
	text := firstText(res)
	_ = json.Unmarshal([]byte(text), &page)
	updates := map[string]any{}
	if name == "repositories_list" && page.NextCursor != "" {
		updates["cursor"] = page.NextCursor
	}
	if name == "kb_get" && strings.Contains(text, "truncated in compact view; pass section=\"summary\"") {
		updates["section"] = "summary"
	}
	if len(updates) == 0 {
		if page.Truncated || page.NextCursor != "" {
			return "The server returned a partial result. Read the tool help for continuation parameters.", ""
		}
		return "", ""
	}
	var in map[string]any
	if json.Unmarshal(args, &in) != nil {
		return "Read the tool help for continuation parameters.", ""
	}
	for key, value := range updates {
		in[key] = value
	}
	raw, _ := json.Marshal(in)
	quoted := strings.ReplaceAll(string(raw), "'", "'\\''")
	if runtime.GOOS == "windows" {
		quoted = strings.ReplaceAll(string(raw), "'", "''")
	}
	return "More content is available; continue with the same query.", "personad tool " + name + " '" + quoted + "'"
}

// Text stays in order. Binary blocks are private files in a per-call temporary
// directory; blocks without inline data are preserved as JSON instead of lost.
func writeResult(w io.Writer, result proto.ToolResult) error {
	dir := ""
	for i, block := range result.Content {
		if block.Type == "text" {
			if _, err := fmt.Fprintln(w, block.Text); err != nil {
				return err
			}
			continue
		}
		var data []byte
		var err error
		ext := ".json"
		if block.Data != "" {
			data, err = base64.StdEncoding.DecodeString(block.Data)
			ext = ".bin"
			if extensions, _ := mime.ExtensionsByType(block.MimeType); len(extensions) > 0 {
				ext = extensions[0]
			}
		} else {
			data, err = json.Marshal(block)
		}
		if err != nil {
			return fmt.Errorf("content block %d: %w", i+1, err)
		}
		if dir == "" {
			dir, err = os.MkdirTemp("", "persona-tool-*")
			if err != nil {
				return err
			}
		}
		path := filepath.Join(dir, fmt.Sprintf("%d%s", i+1, ext))
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, path); err != nil {
			return err
		}
	}
	return nil
}
