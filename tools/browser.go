package tools

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/yashbonde/toroid-kernel/llm"
)

// The browser tool renders a page and hands back viewport-sized images so a
// vision-capable model can see what the HTML actually looks like and decide the
// next edit. It never returns a full-page capture: a tall screenshot is
// downscaled by every vision provider into an unreadable strip while still
// costing thousands of tokens.
//
// One render writes a structured artifact directory under the OS temp dir, so a
// later step can inspect the DOM, the console log or a specific tile without
// paying for another render:
//
//	/tmp/toroid-render-XXXXXX/
//	    screenshot-01.png …   viewport tiles (or one frame per selector match)
//	    manifest.json         per-tile offsets, page size, console, image status
//	    dom.html              post-JS DOM
//	    console.log           console.error/warn, uncaught errors, rejections
const (
	DefaultBrowserWidth  = 1280
	DefaultBrowserHeight = 800
	// DefaultBrowserTiles bounds how many images one call may add to the
	// conversation. Media stays in the in-turn history, so every tile is re-sent
	// (and re-billed) on each later step of the same turn.
	DefaultBrowserTiles = 3
	// MaxBrowserTiles is the hard cap; beyond a handful of screens the model
	// should target a selector instead of scrolling the whole page.
	MaxBrowserTiles = 8
	// DefaultBrowserWaitMS lets fonts, CSS and the first paint settle.
	DefaultBrowserWaitMS = 300
	// browserRenderTimeout bounds one render including a first-use build.
	browserRenderTimeout = 60 * time.Second
	// renderDirPrefix marks our directories under the temp dir for sweeping.
	renderDirPrefix = "toroid-render-"
	// renderDirMaxAge is how long a render directory survives before the next
	// render call sweeps it. Renders are scratch: they are never referenced after
	// the turn that produced them.
	renderDirMaxAge = 2 * time.Hour
)

//go:embed browser_webkit.swift
var webkitRendererSource []byte

type BrowserArgs struct {
	URL string `json:"url" jsonschema:"description=Page to render: an http(s) URL, a file:// URL, or a workspace path such as dist/index.html,minLength=1"`
	// Selector captures only the matching elements, one image each. It is the
	// cheap way to look at one widget instead of three full viewports.
	Selector string `json:"selector,omitempty" jsonschema:"description=CSS selector; when set, each matching element is captured as its own image instead of scrolling the page"`
	Width    int    `json:"width,omitempty" jsonschema:"description=Viewport width in CSS pixels (default 1280),minimum=200,maximum=3840"`
	Height   int    `json:"height,omitempty" jsonschema:"description=Viewport height in CSS pixels (default 800),minimum=200,maximum=2160"`
	MaxTiles int    `json:"maxTiles,omitempty" jsonschema:"description=Maximum images to capture (default 3),minimum=1,maximum=8"`
	WaitMS   int    `json:"waitMs,omitempty" jsonschema:"description=Extra settle time in milliseconds before capture (default 300),minimum=0,maximum=10000"`
}

func (a BrowserArgs) Validate() error {
	if strings.TrimSpace(a.URL) == "" {
		return fmt.Errorf("url is required")
	}
	if a.Width < 0 || a.Height < 0 || a.MaxTiles < 0 || a.WaitMS < 0 {
		return fmt.Errorf("width, height, maxTiles and waitMs must be >= 0")
	}
	return nil
}

