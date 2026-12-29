package toroid

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yashbonde/toroid-kernel/tools"
)

// writeMCPConfig writes a raw mcp.json into dir's toroid home.
func writeMCPConfig(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "mcp.json"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
}

// TestLoadMCPServersMissingFile: a missing ~/.toroid/mcp.json is a silent skip,
// like skills discovery.
func TestLoadMCPServersMissingFile(t *testing.T) {
	t.Setenv("TOROID_HOME", t.TempDir())
	servers, err := loadMCPServers()
	if err != nil {
		t.Fatalf("loadMCPServers: %v", err)
	}
	if servers != nil {
		t.Fatalf("loadMCPServers = %v, want nil", servers)
	}
}

// TestLoadMCPServersValid: a well-formed file parses into MCPServerConfig.
func TestLoadMCPServersValid(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TOROID_HOME", dir)
	writeMCPConfig(t, dir, `{"servers":[{"name":"cadence","base_url":"https://example.com/mcp"}]}`)

	servers, err := loadMCPServers()
	if err != nil {
		t.Fatalf("loadMCPServers: %v", err)
	}
	want := []tools.MCPServerConfig{{Name: "cadence", BaseURL: "https://example.com/mcp"}}
	if !reflect.DeepEqual(servers, want) {
		t.Fatalf("loadMCPServers = %+v, want %+v", servers, want)
	}
}

// TestLoadMCPServersHeaderExpansion: ${VAR} in a header value is expanded; the
// URL is left untouched.
func TestLoadMCPServersHeaderExpansion(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TOROID_HOME", dir)
	t.Setenv("MY_TOKEN", "sekrit")
	writeMCPConfig(t, dir, `{"servers":[{"name":"cadence","base_url":"https://example.com/${NOT_URL}","headers":{"Authorization":"Bearer ${MY_TOKEN}"}}]}`)

	servers, err := loadMCPServers()
	if err != nil {
		t.Fatalf("loadMCPServers: %v", err)
	}
	if got := servers[0].Headers["Authorization"]; got != "Bearer sekrit" {
		t.Fatalf("Authorization = %q, want %q", got, "Bearer sekrit")
	}
	if want := "https://example.com/${NOT_URL}"; servers[0].BaseURL != want {
		t.Fatalf("BaseURL = %q, want %q (URL must not be expanded)", servers[0].BaseURL, want)
	}
}

// TestLoadMCPServersMalformed: bad JSON is a hard error naming the path.
func TestLoadMCPServersMalformed(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TOROID_HOME", dir)
	writeMCPConfig(t, dir, `{"servers":[}`)

	_, err := loadMCPServers()
	if err == nil {
		t.Fatal("loadMCPServers: want error, got nil")
	}
	if want := filepath.Join(dir, "mcp.json"); !strings.Contains(err.Error(), want) {
		t.Fatalf("error %q does not name the path %q", err, want)
	}
}

// TestLoadMCPServersEmptyBaseURL: an entry without a base_url errors, naming
// its index.
func TestLoadMCPServersEmptyBaseURL(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TOROID_HOME", dir)
	writeMCPConfig(t, dir, `{"servers":[{"name":"ok","base_url":"https://example.com"},{"name":"bad"}]}`)

	_, err := loadMCPServers()
	if err == nil {
		t.Fatal("loadMCPServers: want error, got nil")
	}
	if !strings.Contains(err.Error(), "1") || !strings.Contains(err.Error(), "base_url") {
		t.Fatalf("error %q does not name index 1 / base_url", err)
	}
}

// TestMergeMCPServers: programmatic entries win; a duplicate BaseURL (when
// Name is empty) is not added twice.
func TestMergeMCPServers(t *testing.T) {
	programmatic := []tools.MCPServerConfig{
		{Name: "code", BaseURL: "https://code.example/mcp"},
		{BaseURL: "https://anon.example/mcp"},
	}
	fromFile := []tools.MCPServerConfig{
		{Name: "code", BaseURL: "https://elsewhere.example/mcp"}, // same Name: skipped
		{Name: "anon", BaseURL: "https://anon.example/mcp"},      // different key: kept
		{BaseURL: "https://anon.example/mcp"},                    // same BaseURL: skipped
		{BaseURL: "https://file.example/mcp"},                    // new: kept
	}
	got := mergeMCPServers(programmatic, fromFile)
	want := []tools.MCPServerConfig{
		programmatic[0], programmatic[1], fromFile[1], fromFile[3],
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mergeMCPServers = %+v, want %+v", got, want)
	}
}
