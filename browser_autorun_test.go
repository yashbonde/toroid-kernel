package toroid

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yashbonde/toroid-kernel/llm"
)

// testKernel is a Kernel with only the fields auto-render reads. NewKernel would
// reach for the model catalog; this path never does.
func testKernel(t *testing.T, includeBrowser, autoRender bool) *Kernel {
	t.Helper()
	return &Kernel{Cfg: Config{
		WorkDir:            t.TempDir(),
		SessionID:          "auto-render-test",
		IncludeBrowserTool: includeBrowser,
		AutoRenderHTML:     autoRender,
	}}
}

func writeCall(name, args string) llm.ToolCallPart {
	return llm.ToolCallPart{ID: "call-1", Name: name, Arguments: args}
}

func TestAutoRenderHTMLSkipsWhenDisabled(t *testing.T) {
	page := "index.html"
	for _, tc := range []struct {
		name           string
		includeBrowser bool
		autoRender     bool
	}{
		{name: "browser tool off", includeBrowser: false, autoRender: true},
		{name: "auto render off", includeBrowser: true, autoRender: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := testKernel(t, tc.includeBrowser, tc.autoRender)
			files, note := k.autoRenderHTML(context.Background(),
				writeCall("write", `{"path":"`+page+`"}`), "File written successfully.")
			if len(files) != 0 || note != "" {
				t.Fatalf("auto-render must stay silent when disabled, got %d files note=%q", len(files), note)
			}
		})
	}
}

func TestAutoRenderHTMLIgnoresNonHTMLAndFailures(t *testing.T) {
	k := testKernel(t, true, true)
	cases := []struct {
		name   string
		call   llm.ToolCallPart
		result string
	}{
		{name: "go file", call: writeCall("write", `{"path":"main.go"}`), result: "File written successfully."},
		{name: "failed write", call: writeCall("write", `{"path":"index.html"}`), result: "Error: permission denied"},
		{name: "read tool", call: writeCall("read", `{"path":"index.html"}`), result: "content"},
		{name: "legacy filePath key", call: writeCall("edit", `{"filePath":"notes.md"}`), result: "File edited successfully."},
		{name: "bad json", call: writeCall("write", `not json`), result: "File written successfully."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files, note := k.autoRenderHTML(context.Background(), tc.call, tc.result)
			if len(files) != 0 || note != "" {
				t.Fatalf("expected no auto-render, got %d files note=%q", len(files), note)
			}
		})
	}
}

// TestAutoRenderHTMLRendersWrittenPage exercises the real renderer dispatch with
// a stub binary standing in for the WebKit helper, which is what the kernel
// passes to the macOS renderer through TOROID_BROWSER_RENDERER.
func TestAutoRenderHTMLRendersWrittenPage(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the stub replaces the macOS renderer binary")
	}

	stub := filepath.Join(t.TempDir(), "render")
	script := `#!/bin/sh
# $1 url, $2 outdir — write the artifacts a real render produces.
printf 'PNG' > "$2/screenshot-01.png"
cat > "$2/manifest.json" <<'JSON'
{"title":"Stub","url":"x","scrollWidth":1280,"scrollHeight":800,
 "viewportWidth":1280,"viewportHeight":800,
 "tiles":[{"file":"screenshot-01.png","x":0,"y":0,"width":1280,"height":800}],
 "console":["error: boom"],"images":[],"errors":[]}
JSON
`
	if err := os.WriteFile(stub, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TOROID_BROWSER_RENDERER", stub)

	k := testKernel(t, true, true)
	if err := os.WriteFile(filepath.Join(k.Cfg.WorkDir, "index.html"), []byte("<html></html>"), 0644); err != nil {
		t.Fatal(err)
	}

	files, note := k.autoRenderHTML(context.Background(),
		writeCall("write", `{"path":"index.html"}`), "File written successfully.")
	if len(files) != 1 {
		t.Fatalf("want one rendered image, got %d (note=%q)", len(files), note)
	}
	if files[0].MediaType != "image/png" {
		t.Errorf("media type = %q", files[0].MediaType)
	}
	if !strings.Contains(note, "Auto-rendered") || !strings.Contains(note, "boom") {
		t.Errorf("note should announce the render and carry the console error:\n%s", note)
	}
}

// TestAutoRenderHTMLReportsRenderFailure keeps a broken renderer from turning a
// successful write into a silent no-op: the write stands, and the failure is
// reported in the same tool result.
func TestAutoRenderHTMLReportsRenderFailure(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the stub replaces the macOS renderer binary")
	}
	stub := filepath.Join(t.TempDir(), "render")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nexit 3\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TOROID_BROWSER_RENDERER", stub)

	k := testKernel(t, true, true)
	if err := os.WriteFile(filepath.Join(k.Cfg.WorkDir, "index.html"), []byte("<html></html>"), 0644); err != nil {
		t.Fatal(err)
	}

	files, note := k.autoRenderHTML(context.Background(),
		writeCall("write", `{"path":"index.html"}`), "File written successfully.")
	if len(files) != 0 {
		t.Fatalf("a failed render must not attach images, got %d", len(files))
	}
	if !strings.Contains(note, "Auto-render failed") {
		t.Fatalf("note should report the failed render:\n%s", note)
	}
}
