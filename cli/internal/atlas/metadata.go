package atlas

import (
	"path/filepath"
	"strings"
	"unicode"
)

// checkMetadata covers ordinary notes as well as project/effort schema records.
func checkMetadata(root, path string) []CheckIssue {
	rel, _ := filepath.Rel(root, path)
	rel = filepath.ToSlash(rel)
	var issues []CheckIssue
	issue := func(message string) {
		issues = append(issues, CheckIssue{File: rel, Line: 1, Rule: "note-metadata", Message: message})
	}
	var meta struct {
		Title           string   `yaml:"title"`
		Type            string   `yaml:"type"`
		ContentType     string   `yaml:"content_type"`
		Project         string   `yaml:"project"`
		Tags            []string `yaml:"tags"`
		SourcePaths     []string `yaml:"source_paths"`
		Confidentiality string   `yaml:"confidentiality"`
	}
	body, err := ParseNoteFrontmatter(path, &meta)
	if err != nil {
		issue(err.Error())
		return issues
	}
	for _, target := range meta.SourcePaths {
		if msg := checkTarget(root, path, target); msg != "" {
			issues = append(issues, CheckIssue{File: rel, Line: 1, Rule: "source-path", Message: "source_paths: " + msg})
		}
	}
	if strings.Contains(strings.ToLower(meta.Confidentiality), "codex-only") {
		for _, line := range strings.Split(body, "\n") {
			// Check the explicit provider declaration, not quotations or historical discussion.
			if strings.HasPrefix(line, "- **Provider Policy**:") && strings.Contains(line, "`codex`, `antigravity`") {
				issues = append(issues, CheckIssue{File: rel, Rule: "provider-conflict", Message: "provider declaration allows antigravity despite Codex-only confidentiality"})
			}
		}
	}
	if strings.TrimSpace(meta.Title) == "" {
		issue("missing readable title")
	}
	if meta.Type == "" && meta.ContentType == "" {
		issue("missing type or content_type")
	}
	tags := make(map[string]bool)
	hasKind := false
	for _, tag := range meta.Tags {
		if tag == "" || strings.HasPrefix(tag, "#") || strings.IndexFunc(tag, unicode.IsSpace) >= 0 {
			issue("tags must be non-empty values without spaces or a leading #")
		}
		if tags[tag] {
			issue("duplicate tag: " + tag)
		}
		tags[tag] = true
		hasKind = hasKind || (strings.HasPrefix(tag, "kind/") && len(tag) > len("kind/"))
	}
	if !hasKind {
		issue("missing kind/<document-kind> navigation tag")
	}
	parts := strings.Split(rel, "/")
	if len(parts) > 2 && parts[0] == "projects" {
		project := parts[1]
		if project == "archive" && len(parts) > 3 {
			project = parts[2]
		}
		if meta.Project != project {
			issue("project must match owning project: " + project)
		}
		if !tags["project/"+project] {
			issue("missing project/" + project + " navigation tag")
		}
	} else if parts[0] == "library" {
		area := "library"
		if len(parts) > 2 {
			area = parts[1]
		}
		if !tags["area/"+area] {
			issue("missing area/" + area + " navigation tag")
		}
	}
	return issues
}
