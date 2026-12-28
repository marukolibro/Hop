// Package mcpauth stores the bearer token for Hop's local MCP server with
// owner-only file permissions.
package mcpauth

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	tokenFile = "mcp-token"
	dirPerm   = 0o700
	filePerm  = 0o600
)

// Store keeps the MCP bearer token in one file under the app directory.
type Store struct {
	path string
}

// NewStore returns a store keeping the MCP bearer token in appDir.
func NewStore(appDir string) *Store {
	return &Store{path: filepath.Join(appDir, tokenFile)}
}

// Load returns the stored token, and false when no token file exists yet.
// An existing file whose trimmed content is empty is an error.
func (s *Store) Load() (string, bool, error) {
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read MCP token (path=%q): %w", s.path, err)
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return "", false, fmt.Errorf("stored MCP token is empty (path=%q)", s.path)
	}
	return token, true, nil
}

// Save writes token atomically with owner-only permissions.
func (s *Store) Save(token string) error {
	trimmed := strings.TrimSpace(token)
	if trimmed == "" {
		return errors.New("MCP token cannot be empty")
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return fmt.Errorf("create app dir for MCP token (path=%q): %w", dir, err)
	}
	temp, err := os.CreateTemp(dir, tokenFile+".*")
	if err != nil {
		return fmt.Errorf("create temp MCP token file (dir=%q): %w", dir, err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(filePerm); err != nil {
		temp.Close()
		return fmt.Errorf("protect MCP token file (path=%q): %w", tempPath, err)
	}
	if _, err := temp.WriteString(trimmed); err != nil {
		temp.Close()
		return fmt.Errorf("write MCP token file (path=%q): %w", tempPath, err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync MCP token file (path=%q): %w", tempPath, err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close MCP token file (path=%q): %w", tempPath, err)
	}
	if err := os.Rename(tempPath, s.path); err != nil {
		return fmt.Errorf("replace MCP token file (from=%q to=%q): %w", tempPath, s.path, err)
	}
	return nil
}
