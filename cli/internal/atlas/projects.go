package atlas

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// projectDirectories enumerates the two supported project locations without
// treating the archive container or a project's content folders as projects.
func projectDirectories(root string) ([]string, error) {
	projects := filepath.Join(root, "projects")
	var dirs []string
	for _, base := range []string{projects, filepath.Join(projects, "archive")} {
		entries, err := os.ReadDir(base)
		if os.IsNotExist(err) && base != projects {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read projects directory %s: %w", base, err)
		}
		for _, entry := range entries {
			if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || (base == projects && entry.Name() == "archive") {
				continue
			}
			dirs = append(dirs, filepath.Join(base, entry.Name()))
		}
	}
	return dirs, nil
}

// projectCardPath requires exactly one top-level note declaring type: project.
// IDs and directory locations remain stable when a card's filename changes.
func projectCardPath(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var cards []string
	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		var meta struct {
			Type string `yaml:"type"`
		}
		if _, err := ParseNoteFrontmatter(path, &meta); err != nil {
			return "", err
		}
		if meta.Type == "project" {
			cards = append(cards, path)
		}
	}
	if len(cards) != 1 {
		return "", fmt.Errorf("%s: expected exactly one project card (type: project), found %d", dir, len(cards))
	}
	return cards[0], nil
}
