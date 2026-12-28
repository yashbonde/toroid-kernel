package tools

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yashbonde/toroid-kernel/llm"
)

// browserTestAgent is the minimum Agent the browser tool needs: a work
// directory. Everything else is unused by these paths.
type browserTestAgent struct{ dir string }

func (a browserTestAgent) WorkDir() string   { return a.dir }
func (a browserTestAgent) SessionID() string { return "test-session" }
func (a browserTestAgent) Fire(context.Context, string, any) error {
	return nil
}
func (a browserTestAgent) RunSubagent(context.Context, string) (string, error) { return "", nil }
func (a browserTestAgent) BackgroundEnabled() bool                             { return false }

// stubRenderer replaces the real browser for the duration of one test and
// records the request so assertions can check clamping and target resolution.
func stubRenderer(t *testing.T, fn func(renderRequest) error) *renderRequest {
	t.Helper()
	recorded := &renderRequest{}
	original := browserRenderer
	browserRenderer = func(_ context.Context, req renderRequest) error {
		*recorded = req
		if fn != nil {
			return fn(req)
		}
		return nil
	}
	t.Cleanup(func() { browserRenderer = original })
	return recorded
}

// pageDir creates a work directory holding an index.html, which is what most of
// these tests render. resolveBrowserTarget stats the file before any renderer
// runs, so the page must exist even when the renderer is a stub.
func pageDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html></html>"), 0644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// writeManifest is the artifact-writing half a real renderer performs.
func writeManifest(t *testing.T, dir string, m RenderManifest) {
	t.Helper()
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
}

// writeTile drops a tiny PNG (the bytes need not be a valid image: the tool
// forwards them untouched) and returns its size.
func writeTile(t *testing.T, dir, name string, size int) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), make([]byte, size), 0644); err != nil {
		t.Fatalf("write tile: %v", err)
	}
}

func TestRunBrowserReturnsTilesAndSummary(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "index.html")
	if err := os.WriteFile(page, []byte("<html></html>"), 0644); err != nil {
		t.Fatal(err)
	}

	req := stubRenderer(t, func(r renderRequest) error {
		writeTile(t, r.OutDir, "screenshot-01.png", 128)
		writeTile(t, r.OutDir, "screenshot-02.png", 256)
		writeManifest(t, r.OutDir, RenderManifest{
			Title:          "Dashboard",
			URL:            r.URL,
			ScrollWidth:    1280,
			ScrollHeight:   1600,
			ViewportWidth:  1280,
			ViewportHeight: 800,
			Tiles: []Tile{
				{File: "screenshot-01.png", Width: 1280, Height: 800},
				{File: "screenshot-02.png", Y: 800, Width: 1280, Height: 800},
			},
			Console: []string{"error: API_URL is undefined"},
			Images:  []PageImage{{Src: "file:///x/missing.png", OK: false}},
		})
		return nil
	})

	res := RunBrowser(context.Background(), browserTestAgent{dir: dir}, BrowserArgs{URL: "index.html"})
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Content)
	}
	if len(res.Files) != 2 {
		t.Fatalf("want 2 image parts, got %d", len(res.Files))
	}
	for _, f := range res.Files {
		if f.MediaType != "image/png" {
			t.Errorf("media type = %q, want image/png", f.MediaType)
		}
	}
	if !strings.HasPrefix(req.URL, "file://") || !strings.HasSuffix(req.URL, "index.html") {
		t.Errorf("workspace path was not resolved to a file URL: %s", req.URL)
	}
	for _, want := range []string{"Dashboard", "2 image(s) returned", "API_URL is undefined", "missing.png", "manifest.json"} {
		if !strings.Contains(res.Content, want) {
			t.Errorf("summary missing %q:\n%s", want, res.Content)
		}
	}
	if strings.Contains(res.Content, "taller than the captured area") {
		t.Error("summary reported an uncaptured region although every scroll offset was captured")
	}
}

