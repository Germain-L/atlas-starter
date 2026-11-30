package atlas

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const portableMarker = "atlas: v2\nprofile: portable\n"

//go:embed starter/AGENTS.md starter/templates/project.md starter/templates/effort.md
var starterFiles embed.FS

// InitVault publishes a complete portable vault without replacing its destination.
func InitVault(folder string) (string, error) {
	if folder == "" {
		return "", errors.New("vault folder cannot be empty")
	}
	folder, err := expandHomePath(folder)
	if err != nil {
		return "", err
	}
	path, err := filepath.Abs(folder)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		if err != nil {
			return "", err
		}
		return "", &os.PathError{Op: "create vault folder (must be new)", Path: path, Err: os.ErrExist}
	}
	stage, err := os.MkdirTemp(filepath.Dir(path), ".atlas-init-*")
	if err != nil {
		return "", err
	}
	if err := populateVault(stage); err != nil {
		_ = os.RemoveAll(stage)
		return "", err
	}
	if err := publishVault(stage, path); err != nil {
		_ = os.RemoveAll(stage)
		return "", fmt.Errorf("create vault folder (must be new): %s: %w", path, err)
	}
	return path, nil
}

func populateVault(path string) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, dir := range []string{"projects", "library", "templates"} {
		if err := root.Mkdir(dir, 0o755); err != nil {
			return err
		}
	}
	for _, name := range []string{"AGENTS.md", "templates/project.md", "templates/effort.md"} {
		content, err := starterFiles.ReadFile("starter/" + name)
		if err != nil {
			return err
		}
		if err := writeNewFile(root, name, content); err != nil {
			return err
		}
	}
	return writeNewFile(root, MarkerFile, []byte(portableMarker))
}

func writeNewFile(root *os.Root, name string, content []byte) error {
	f, err := root.OpenFile(filepath.FromSlash(name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(content)
	return errors.Join(writeErr, f.Close())
}
