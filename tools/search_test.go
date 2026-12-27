package tools

import (
	"context"
	"os"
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
