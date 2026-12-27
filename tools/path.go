package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MaxToolOutputChars is the shared hard cap for tool result text returned to
// the model. Unbounded grep/MCP dumps otherwise re-enter the next prompt at
// full size. ~12k chars ≈ 3k tokens; the full result remains available on
// disk for targeted follow-up reads without burdening every later LLM step.
const MaxToolOutputChars = 12_000

// HumanBytes renders n bytes in the same units the Makefile's `cli` target
// prints: raw bytes below 1 KiB, whole KiB below 1 MiB, and one-decimal MiB at
// or above. It keeps truncation notes short instead of printing raw counts.
func HumanBytes(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%d.%dMiB", n/(1<<20), (n%(1<<20))/(1<<20/10))
	case n >= 1<<10:
		return fmt.Sprintf("%dKiB", n/(1<<10))
	default:
		return fmt.Sprintf("%dB", n)
	}
}

// TruncateToolOutput clips s to MaxToolOutputChars. When it truncates, the
// FULL output is saved under ~/.toroid/sessions/<session>/tool-output/ and the
// note carries the path — so the model (or a subagent) can read or grep the
// complete result instead of losing it. a scopes the file to the session; a
// nil agent falls back to a "shared" session directory.
func TruncateToolOutput(a Agent, s string) string {
	if len(s) <= MaxToolOutputChars {
		return s
	}
	session := "shared"
	if a != nil {
		if id := a.SessionID(); id != "" {
			session = id
		}
	}
	note := fmt.Sprintf("\n… [truncated %s of %s]", HumanBytes(len(s)-MaxToolOutputChars), HumanBytes(len(s)))
	if home, err := os.UserHomeDir(); err == nil {
		dir := filepath.Join(home, ".toroid", "sessions", session, "tool-output")
		if os.MkdirAll(dir, 0755) == nil {
			path := filepath.Join(dir, fmt.Sprintf("%d.txt", time.Now().UnixNano()))
			if os.WriteFile(path, []byte(s), 0644) == nil {
				note = fmt.Sprintf("\n… [truncated %s of %s — full output: %s]", HumanBytes(len(s)-MaxToolOutputChars), HumanBytes(len(s)), path)
			}
		}
	}
	return s[:MaxToolOutputChars] + note
}

// ResolvePath expands a leading "~/" to the user's home directory and makes
// relative paths absolute against workDir. The result is always cleaned. It is
// the single path-resolution helper shared by the read tool and the kernel's
// inline-image parser.
func ResolvePath(p, workDir string) string {
	switch {
	case strings.HasPrefix(p, "~/"):
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[2:])
		}
	case !filepath.IsAbs(p):
		p = filepath.Join(workDir, p)
	}
	return filepath.Clean(p)
}

// MediaType returns the IANA media type for a path when it is a model-supported
// image or PDF, with ok=false for anything else. Both the read tool (to decide
// whether a binary file can be returned as a media attachment) and the kernel's
// inline-image parser (to decide whether an "![](…)" ref becomes a file part)
// gate on this.
func MediaType(path string) (mediaType string, ok bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png", true
	case ".jpg", ".jpeg":
		return "image/jpeg", true
	case ".gif":
		return "image/gif", true
	case ".webp":
		return "image/webp", true
	case ".pdf":
		return "application/pdf", true
	}
	return "", false
}
