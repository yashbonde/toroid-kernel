package toroid

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/yashbonde/toroid-kernel/tools"
)

// mcpConfigFile is the on-disk shape of ~/.toroid/mcp.json: a list of remote
// MCP servers declared once so every host (CLI, WebUI) picks them up.
type mcpConfigFile struct {
	Servers []mcpConfigEntry `json:"servers"`
}

// mcpConfigEntry mirrors tools.MCPServerConfig with snake_case JSON tags so a
// user can hand-write the file.
type mcpConfigEntry struct {
	Name    string            `json:"name"`
	BaseURL string            `json:"base_url"`
	Headers map[string]string `json:"headers"`
}

// mcpConfigPath returns ~/.toroid/mcp.json (honors TOROID_HOME).
func mcpConfigPath() (string, error) {
	home, err := toroidHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "mcp.json"), nil
}

// loadMCPServers reads ~/.toroid/mcp.json and returns the declared remote MCP
// server configs. Header values are expanded with os.ExpandEnv so secrets can
// live in the environment; the URL is left untouched. A missing file is
// skipped silently, like skills discovery. Malformed JSON, or an entry with
// no base_url, fails kernel startup: it is a deterministic, fixable-once error.
func loadMCPServers() ([]tools.MCPServerConfig, error) {
	path, err := mcpConfigPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var file mcpConfigFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("mcp config %s: %w", path, err)
	}
	servers := make([]tools.MCPServerConfig, 0, len(file.Servers))
	for i, e := range file.Servers {
		if e.BaseURL == "" {
			return nil, fmt.Errorf("mcp config %s: server entry %d has empty base_url", path, i)
		}
		var headers map[string]string
		if len(e.Headers) > 0 {
			headers = make(map[string]string, len(e.Headers))
			for k, v := range e.Headers {
				headers[k] = os.ExpandEnv(v)
			}
		}
		servers = append(servers, tools.MCPServerConfig{
			Name:    e.Name,
			BaseURL: e.BaseURL,
			Headers: headers,
		})
	}
	return servers, nil
}

// mergeMCPServers appends the file-declared servers to the programmatic ones,
// skipping any whose identity (Name, falling back to BaseURL when Name is
// empty) is already present. Programmatic entries win. This keeps subagents —
// which re-run NewKernel with a copied config and re-read the file — from
// opening duplicate connections.
func mergeMCPServers(programmatic, fromFile []tools.MCPServerConfig) []tools.MCPServerConfig {
	key := func(c tools.MCPServerConfig) string {
		if c.Name != "" {
			return c.Name
		}
		return c.BaseURL
	}
	seen := make(map[string]bool, len(programmatic))
	for _, c := range programmatic {
		seen[key(c)] = true
	}
	merged := make([]tools.MCPServerConfig, len(programmatic), len(programmatic)+len(fromFile))
	copy(merged, programmatic)
	for _, c := range fromFile {
		if seen[key(c)] {
			continue
		}
		seen[key(c)] = true
		merged = append(merged, c)
	}
	return merged
}
