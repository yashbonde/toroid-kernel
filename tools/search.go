package tools

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/yashbonde/toroid-kernel/llm"
)

const (
	// DefaultSearchMaxResults bounds how many matching lines one search
	// returns, so a broad pattern across a large tree cannot flood context.
	DefaultSearchMaxResults = 200
	// searchMaxLineLength mirrors read's per-line cap: one pathological line
	// (minified JS, a long CSV row) must not dominate the result.
	searchMaxLineLength = 2000
)

type SearchArgs struct {
	Pattern    string `json:"pattern" jsonschema:"description=Regular expression to search for,minLength=1"`
	Path       string `json:"path,omitempty" jsonschema:"description=File or directory to search, relative to the working directory (default the working directory)"`
	Include    string `json:"include,omitempty" jsonschema:"description=Only search files whose base name matches this glob, e.g. *.go"`
	IgnoreCase bool   `json:"ignoreCase,omitempty" jsonschema:"description=Match case-insensitively"`
	Names      bool   `json:"names,omitempty" jsonschema:"description=Match the pattern against file paths and list the matching files, instead of searching file contents"`
	MaxResults int    `json:"maxResults,omitempty" jsonschema:"description=Maximum matching lines to return (default 200),minimum=1,maximum=2000"`
}

// NewSearchTool builds a ripgrep-style search over the workspace: a regexp
// match against the lines of every text file under a path, printed as
// path:line: text. With names set it matches file paths instead and lists the
// files, which covers find and ls. In a git work tree the files searched are
// the ones git tracks or would track, so ignored trees such as node_modules or
// build output are left out. It exists so the common grep/rg/find traffic runs through a
// dedicated tool with a bounded, structured result instead of `bash`.
func NewSearchTool(a Agent, desc string) *ToolDef {
	h := llm.NewTool("search", desc, func(ctx context.Context, args SearchArgs) (llm.ToolResult, error) {
		if args.Pattern == "" {
			return llm.NewErrorResult("Error: pattern is required"), nil
		}
		expr := args.Pattern
		if args.IgnoreCase {
			expr = "(?i)" + expr
		}
		re, err := regexp.Compile(expr)
		if err != nil {
			return llm.NewErrorResult(fmt.Sprintf("Error: invalid pattern: %v", err)), nil
		}

		root := a.WorkDir()
		if args.Path != "" {
			root = ResolvePath(args.Path, a.WorkDir())
		}
		info, err := os.Stat(root)
		if err != nil {
			return llm.NewErrorResult(fmt.Sprintf("Error: %v", err)), nil
		}

		maxResults := args.MaxResults
		if maxResults <= 0 {
			maxResults = DefaultSearchMaxResults
		}

		var matches []string
		capped := false
		searchFile := func(path string) {
			f, err := os.Open(path)
			if err != nil {
				return
			}
			defer f.Close()
			if bin, _ := isBinaryFile(f); bin {
				return
			}
			f.Seek(0, 0)
			scanner := bufio.NewScanner(f)
			scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
			line := 0
			for scanner.Scan() {
				line++
				text := scanner.Text()
				if !re.MatchString(text) {
					continue
				}
				if len(text) > searchMaxLineLength {
					text = text[:searchMaxLineLength] + "... (line truncated)"
				}
				matches = append(matches, fmt.Sprintf("%s:%d: %s", displayPath(a.WorkDir(), path), line, text))
				if len(matches) >= maxResults {
					capped = true
					return
				}
			}
		}

		if info.IsDir() {
			for _, path := range searchCandidates(ctx, root) {
				if ctx.Err() != nil {
					break
				}
				if args.Include != "" {
					if ok, _ := filepath.Match(args.Include, filepath.Base(path)); !ok {
						continue
					}
				}
				if args.Names {
					if rel := displayPath(a.WorkDir(), path); re.MatchString(rel) {
						matches = append(matches, rel)
						capped = len(matches) >= maxResults
					}
				} else {
					searchFile(path)
				}
				if capped {
					break
				}
			}
		} else if args.Names {
			if rel := displayPath(a.WorkDir(), root); re.MatchString(rel) {
				matches = append(matches, rel)
			}
		} else {
			searchFile(root)
		}

		scope := displayPath(a.WorkDir(), root)
		if len(matches) == 0 {
			return llm.NewTextResult(fmt.Sprintf("No matches for %q in %s", args.Pattern, scope)), nil
		}
		noun := "match(es)"
		if args.Names {
			noun = "file(s)"
		}
		header := fmt.Sprintf("%d %s for %q in %s:", len(matches), noun, args.Pattern, scope)
		if capped {
			header = fmt.Sprintf("%d+ %s for %q in %s (capped at %d):", len(matches), noun, args.Pattern, scope, maxResults)
		}
		return llm.NewTextResult(TruncateToolOutput(a, header+"\n"+strings.Join(matches, "\n"))), nil
	})

	return &ToolDef{
		Name:        "search",
		Description: desc,
		Handler:     h,
	}
}

// displayPath renders path relative to the working directory when it lives
// inside it, and as-is otherwise, so matches read like `tools/read.go:12: …`.
func displayPath(workDir, path string) string {
	if rel, err := filepath.Rel(workDir, path); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return path
}

// searchCandidates lists the files under root that a search should look at, as
// absolute paths in a stable order. Inside a git work tree it asks git for the
// tracked and untracked-but-not-ignored files, so .gitignore is honoured
// without reimplementing its rules. Anywhere else, or when git is missing, it
// walks the tree and skips only .git. It also walks when git lists nothing,
// which is the case when root itself is ignored.
func searchCandidates(ctx context.Context, root string) []string {
	cmd := exec.CommandContext(ctx, "git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if out, err := cmd.Output(); err == nil {
		var files []string
		seen := map[string]bool{}
		for _, rel := range strings.Split(string(out), "\x00") {
			if rel == "" || seen[rel] {
				continue
			}
			seen[rel] = true
			path := filepath.Join(root, filepath.FromSlash(rel))
			// A tracked file deleted from the work tree is still listed.
			if info, err := os.Stat(path); err != nil || info.IsDir() {
				continue
			}
			files = append(files, path)
		}
		// An empty list means root is itself ignored (a search aimed at
		// node_modules, say); fall through and walk it as asked.
		if len(files) > 0 {
			sort.Strings(files)
			return files
		}
	}

	var files []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		files = append(files, path)
		return nil
	})
	return files
}
