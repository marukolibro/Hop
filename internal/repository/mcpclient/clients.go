// Package mcpclient detects local AI agent MCP configuration files and
// updates only Hop's entry while preserving existing user settings and backups.
package mcpclient

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"hop/internal/model"
)

const (
	dirPerm    = 0o700
	filePerm   = 0o600
	backupExt  = ".hop.bak"
	serverName = "hop"
)

type clientFormat uint8

const (
	formatJSONMCPServers clientFormat = iota
	formatJSONVSCode
	formatJSONWindsurf
	formatTOMLCodex
)

type clientSpec struct {
	id         string
	name       string
	format     clientFormat
	detectDirs []string
	detectFile string
	configPath string
}

// Store detects and updates Hop's MCP registration in supported local AI clients.
type Store struct {
	homeDir   string
	configDir string
	goos      string
}

// NewStore returns a client config store rooted at homeDir and configDir.
func NewStore(homeDir string, configDir string, goos string) *Store {
	return &Store{
		homeDir:   homeDir,
		configDir: configDir,
		goos:      goos,
	}
}

func (s *Store) specs() []clientSpec {
	vscodeBase := filepath.Join(s.configDir, "Code")
	vscodeConfig := filepath.Join(vscodeBase, "User", "mcp.json")
	claudeFile := filepath.Join(s.homeDir, ".claude.json")
	claudeDir := filepath.Join(s.homeDir, ".claude")
	cursorDir := filepath.Join(s.homeDir, ".cursor")
	codexDir := filepath.Join(s.homeDir, ".codex")
	windsurfDir := filepath.Join(s.homeDir, ".codeium", "windsurf")
	return []clientSpec{
		{
			id:         "claude-code",
			name:       "Claude Code",
			format:     formatJSONMCPServers,
			detectDirs: []string{claudeDir},
			detectFile: claudeFile,
			configPath: claudeFile,
		},
		{
			id:         "cursor",
			name:       "Cursor",
			format:     formatJSONMCPServers,
			detectDirs: []string{cursorDir},
			configPath: filepath.Join(cursorDir, "mcp.json"),
		},
		{
			id:         "codex",
			name:       "Codex CLI",
			format:     formatTOMLCodex,
			detectDirs: []string{codexDir},
			configPath: filepath.Join(codexDir, "config.toml"),
		},
		{
			id:         "vscode",
			name:       "VS Code",
			format:     formatJSONVSCode,
			detectDirs: []string{vscodeBase},
			configPath: vscodeConfig,
		},
		{
			id:         "windsurf",
			name:       "Windsurf",
			format:     formatJSONWindsurf,
			detectDirs: []string{windsurfDir},
			configPath: filepath.Join(windsurfDir, "mcp_config.json"),
		},
	}
}

func (s *Store) findSpec(id string) (clientSpec, error) {
	for _, sp := range s.specs() {
		if sp.id == id {
			return sp, nil
		}
	}
	return clientSpec{}, fmt.Errorf("unsupported MCP client %q", id)
}

// Detect inspects supported local client directories and reports whether each
// client is missing, available, connected with matching credentials, or outdated.
func (s *Store) Detect(endpoint string, token string) []model.MCPClientInfo {
	specs := s.specs()
	out := make([]model.MCPClientInfo, 0, len(specs))
	for _, sp := range specs {
		out = append(out, model.MCPClientInfo{
			ID:         sp.id,
			Name:       sp.name,
			ConfigPath: sp.configPath,
			State:      detectClientState(sp, endpoint, token),
		})
	}
	return out
}

