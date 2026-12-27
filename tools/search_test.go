package tools

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type searchTestAgent struct{ dir string }

func (a searchTestAgent) WorkDir() string                                     { return a.dir }
func (a searchTestAgent) SessionID() string                                   { return "searchtest" }
func (a searchTestAgent) Fire(context.Context, string, any) error             { return nil }
func (a searchTestAgent) RunSubagent(context.Context, string) (string, error) { return "", nil }
func (a searchTestAgent) BackgroundEnabled() bool                             { return false }

func TestSearchFindsMatchesWithPathAndLine(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a\n\nfunc Grep() {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("nothing here\n"), 0644); err != nil {
		t.Fatal(err)
	}

	tool := NewSearchTool(searchTestAgent{dir}, "test")
	res, err := tool.Handler.Run(context.Background(), `{"pattern":"Grep"}`)
	if err != nil || res.IsError {
		t.Fatalf("search failed: res=%+v err=%v", res, err)
	}
	if !strings.Contains(res.Content, "a.go:3: func Grep()") {
		t.Fatalf("result missing expected match: %q", res.Content)
	}
	if strings.Contains(res.Content, "b.txt") {
		t.Fatalf("result includes a non-matching file: %q", res.Content)
	}
}

func TestSearchIncludeGlobAndIgnoreCase(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("Hello World\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte("hello world\n"), 0644); err != nil {
		t.Fatal(err)
	}

	tool := NewSearchTool(searchTestAgent{dir}, "test")
	res, err := tool.Handler.Run(context.Background(), `{"pattern":"hello","include":"*.go","ignoreCase":true}`)
	if err != nil || res.IsError {
		t.Fatalf("search failed: res=%+v err=%v", res, err)
	}
	if !strings.Contains(res.Content, "a.go:1: Hello World") || strings.Contains(res.Content, "a.md") {
		t.Fatalf("include/ignoreCase not applied: %q", res.Content)
	}
}

func TestSearchReportsNoMatchesAndCaps(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	for i := 0; i < 10; i++ {
		b.WriteString("hit\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "many.txt"), []byte(b.String()), 0644); err != nil {
		t.Fatal(err)
	}

	tool := NewSearchTool(searchTestAgent{dir}, "test")
	res, _ := tool.Handler.Run(context.Background(), `{"pattern":"hit","maxResults":3}`)
	if !strings.Contains(res.Content, "capped at 3") {
		t.Fatalf("expected a capped result: %q", res.Content)
	}

	res, _ = tool.Handler.Run(context.Background(), `{"pattern":"zzz-nope"}`)
	if !strings.Contains(res.Content, "No matches") {
		t.Fatalf("expected no matches: %q", res.Content)
	}
}

func TestSearchRejectsBadPattern(t *testing.T) {
	dir := t.TempDir()
	tool := NewSearchTool(searchTestAgent{dir}, "test")
	res, err := tool.Handler.Run(context.Background(), `{"pattern":"("}`)
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError {
		t.Fatalf("expected an error result for an invalid pattern, got %+v", res)
	}
}

func TestSearchNamesListsFilesByPath(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.go", "sub/b_test.go", "sub/c.md"} {
		// The content matches the pattern too; names mode must not report it.
		if err := os.WriteFile(filepath.Join(dir, name), []byte("_test\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	tool := NewSearchTool(searchTestAgent{dir}, "test")
	res, err := tool.Handler.Run(context.Background(), `{"pattern":"_test\\.go$","names":true}`)
	if err != nil || res.IsError {
		t.Fatalf("search failed: res=%+v err=%v", res, err)
	}
	want := filepath.Join("sub", "b_test.go")
	if !strings.Contains(res.Content, "1 file(s)") || !strings.Contains(res.Content, want) {
		t.Fatalf("names mode did not list %s alone: %q", want, res.Content)
	}
	if strings.Contains(res.Content, "a.go") || strings.Contains(res.Content, ":1:") {
		t.Fatalf("names mode reported a content match: %q", res.Content)
	}
}

func TestSearchSkipsGitIgnoredFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	if err := os.MkdirAll(filepath.Join(dir, "node_modules"), 0755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		".gitignore":          "node_modules/\n",
		"kept.go":             "needle\n",
		"node_modules/dep.js": "needle\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}

	tool := NewSearchTool(searchTestAgent{dir}, "test")
	res, err := tool.Handler.Run(context.Background(), `{"pattern":"needle"}`)
	if err != nil || res.IsError {
		t.Fatalf("search failed: res=%+v err=%v", res, err)
	}
	if !strings.Contains(res.Content, "kept.go:1: needle") {
		t.Fatalf("untracked, unignored file was not searched: %q", res.Content)
	}
	if strings.Contains(res.Content, "node_modules") {
		t.Fatalf("ignored file was searched: %q", res.Content)
	}

	// Aiming the search at the ignored directory still searches it.
	res, err = tool.Handler.Run(context.Background(), `{"pattern":"needle","path":"node_modules"}`)
	if err != nil || res.IsError {
		t.Fatalf("search failed: res=%+v err=%v", res, err)
	}
	if !strings.Contains(res.Content, "dep.js:1: needle") {
		t.Fatalf("explicit path into an ignored directory found nothing: %q", res.Content)
	}
}