func TestRunBrowserClampsDefaults(t *testing.T) {
	dir := pageDir(t)
	req := stubRenderer(t, func(r renderRequest) error {
		writeManifest(t, r.OutDir, RenderManifest{ViewportWidth: r.Width, ViewportHeight: r.Height})
		return nil
	})

	res := RunBrowser(context.Background(), browserTestAgent{dir: dir}, BrowserArgs{
		URL:      "index.html",
		MaxTiles: MaxBrowserTiles + 5,
	})
	if res.IsError {
		t.Fatalf("unexpected error: %s", res.Content)
	}
	if req.Width != DefaultBrowserWidth || req.Height != DefaultBrowserHeight {
		t.Errorf("defaults = %dx%d, want %dx%d", req.Width, req.Height, DefaultBrowserWidth, DefaultBrowserHeight)
	}
	if req.MaxTiles != MaxBrowserTiles {
		t.Errorf("maxTiles = %d, want the hard cap %d", req.MaxTiles, MaxBrowserTiles)
	}
	if req.WaitMS != DefaultBrowserWaitMS {
		t.Errorf("waitMs = %d, want %d", req.WaitMS, DefaultBrowserWaitMS)
	}
}

func TestRunBrowserReportsUncapturedHeight(t *testing.T) {
	dir := pageDir(t)
	stubRenderer(t, func(r renderRequest) error {
		writeTile(t, r.OutDir, "screenshot-01.png", 64)
		writeManifest(t, r.OutDir, RenderManifest{
			ScrollWidth: 1280, ScrollHeight: 4000,
			ViewportWidth: 1280, ViewportHeight: 800,
			Tiles: []Tile{{File: "screenshot-01.png", Width: 1280, Height: 800}},
		})
		return nil
	})

	res := RunBrowser(context.Background(), browserTestAgent{dir: dir}, BrowserArgs{URL: "index.html"})
	if !strings.Contains(res.Content, "taller than the captured area") {
		t.Errorf("summary should say the page was not fully captured:\n%s", res.Content)
	}
}

func TestRunBrowserDropsOversizedTile(t *testing.T) {
	dir := pageDir(t)
	stubRenderer(t, func(r renderRequest) error {
		writeTile(t, r.OutDir, "screenshot-01.png", MaxMediaBytes+1)
		writeManifest(t, r.OutDir, RenderManifest{
			ViewportWidth: 1280, ViewportHeight: 800,
			Tiles: []Tile{{File: "screenshot-01.png", Width: 1280, Height: 800}},
		})
		return nil
	})

	res := RunBrowser(context.Background(), browserTestAgent{dir: dir}, BrowserArgs{URL: "index.html"})
	if len(res.Files) != 0 {
		t.Fatalf("oversized tile must not be attached, got %d files", len(res.Files))
	}
	if !strings.Contains(res.Content, "over the") || !strings.Contains(res.Content, "inline cap") {
		t.Errorf("summary should explain the dropped tile:\n%s", res.Content)
	}
}

func TestRunBrowserMissingFileFails(t *testing.T) {
	dir := t.TempDir()
	stubRenderer(t, func(r renderRequest) error { return nil })

	res := RunBrowser(context.Background(), browserTestAgent{dir: dir}, BrowserArgs{URL: "nope.html"})
	if !res.IsError {
		t.Fatal("rendering a missing file must fail")
	}
	if !strings.Contains(res.Content, "cannot render") {
		t.Errorf("error should name the missing path:\n%s", res.Content)
	}
}

func TestRunBrowserRendererErrorSurfaces(t *testing.T) {
	dir := pageDir(t)
	stubRenderer(t, func(r renderRequest) error { return errors.New("swiftc not found") })

	res := RunBrowser(context.Background(), browserTestAgent{dir: dir}, BrowserArgs{URL: "index.html"})
	if !res.IsError || !strings.Contains(res.Content, "swiftc not found") {
		t.Fatalf("renderer failure should reach the model:\n%s", res.Content)
	}
}