func detectClientState(sp clientSpec, endpoint string, token string) model.MCPClientState {
	raw, err := os.ReadFile(sp.configPath)
	if err == nil {
		urlVal, authVal, found := readHopEntry(sp.format, raw)
		if found {
			wantAuth := "Bearer " + token
			if urlVal == endpoint && authVal == wantAuth {
				return model.MCPClientConnected
			}
			return model.MCPClientOutdated
		}
		return model.MCPClientAvailable
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return model.MCPClientAvailable
	}
	if sp.detectFile != "" && pathExists(sp.detectFile) {
		return model.MCPClientAvailable
	}
	for _, dir := range sp.detectDirs {
		if pathExists(dir) {
			return model.MCPClientAvailable
		}
	}
	return model.MCPClientNotInstalled
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Install writes or updates Hop's MCP entry in clientID's config file,
// preserving unrelated keys, creating a .hop.bak backup when overwriting an
// existing file, and saving atomically with owner-only permissions.
func (s *Store) Install(clientID string, endpoint string, token string) (model.MCPClientInfo, error) {
	sp, err := s.findSpec(clientID)
	if err != nil {
		return model.MCPClientInfo{}, err
	}
	existing, readErr := os.ReadFile(sp.configPath)
	existed := readErr == nil
	if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
		return model.MCPClientInfo{}, fmt.Errorf("read %s config (path=%q): %w", sp.name, sp.configPath, readErr)
	}
	var next []byte
	switch sp.format {
	case formatTOMLCodex:
		next = mergeCodexTOML(string(existing), endpoint, token)
	default:
		next, err = mergeJSONConfig(sp.format, existing, endpoint, token)
		if err != nil {
			return model.MCPClientInfo{}, fmt.Errorf("merge %s config (path=%q): %w", sp.name, sp.configPath, err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(sp.configPath), dirPerm); err != nil {
		return model.MCPClientInfo{}, fmt.Errorf("create %s config dir (path=%q): %w", sp.name, filepath.Dir(sp.configPath), err)
	}
	if existed {
		if err := writeFileAtomic(sp.configPath+backupExt, existing); err != nil {
			return model.MCPClientInfo{}, fmt.Errorf("backup %s config (path=%q): %w", sp.name, sp.configPath+backupExt, err)
		}
	}
	if err := writeFileAtomic(sp.configPath, next); err != nil {
		return model.MCPClientInfo{}, fmt.Errorf("write %s config (path=%q): %w", sp.name, sp.configPath, err)
	}
	return model.MCPClientInfo{
		ID:         sp.id,
		Name:       sp.name,
		ConfigPath: sp.configPath,
		State:      model.MCPClientConnected,
	}, nil
}

func jsonRootKey(format clientFormat) string {
	if format == formatJSONVSCode {
		return "servers"
	}
	return "mcpServers"
}

func jsonURLKey(format clientFormat) string {
	if format == formatJSONWindsurf {
		return "serverUrl"
	}
	return "url"
}

func readHopEntry(format clientFormat, raw []byte) (urlVal string, authVal string, found bool) {
	if format == formatTOMLCodex {
		return readCodexHopEntry(string(raw))
	}
	var root map[string]jsontext.Value
	if err := json.Unmarshal(raw, &root); err != nil {
		return "", "", false
	}
	sectionRaw, ok := root[jsonRootKey(format)]
	if !ok {
		return "", "", false
	}
	var servers map[string]jsontext.Value
	if err := json.Unmarshal(sectionRaw, &servers); err != nil {
		return "", "", false
	}
	entryRaw, ok := servers[serverName]
	if !ok {
		return "", "", false
	}
	var entry struct {
		URL       string            `json:"url"`
		ServerURL string            `json:"serverUrl"`
		Headers   map[string]string `json:"headers"`
	}
	if err := json.Unmarshal(entryRaw, &entry); err != nil {
		return "", "", true
	}
	u := entry.URL
	if format == formatJSONWindsurf && entry.ServerURL != "" {
		u = entry.ServerURL
	}
	return u, entry.Headers["Authorization"], true
}

func mergeJSONConfig(format clientFormat, existing []byte, endpoint string, token string) ([]byte, error) {
	root := make(map[string]jsontext.Value)
	if len(strings.TrimSpace(string(existing))) > 0 {
		if err := json.Unmarshal(existing, &root); err != nil {
			return nil, fmt.Errorf("parse existing JSON: %w", err)
		}
	}
	rootKey := jsonRootKey(format)
	servers := make(map[string]jsontext.Value)
	if sectionRaw, ok := root[rootKey]; ok && len(strings.TrimSpace(string(sectionRaw))) > 0 {
		if err := json.Unmarshal(sectionRaw, &servers); err != nil {
			return nil, fmt.Errorf("parse %q object: %w", rootKey, err)
		}
	}
	entry := map[string]any{
		jsonURLKey(format): endpoint,
		"headers": map[string]string{
			"Authorization": "Bearer " + token,
		},
	}
	if format != formatJSONWindsurf {
		entry["type"] = "http"
	}
	entryBytes, err := json.Marshal(entry)
	if err != nil {
		return nil, err
	}
	servers[serverName] = jsontext.Value(entryBytes)
	serversBytes, err := json.Marshal(servers)
	if err != nil {
		return nil, err
	}
	root[rootKey] = jsontext.Value(serversBytes)
	formatted, err := json.Marshal(root, jsontext.WithIndent("  "))
	if err != nil {
		return nil, err
	}
	return append(formatted, '\n'), nil
}

func readCodexHopEntry(content string) (urlVal string, authVal string, found bool) {
	inHop := false
	inHopHeaders := false
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			header := strings.TrimSpace(line[1 : len(line)-1])
			inHop = header == "mcp_servers.hop"
			inHopHeaders = header == "mcp_servers.hop.http_headers"
			if inHop || inHopHeaders {
				found = true
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if inHop {
			key, val, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			k := strings.TrimSpace(key)
			v := strings.TrimSpace(val)
			switch k {
			case "url":
				urlVal = unquoteTOMLString(v)
			case "http_headers":
				if extracted := extractInlineTOMLHeader(v, "Authorization"); extracted != "" {
					authVal = extracted
				}
			}
		} else if inHopHeaders {
			key, val, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			if strings.Trim(strings.TrimSpace(key), `"'`) == "Authorization" {
				authVal = unquoteTOMLString(strings.TrimSpace(val))
			}
		}
	}
	return urlVal, authVal, found
}

func extractInlineTOMLHeader(inline string, headerName string) string {
	trimmed := strings.TrimSpace(inline)
	if !strings.HasPrefix(trimmed, "{") || !strings.HasSuffix(trimmed, "}") {
		return ""
	}
	body := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
	for _, part := range strings.Split(body, ",") {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		if strings.Trim(strings.TrimSpace(k), `"'`) == headerName {
			return unquoteTOMLString(strings.TrimSpace(v))
		}
	}
	return ""
}

func unquoteTOMLString(raw string) string {
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		return raw[1 : len(raw)-1]
	}
	if len(raw) >= 2 && raw[0] == '\'' && raw[len(raw)-1] == '\'' {
		return raw[1 : len(raw)-1]
	}
	return raw
}

func codexHopBlock(endpoint string, token string) string {
	return fmt.Sprintf("[mcp_servers.hop]\nurl = %q\nhttp_headers = { Authorization = %q }\n", endpoint, "Bearer "+token)
}

func mergeCodexTOML(existing string, endpoint string, token string) []byte {
	block := codexHopBlock(endpoint, token)
	if strings.TrimSpace(existing) == "" {
		return []byte(block)
	}
	lines := strings.Split(existing, "\n")
	var kept []string
	skipping := false
	replaced := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			header := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			if header == "mcp_servers.hop" || strings.HasPrefix(header, "mcp_servers.hop.") {
				if !replaced {
					kept = append(kept, strings.TrimRight(block, "\n"))
					replaced = true
				}
				skipping = true
				continue
			}
			skipping = false
		}
		if skipping {
			continue
		}
		kept = append(kept, line)
	}
	out := strings.Join(kept, "\n")
	if !replaced {
		if !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		if strings.TrimSpace(out) != "" {
			out += "\n"
		}
		out += block
	} else if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return []byte(out)
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Chmod(filePerm); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return err
	}
	return nil
}
