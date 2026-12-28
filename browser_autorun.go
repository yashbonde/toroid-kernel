package toroid

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/yashbonde/toroid-kernel/llm"
	"github.com/yashbonde/toroid-kernel/tools"
)

// htmlExtensions are the files the harness renders on its own after a write.
var htmlExtensions = map[string]bool{".html": true, ".htm": true}

// autoRenderHTML renders an HTML file that write or edit just produced and
// returns the images plus a summary line, so the model sees the page in the same
// step that created it instead of remembering to ask.
//
// Only successful calls count: a failed edit leaves the old file on disk, and
// rendering that would describe a page the model did not just write.
func (k *Kernel) autoRenderHTML(ctx context.Context, call llm.ToolCallPart, resultText string) ([]llm.FilePart, string) {
	if !k.Cfg.IncludeBrowserTool || !k.Cfg.AutoRenderHTML {
		return nil, ""
	}
	if strings.HasPrefix(resultText, "Error:") {
		return nil, ""
	}
	switch call.Name {
	case "write", "edit", "multiedit":
	default:
		return nil, ""
	}

	var args struct {
		Path    string `json:"path"`
		OldPath string `json:"filePath"`
	}
	if json.Unmarshal([]byte(call.Arguments), &args) != nil {
		return nil, ""
	}
	path := args.Path
	if path == "" {
		path = args.OldPath
	}
	if !htmlExtensions[strings.ToLower(filepath.Ext(path))] {
		return nil, ""
	}

	res := tools.RunBrowser(ctx, k, tools.BrowserArgs{URL: path})
	if res.IsError {
		return nil, "\nAuto-render failed: " + res.Content
	}
	return res.Files, "\n\nAuto-rendered the page just written:\n" + res.Content
}
