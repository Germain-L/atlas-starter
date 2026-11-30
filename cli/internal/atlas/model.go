package atlas

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Link struct {
	Label  string `yaml:"label" json:"label"`
	Target string `yaml:"target" json:"target"`
}

type Project struct {
	ID        string `yaml:"id" json:"id"`
	Title     string `yaml:"title" json:"title"`
	Type      string `yaml:"type" json:"type"`
	Status    string `yaml:"status" json:"status"`
	Policy    string `yaml:"policy" json:"policy"`
	Workspace string `yaml:"workspace" json:"workspace"`
	UpdatedOn string `yaml:"updated_on" json:"updated_on"`
	Summary   string `yaml:"summary" json:"summary"`

	Path        string `yaml:"-" json:"path"`
	RelPath     string `yaml:"-" json:"rel_path"`
	Body        string `yaml:"-" json:"body,omitempty"`
	ActiveTodos int    `yaml:"-" json:"active_todos"`
	EffortCount int    `yaml:"-" json:"effort_count"`
}

type Effort struct {
	Tags        []string `yaml:"tags" json:"tags"`
	ID          string   `yaml:"id" json:"id"`
	Title       string   `yaml:"title" json:"title"`
	Type        string   `yaml:"type" json:"type"`
	Project     string   `yaml:"project" json:"project"`
	Status      string   `yaml:"status" json:"status"`
	Todo        *string  `yaml:"todo" json:"todo"`
	Due         *string  `yaml:"due,omitempty" json:"due,omitempty"`
	StartedOn   *string  `yaml:"started_on" json:"started_on"`
	UpdatedOn   string   `yaml:"updated_on" json:"updated_on"`
	CompletedOn *string  `yaml:"completed_on" json:"completed_on"`
	Summary     string   `yaml:"summary" json:"summary"`
	Threads     []string `yaml:"threads" json:"threads"`
	Links       []Link   `yaml:"links" json:"links"`

	Slug    string `yaml:"-" json:"slug"`
	Path    string `yaml:"-" json:"path"`
	RelPath string `yaml:"-" json:"rel_path"`
	Body    string `yaml:"-" json:"body,omitempty"`
}

func (e Effort) HasTodo() bool {
	return e.Todo != nil && strings.TrimSpace(*e.Todo) != ""
}

type Vault struct {
	Root     string    `json:"root"`
	Projects []Project `json:"projects"`
	Efforts  []Effort  `json:"efforts"`
}

func decodeSingleYAML(r io.Reader, dst any) error {
	dec := yaml.NewDecoder(r)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&yaml.Node{}); err != io.EOF {
		if err != nil {
			return err
		}
		return errors.New("expected a single YAML document")
	}
	return nil
}

// SplitFrontmatter splits a Markdown document into raw YAML frontmatter and body.
func SplitFrontmatter(raw []byte) (fm []byte, body string, hasFM bool, err error) {
	text := strings.ReplaceAll(strings.TrimPrefix(string(raw), "\uFEFF"), "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return nil, text, false, nil
	}
	rest := text[4:]
	idx := strings.Index(rest, "\n---\n")
	endLen := 5
	if idx < 0 {
		if strings.HasSuffix(rest, "\n---") {
			idx = len(rest) - 4
			endLen = 4
		} else {
			return nil, "", false, errors.New("unclosed YAML frontmatter")
		}
	}
	fmStr := rest[:idx]
	bodyStr := strings.TrimPrefix(rest[idx+endLen:], "\n")
	return []byte(fmStr), bodyStr, true, nil
}

// ParseNoteFrontmatter parses frontmatter into dst and returns the Markdown body.
func ParseNoteFrontmatter(path string, dst any) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	fm, body, hasFM, err := SplitFrontmatter(raw)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	if !hasFM {
		return "", fmt.Errorf("%s: missing YAML frontmatter", path)
	}
	dec := yaml.NewDecoder(bytes.NewReader(fm))
	if err := dec.Decode(dst); err != nil {
		return "", fmt.Errorf("%s: invalid YAML frontmatter: %w", path, err)
	}
	return body, nil
}

// MutateFrontmatter updates YAML mapping keys in-place using yaml.Node to preserve key order,
// optionally transforms the Markdown body, and writes atomically via fsync + rename.
func MutateFrontmatter(path string, mutate func(mapping *yaml.Node, body string) (string, error)) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	fm, body, hasFM, err := SplitFrontmatter(raw)
	if err != nil {
		return err
	}
	if !hasFM {
		return fmt.Errorf("%s: missing YAML frontmatter", path)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(fm, &doc); err != nil {
		return fmt.Errorf("%s: invalid YAML: %w", path, err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("%s: frontmatter must be a YAML mapping", path)
	}
	mapping := doc.Content[0]
	newBody, err := mutate(mapping, body)
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	buf.WriteString("---\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return err
	}
	if err := enc.Close(); err != nil {
		return err
	}
	buf.WriteString("---\n\n")
	buf.WriteString(strings.TrimRight(newBody, "\n"))
	buf.WriteByte('\n')

	return WriteFileAtomic(path, buf.Bytes(), 0o644)
}

// SetMappingScalar sets or appends a key in a YAML MappingNode.
// Pass nil value to serialize YAML null.
func SetMappingScalar(mapping *yaml.Node, key string, val *string) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			setScalarValue(mapping.Content[i+1], val)
			return
		}
	}
	kNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
	vNode := &yaml.Node{Kind: yaml.ScalarNode}
	setScalarValue(vNode, val)
	mapping.Content = append(mapping.Content, kNode, vNode)
}

func setScalarValue(node *yaml.Node, val *string) {
	node.Style = 0
	if val == nil {
		node.Kind = yaml.ScalarNode
		node.Tag = "!!null"
		node.Value = "null"
		return
	}
	node.Kind = yaml.ScalarNode
	node.Tag = "!!str"
	node.Value = *val
}

// WriteFileAtomic writes data to a sibling temp file, fsyncs it, and renames it into place.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if st, err := os.Stat(path); err == nil {
		perm = st.Mode().Perm()
	}
	tmp, err := os.CreateTemp(dir, ".atlas-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