// Tile is one captured image and the page rectangle it shows.
type Tile struct {
	File   string `json:"file"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// PageImage records whether an <img> on the page actually loaded.
type PageImage struct {
	Src string `json:"src"`
	OK  bool   `json:"ok"`
}

// RenderManifest is the structured side of a render. The renderer binary writes
// it; the tool reads it back so the model's text summary and the on-disk facts
// cannot drift apart.
type RenderManifest struct {
	Title          string      `json:"title"`
	URL            string      `json:"url"`
	ScrollWidth    int         `json:"scrollWidth"`
	ScrollHeight   int         `json:"scrollHeight"`
	ViewportWidth  int         `json:"viewportWidth"`
	ViewportHeight int         `json:"viewportHeight"`
	Tiles          []Tile      `json:"tiles"`
	Console        []string    `json:"console"`
	Images         []PageImage `json:"images"`
	Errors         []string    `json:"errors"`
}

// renderRequest is the resolved input passed to a renderer implementation.
type renderRequest struct {
	URL      string
	OutDir   string
	Width    int
	Height   int
	MaxTiles int
	Selector string
	WaitMS   int
	Timeout  time.Duration
}

// browserRenderer renders one page into req.OutDir. It is a variable so tests
// can substitute a fake that writes a manifest without launching a browser.
var browserRenderer = renderPage

// NewBrowserTool renders HTML with a headless browser and returns the images.
func NewBrowserTool(a Agent, desc string) *ToolDef {
	h := llm.NewTool("browser", desc, func(ctx context.Context, args BrowserArgs) (llm.ToolResult, error) {
		return RunBrowser(ctx, a, args), nil
	})

	return &ToolDef{
		Name:        "browser",
		Description: desc,
		Handler:     h,
	}
}

// RunBrowser is the browser tool's body, exported so the kernel's auto-render
// hook can reuse it after write/edit produces an HTML file.
func RunBrowser(ctx context.Context, a Agent, args BrowserArgs) llm.ToolResult {
	if err := args.Validate(); err != nil {
		return llm.NewErrorResult("Error: " + err.Error())
	}

	target, _, err := resolveBrowserTarget(args.URL, a.WorkDir())
	if err != nil {
		return llm.NewErrorResult("Error: " + err.Error())
	}

	width, height := args.Width, args.Height
	if width == 0 {
		width = DefaultBrowserWidth
	}
	if height == 0 {
		height = DefaultBrowserHeight
	}
	tiles := args.MaxTiles
	if tiles == 0 {
		tiles = DefaultBrowserTiles
	}
	if tiles > MaxBrowserTiles {
		tiles = MaxBrowserTiles
	}
	wait := args.WaitMS
	if wait == 0 {
		wait = DefaultBrowserWaitMS
	}

	sweepRenderDirs()

	outDir, err := os.MkdirTemp("", renderDirPrefix)
	if err != nil {
		return llm.NewErrorResult("Error: cannot create render directory: " + err.Error())
	}

	req := renderRequest{
		URL:      target,
		OutDir:   outDir,
		Width:    width,
		Height:   height,
		MaxTiles: tiles,
		Selector: strings.TrimSpace(args.Selector),
		WaitMS:   wait,
		Timeout:  browserRenderTimeout,
	}
	if err := browserRenderer(ctx, req); err != nil {
		return llm.NewErrorResult("Error: render failed: " + err.Error())
	}

	manifest, err := readRenderManifest(outDir)
	if err != nil {
		return llm.NewErrorResult("Error: render produced no manifest: " + err.Error())
	}

	files, notes := loadBrowserImages(outDir, manifest)
	text := browserSummary(manifest, outDir, args.Selector, files, notes)
	return llm.ToolResult{
		Content: TruncateToolOutput(a, text),
		Files:   files,
	}
}

// resolveBrowserTarget turns the argument into something a browser can load. A
// workspace path must exist, so a typo fails here instead of rendering an empty
// error page that looks like a styling bug.
func resolveBrowserTarget(raw, workDir string) (target, sourceDir string, err error) {
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw, "", nil
	}
	if strings.HasPrefix(raw, "file://") {
		path := strings.TrimPrefix(raw, "file://")
		return raw, filepath.Dir(path), nil
	}
	path := ResolvePath(raw, workDir)
	info, statErr := os.Stat(path)
	if statErr != nil {
		return "", "", fmt.Errorf("cannot render %s: %w", raw, statErr)
	}
	if info.IsDir() {
		return "", "", fmt.Errorf("cannot render %s: it is a directory, pass an HTML file", raw)
	}
	return "file://" + path, filepath.Dir(path), nil
}

// loadBrowserImages reads the captured tiles, dropping any that exceed the media
// cap. notes carries one line per dropped image so the model knows a tile is
// missing rather than absent by choice.
func loadBrowserImages(outDir string, m *RenderManifest) ([]llm.FilePart, []string) {
	var files []llm.FilePart
	var notes []string
	for _, tile := range m.Tiles {
		path := filepath.Join(outDir, tile.File)
		info, err := os.Stat(path)
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s unavailable: %v", tile.File, err))
			continue
		}
		if info.Size() > MaxMediaBytes {
			notes = append(notes, fmt.Sprintf("%s is %d bytes, over the %d-byte inline cap", tile.File, info.Size(), MaxMediaBytes))
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			notes = append(notes, fmt.Sprintf("%s unreadable: %v", tile.File, err))
			continue
		}
		files = append(files, llm.FilePart{Filename: tile.File, MediaType: "image/png", Data: data})
	}
	return files, notes
}

// browserSummary is the text half of the result: what was captured, what went
// wrong on the page, and where the structured artifacts live. It stays short —
// the detail is on disk and the images carry the layout.
func browserSummary(m *RenderManifest, outDir, selector string, files []llm.FilePart, notes []string) string {
	var b strings.Builder
	mode := "viewport tiles"
	if selector != "" {
		mode = fmt.Sprintf("%d match(es) of %q", len(m.Tiles), selector)
	}
	title := m.Title
	if title == "" {
		title = "(untitled)"
	}
	fmt.Fprintf(&b, "Rendered %q (%s) into %s\n", title, mode, outDir)
	fmt.Fprintf(&b, "Page %dx%d, viewport %dx%d, %d image(s) returned.\n",
		m.ScrollWidth, m.ScrollHeight, m.ViewportWidth, m.ViewportHeight, len(files))

	if len(m.Tiles) > 0 {
		parts := make([]string, 0, len(m.Tiles))
		for i, t := range m.Tiles {
			parts = append(parts, fmt.Sprintf("%02d at %d,%d (%dx%d)", i+1, t.X, t.Y, t.Width, t.Height))
		}
		fmt.Fprintf(&b, "Tiles: %s\n", strings.Join(parts, "; "))
	}

	if len(m.Tiles) > 0 {
		captured := m.Tiles[len(m.Tiles)-1]
		if selector == "" && m.ScrollHeight > captured.Y+captured.Height {
			fmt.Fprintf(&b, "Page is taller than the captured area (%dpx of %dpx shown). Raise maxTiles or pass a selector to target a region.\n",
				captured.Y+captured.Height, m.ScrollHeight)
		}
	}

	broken := make([]string, 0, len(m.Images))
	for _, img := range m.Images {
		if !img.OK {
			broken = append(broken, shortenURL(img.Src))
		}
	}
	if len(broken) > 0 {
		fmt.Fprintf(&b, "Images that did not load: %s\n", strings.Join(broken, ", "))
	}

	if len(m.Console) > 0 {
		limit := len(m.Console)
		if limit > 8 {
			limit = 8
		}
		fmt.Fprintf(&b, "Console (%d):\n", len(m.Console))
		for _, line := range m.Console[:limit] {
			fmt.Fprintf(&b, "  %s\n", line)
		}
		if len(m.Console) > limit {
			fmt.Fprintf(&b, "  … %d more in console.log\n", len(m.Console)-limit)
		}
	}

	if len(m.Errors) > 0 {
		fmt.Fprintf(&b, "Renderer problems: %s\n", strings.Join(m.Errors, "; "))
	}
	for _, note := range notes {
		fmt.Fprintf(&b, "Note: %s\n", note)
	}

	fmt.Fprintf(&b, "Artifacts: manifest.json, dom.html, console.log in %s\n", outDir)
	return b.String()
}

// shortenURL keeps the useful tail of a file or asset URL in the summary.
func shortenURL(u string) string {
	if i := strings.LastIndex(u, "/"); i >= 0 && i+1 < len(u) {
		return u[i+1:]
	}
	return u
}

func readRenderManifest(dir string) (*RenderManifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, err
	}
	var m RenderManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// sweepRenderDirs deletes render directories left behind by earlier sessions.
// Renders are scratch by definition, so age is the only signal needed; failures
// are ignored because a stale directory must never fail a render.
func sweepRenderDirs() {
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-renderDirMaxAge)
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), renderDirPrefix) {
			continue
		}
		info, err := e.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(os.TempDir(), e.Name()))
	}
}

// renderPage dispatches to the platform renderer: WebKit on macOS (the engine
// behind Safari, without Safari's Remote Automation permission gate), headless
// Chrome elsewhere.
func renderPage(ctx context.Context, req renderRequest) error {
	switch runtime.GOOS {
	case "darwin":
		return renderWithWebKit(ctx, req)
	default:
		return renderWithChrome(ctx, req)
	}
}

// renderWithWebKit builds (once, cached) and runs the embedded WKWebView helper.
// The binary is keyed by a hash of the source, so editing the Swift file rebuilds
// it without a version number to remember.
func renderWithWebKit(ctx context.Context, req renderRequest) error {
	bin, err := webkitRendererBinary()
	if err != nil {
		return err
	}
	selector := req.Selector
	if selector == "" {
		selector = "-"
	}
	ctx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin,
		req.URL, req.OutDir,
		fmt.Sprint(req.Width), fmt.Sprint(req.Height),
		fmt.Sprint(req.MaxTiles), selector, fmt.Sprint(req.WaitMS),
	)
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("renderer timed out after %s", req.Timeout)
	}
	if err != nil {
		// The helper writes its manifest before exiting non-zero, so a page error
		// still yields artifacts; surface the reason but keep them.
		if _, statErr := os.Stat(filepath.Join(req.OutDir, "manifest.json")); statErr == nil {
			return nil
		}
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// webkitRendererBinary compiles the embedded Swift renderer into the user cache
// directory on first use and returns its path. The build takes a few seconds and
// happens once per source revision.
func webkitRendererBinary() (string, error) {
	if override := os.Getenv("TOROID_BROWSER_RENDERER"); override != "" {
		return override, nil
	}
	if _, err := exec.LookPath("swiftc"); err != nil {
		return "", fmt.Errorf("swiftc not found; the macOS renderer needs the Xcode command line tools (xcode-select --install)")
	}

	cacheRoot, err := os.UserCacheDir()
	if err != nil {
		cacheRoot = os.TempDir()
	}
	dir := filepath.Join(cacheRoot, "toroid", "render")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("cannot create renderer cache: %w", err)
	}

	digest := sha256.Sum256(webkitRendererSource)
	stamp := hex.EncodeToString(digest[:])[:12]
	bin := filepath.Join(dir, "webkit-"+stamp)
	if info, err := os.Stat(bin); err == nil && info.Mode()&0111 != 0 {
		return bin, nil
	}

	src := filepath.Join(dir, "webkit-"+stamp+".swift")
	if err := os.WriteFile(src, webkitRendererSource, 0644); err != nil {
		return "", fmt.Errorf("cannot write renderer source: %w", err)
	}
	tmp := bin + ".tmp"
	cmd := exec.Command("swiftc", "-O", src, "-o", tmp)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("cannot build the WebKit renderer: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if err := os.Rename(tmp, bin); err != nil {
		return "", fmt.Errorf("cannot install the WebKit renderer: %w", err)
	}
	return bin, nil
}

// renderWithChrome is the non-macOS path: headless Chrome captures one viewport
// and dumps the DOM. It cannot tile (that needs a CDP client, which would add a
// dependency), so pages beyond the first screen are reported as uncaptured.
func renderWithChrome(ctx context.Context, req renderRequest) error {
	bin, err := findChrome()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()

	screenshot := filepath.Join(req.OutDir, "screenshot-01.png")
	args := []string{
		"--headless=new", "--disable-gpu", "--hide-scrollbars",
		"--force-device-scale-factor=1",
		fmt.Sprintf("--window-size=%d,%d", req.Width, req.Height),
		fmt.Sprintf("--virtual-time-budget=%d", max(req.WaitMS, 100)),
		"--no-first-run", "--no-default-browser-check",
		"--user-data-dir=" + filepath.Join(req.OutDir, "chrome-profile"),
		"--screenshot=" + screenshot,
		"--dump-dom",
		req.URL,
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	out, err := cmd.Output()
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("renderer timed out after %s", req.Timeout)
	}
	if err != nil {
		return fmt.Errorf("headless chrome failed: %v", err)
	}

	_ = os.WriteFile(filepath.Join(req.OutDir, "dom.html"), out, 0644)

	manifest := RenderManifest{
		URL:            req.URL,
		ViewportWidth:  req.Width,
		ViewportHeight: req.Height,
		ScrollWidth:    req.Width,
		ScrollHeight:   req.Height,
	}
	if info, err := os.Stat(screenshot); err == nil && info.Size() > 0 {
		manifest.Tiles = []Tile{{File: "screenshot-01.png", Width: req.Width, Height: req.Height}}
	} else {
		manifest.Errors = append(manifest.Errors, "headless chrome produced no screenshot")
	}
	if req.Selector != "" || req.MaxTiles > 1 {
		manifest.Errors = append(manifest.Errors,
			"this platform renders one viewport only (install the macOS renderer for tiling and selector capture)")
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(req.OutDir, "manifest.json"), data, 0644)
}

// findChrome locates a Chromium-family binary for the non-macOS renderer.
func findChrome() (string, error) {
	if override := os.Getenv("TOROID_CHROME"); override != "" {
		return override, nil
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge"} {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("no headless browser found; install Chrome or Chromium, or set TOROID_CHROME")
}