func TestResolveBrowserTarget(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "dist"), 0755); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(dir, "dist", "index.html")
	if err := os.WriteFile(page, []byte("<html></html>"), 0644); err != nil {
		t.Fatal(err)
	}

	target, sourceDir, err := resolveBrowserTarget("dist/index.html", dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if target != "file://"+page {
		t.Errorf("target = %q, want file://%s", target, page)
	}
	if sourceDir != filepath.Join(dir, "dist") {
		t.Errorf("sourceDir = %q, want %q", sourceDir, filepath.Join(dir, "dist"))
	}

	if target, _, err := resolveBrowserTarget("https://example.com/x", dir); err != nil || target != "https://example.com/x" {
		t.Errorf("http URL should pass through, got %q err=%v", target, err)
	}
	if _, _, err := resolveBrowserTarget("dist", dir); err == nil {
		t.Error("a directory must be rejected")
	}
}

func TestSweepRenderDirsRemovesOnlyStaleRenders(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", root)

	stale := filepath.Join(root, renderDirPrefix+"stale")
	fresh := filepath.Join(root, renderDirPrefix+"fresh")
	other := filepath.Join(root, "unrelated")
	for _, d := range []string{stale, fresh, other} {
		if err := os.Mkdir(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-renderDirMaxAge - time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}

	sweepRenderDirs()

	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("stale render directory should be removed, err=%v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("fresh render directory must survive: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("non-render directories must survive: %v", err)
	}
}

func TestBrowserSummaryTruncatesConsole(t *testing.T) {
	console := make([]string, 12)
	for i := range console {
		console[i] = "error: boom"
	}
	summary := browserSummary(&RenderManifest{
		Title: "x", ScrollWidth: 800, ScrollHeight: 600,
		ViewportWidth: 800, ViewportHeight: 600, Console: console,
	}, "/tmp/render", "", nil, nil)
	if !strings.Contains(summary, "Console (12)") {
		t.Errorf("summary should report the console count:\n%s", summary)
	}
	if strings.Count(summary, "error: boom") != 8 {
		t.Errorf("summary should list the first 8 console lines only:\n%s", summary)
	}
	if !strings.Contains(summary, "4 more in console.log") {
		t.Errorf("summary should note the omitted lines:\n%s", summary)
	}
}

func TestBrowserArgsValidate(t *testing.T) {
	if err := (BrowserArgs{}).Validate(); err == nil {
		t.Error("empty url must fail validation")
	}
	if err := (BrowserArgs{URL: "x", MaxTiles: -1}).Validate(); err == nil {
		t.Error("negative maxTiles must fail validation")
	}
	if err := (BrowserArgs{URL: "x"}).Validate(); err != nil {
		t.Errorf("minimal args should be valid: %v", err)
	}
}

func TestBrowserToolResultKeepsMediaForVisionModels(t *testing.T) {
	dir := pageDir(t)
	stubRenderer(t, func(r renderRequest) error {
		writeTile(t, r.OutDir, "screenshot-01.png", 32)
		writeManifest(t, r.OutDir, RenderManifest{
			ViewportWidth: 1280, ViewportHeight: 800,
			Tiles: []Tile{{File: "screenshot-01.png", Width: 1280, Height: 800}},
		})
		return nil
	})

	tool := NewBrowserTool(browserTestAgent{dir: dir}, "render")
	res, err := tool.Handler.Run(context.Background(), `{"url":"index.html","selector":"#chart"}`)
	if err != nil {
		t.Fatalf("tool run: %v", err)
	}
	if len(res.Files) != 1 {
		t.Fatalf("want one image part, got %d", len(res.Files))
	}
	var under llm.FilePart = res.Files[0]
	if under.Filename != "screenshot-01.png" {
		t.Errorf("filename = %q", under.Filename)
	}
}
