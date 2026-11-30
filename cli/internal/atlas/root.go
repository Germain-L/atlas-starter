package atlas

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

const MarkerFile = ".atlas"

// PortableProfile reads the opt-in profile used by new vaults. A marker with
// no profile keeps the legacy integration defaults.
func PortableProfile(root string) (bool, error) {
	raw, err := os.ReadFile(filepath.Join(root, MarkerFile))
	if err != nil {
		return false, err
	}
	var marker struct {
		Profile yaml.Node `yaml:"profile"`
	}
	if err := decodeSingleYAML(bytes.NewReader(raw), &marker); err != nil && err != io.EOF {
		return false, fmt.Errorf("invalid %s marker: %w", MarkerFile, err)
	}
	if marker.Profile.Kind == 0 {
		return false, nil
	}
	if marker.Profile.Tag != "!!str" || marker.Profile.Value != "portable" {
		return false, fmt.Errorf("invalid %s profile %q (expected portable)", MarkerFile, marker.Profile.Value)
	}
	return true, nil
}

func workspacePath(root, path string, portable bool) string {
	if portable && path != "" && !filepath.IsAbs(path) {
		return filepath.Join(root, path)
	}
	return path
}

// ResolveRoot locates the Atlas vault root using:
// 1. explicit override (if non-empty)
// 2. ATLAS_ROOT environment variable
// 3. upward directory walk from cwd looking for .atlas
// 4. ~/atlas fallback
func ResolveRoot(override string) (string, error) {
	if override != "" {
		return verifyRoot(override)
	}
	if env := os.Getenv("ATLAS_ROOT"); env != "" {
		return verifyRoot(env)
	}
	if cwd, err := os.Getwd(); err == nil {
		if found, ok := walkUpForMarker(cwd); ok {
			return found, nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home directory: %w", err)
	}
	fallback := filepath.Join(home, "atlas")
	return verifyRoot(fallback)
}

func walkUpForMarker(dir string) (string, bool) {
	for {
		if isFile(filepath.Join(dir, MarkerFile)) {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

func verifyRoot(candidate string) (string, error) {
	abs, err := filepath.Abs(expandHome(candidate))
	if err != nil {
		return "", err
	}
	if !isFile(filepath.Join(abs, MarkerFile)) {
		return "", errors.New("not an Atlas vault (missing .atlas marker): " + abs)
	}
	return abs, nil
}

func expandHome(p string) string {
	if expanded, err := expandHomePath(p); err == nil {
		return expanded
	}
	return p
}

func expandHomePath(p string) (string, error) {
	if p != "~" && (len(p) < 2 || p[0] != '~' || !os.IsPathSeparator(p[1])) {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home directory: %w", err)
	}
	if p == "~" {
		return home, nil
	}
	return filepath.Join(home, p[2:]), nil
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
