package atlas

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// LoadVault loads all projects and efforts from an Atlas vault root.
func LoadVault(root string) (*Vault, error) {
	dirs, err := projectDirectories(root)
	if err != nil {
		return nil, err
	}

	var projects []Project
	var efforts []Effort

	for _, projectDir := range dirs {
		projPath, err := projectCardPath(projectDir)
		if err != nil {
			return nil, err
		}
		var proj Project
		body, err := ParseNoteFrontmatter(projPath, &proj)
		if err != nil {
			return nil, err
		}
		proj.Path = projPath
		proj.RelPath, _ = filepath.Rel(root, projPath)
		proj.RelPath = filepath.ToSlash(proj.RelPath)
		proj.Body = body

		effDir := filepath.Join(projectDir, "efforts")
		if effEntries, err := os.ReadDir(effDir); err == nil {
			for _, ee := range effEntries {
				if ee.IsDir() || !strings.HasSuffix(ee.Name(), ".md") || strings.HasPrefix(ee.Name(), ".") {
					continue
				}
				epath := filepath.Join(effDir, ee.Name())
				var eff Effort
				ebody, err := ParseNoteFrontmatter(epath, &eff)
				if err != nil {
					return nil, err
				}
				eff.Slug = strings.TrimSuffix(ee.Name(), ".md")
				eff.Path = epath
				eff.RelPath, _ = filepath.Rel(root, epath)
				eff.RelPath = filepath.ToSlash(eff.RelPath)
				eff.Body = ebody

				proj.EffortCount++
				if eff.Status != "done" && eff.HasTodo() {
					proj.ActiveTodos++
				}
				efforts = append(efforts, eff)
			}
		}
		projects = append(projects, proj)
	}

	sort.Slice(projects, func(i, j int) bool {
		ri, rj := projectStatusRank(projects[i].Status), projectStatusRank(projects[j].Status)
		if ri != rj {
			return ri < rj
		}
		return projects[i].ID < projects[j].ID
	})

	sort.Slice(efforts, func(i, j int) bool {
		ri, rj := effortStatusRank(efforts[i].Status), effortStatusRank(efforts[j].Status)
		if ri != rj {
			return ri < rj
		}
		if efforts[i].UpdatedOn != efforts[j].UpdatedOn {
			return efforts[i].UpdatedOn > efforts[j].UpdatedOn
		}
		return efforts[i].ID < efforts[j].ID
	})

	return &Vault{
		Root:     root,
		Projects: projects,
		Efforts:  efforts,
	}, nil
}

func projectStatusRank(s string) int {
	switch s {
	case "active":
		return 0
	case "waiting":
		return 1
	case "paused":
		return 2
	case "archived":
		return 3
	default:
		return 4
	}
}

func effortStatusRank(s string) int {
	switch s {
	case "active":
		return 0
	case "waiting":
		return 1
	case "parked":
		return 2
	case "done":
		return 3
	default:
		return 4
	}
}

type WeekReport struct {
	GeneratedAt   string     `json:"generated_at"`
	WindowDays    int        `json:"window_days"`
	CutoffDate    string     `json:"cutoff_date"`
	Todos         []Effort   `json:"todos"`
	ParkedTodos   []Effort   `json:"parked_todos"`
	ActiveEfforts []Effort   `json:"active_efforts"`
	DoneRecently  []Effort   `json:"done_recently"`
	T3            T3Snapshot `json:"t3"`
}

func BuildWeekReport(v *Vault, now time.Time, days int, t3 T3Snapshot) WeekReport {
	if days <= 0 {
		days = 7
	}
	cutoff := now.AddDate(0, 0, -days).Format("2006-01-02")

	var todos, parkedTodos, activeEfforts, doneRecently []Effort
	for _, e := range v.Efforts {
		eCopy := e
		eCopy.Body = ""
		switch e.Status {
		case "active", "waiting":
			if e.HasTodo() {
				todos = append(todos, eCopy)
			}
			activeEfforts = append(activeEfforts, eCopy)
		case "parked":
			if e.HasTodo() {
				parkedTodos = append(parkedTodos, eCopy)
			}
		case "done":
			comp := ""
			if e.CompletedOn != nil {
				comp = *e.CompletedOn
			}
			if (comp != "" && comp >= cutoff) || (comp == "" && e.UpdatedOn >= cutoff) {
				doneRecently = append(doneRecently, eCopy)
			}
		}
	}

	sort.Slice(doneRecently, func(i, j int) bool {
		ci, cj := doneRecently[i].UpdatedOn, doneRecently[j].UpdatedOn
		if doneRecently[i].CompletedOn != nil {
			ci = *doneRecently[i].CompletedOn
		}
		if doneRecently[j].CompletedOn != nil {
			cj = *doneRecently[j].CompletedOn
		}
		if ci != cj {
			return ci > cj
		}
		return doneRecently[i].ID < doneRecently[j].ID
	})

	if todos == nil {
		todos = []Effort{}
	}
	if parkedTodos == nil {
		parkedTodos = []Effort{}
	}
	if activeEfforts == nil {
		activeEfforts = []Effort{}
	}
	if doneRecently == nil {
		doneRecently = []Effort{}
	}

	return WeekReport{
		GeneratedAt:   now.UTC().Format(time.RFC3339),
		WindowDays:    days,
		CutoffDate:    cutoff,
		Todos:         todos,
		ParkedTodos:   parkedTodos,
		ActiveEfforts: activeEfforts,
		DoneRecently:  doneRecently,
		T3:            t3,
	}
}

// FindEffort resolves an effort by exact ID (case-insensitive), slug, or project/slug.
func FindEffort(v *Vault, query string) (*Effort, error) {
	q := strings.TrimSpace(query)
	qLower := strings.ToLower(q)
	var matches []Effort
	for _, e := range v.Efforts {
		if strings.EqualFold(e.ID, q) || strings.EqualFold(e.Slug, q) || strings.EqualFold(e.Project+"/"+e.Slug, qLower) || strings.EqualFold(e.RelPath, qLower) {
			matches = append(matches, e)
		}
	}
	if len(matches) == 1 {
		return &matches[0], nil
	}
	if len(matches) > 1 {
		return nil, fmt.Errorf("ambiguous effort %q (matches %d efforts; specify project/slug or exact ID)", query, len(matches))
	}
	return nil, fmt.Errorf("effort %q not found", query)
}

func FindProject(v *Vault, query string) (*Project, error) {
	q := strings.TrimSpace(query)
	for _, p := range v.Projects {
		if strings.EqualFold(p.ID, q) || strings.EqualFold(p.Title, q) {
			return &p, nil
		}
	}
	return nil, fmt.Errorf("project %q not found", query)
}

var nonSlugRe = regexp.MustCompile(`[^a-z0-9]+`)

func Slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	r := strings.NewReplacer(
		"é", "e", "è", "e", "ê", "e", "ë", "e",
		"à", "a", "â", "a", "ä", "a",
		"î", "i", "ï", "i",
		"ô", "o", "ö", "o",
		"ù", "u", "û", "u", "ü", "u",
		"ç", "c", "œ", "oe",
	)
	s = r.Replace(s)
	s = nonSlugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 48 {
		s = strings.Trim(s[:48], "-")
	}
	if s == "" {
		return "effort"
	}
	return s
}

type AddTodoParams struct {
	ProjectID string
	EffortID  string
	Title     string
	Todo      string
	Status    string
	Summary   string
	Today     string
}

func CreateEffortWithTodo(v *Vault, p AddTodoParams) (*Effort, error) {
	proj, err := FindProject(v, p.ProjectID)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(p.Title)
	if title == "" {
		return nil, errors.New("title cannot be empty")
	}
	todoText := strings.TrimSpace(p.Todo)
	if todoText == "" {
		todoText = title
	}
	status := p.Status
	if status == "" {
		status = "active"
	}
	switch status {
	case "active", "waiting", "parked":
	default:
		return nil, fmt.Errorf("invalid initial status %q (expected active, waiting, or parked)", status)
	}
	today := p.Today
	if today == "" {
		today = time.Now().Format("2006-01-02")
	}
	slug := Slugify(title)
	eid := strings.TrimSpace(p.EffortID)
	if eid == "" {
		eid = slug
		if p.EffortID == "" {
			// Ensure unique ID
			for i := 2; ; i++ {
				if _, err := FindEffort(v, eid); err != nil {
					break
				}
				eid = fmt.Sprintf("%s-%d", slug, i)
			}
			slug = eid
		}
	} else {
		if _, err := FindEffort(v, eid); err == nil {
			return nil, fmt.Errorf("effort ID %q already exists", eid)
		}
		slug = Slugify(eid + "-" + title)
	}

	summary := strings.TrimSpace(p.Summary)
	if summary == "" {
		summary = title
	}

	effPath := filepath.Join(filepath.Dir(proj.Path), "efforts", slug+".md")
	if _, err := os.Stat(effPath); err == nil {
		return nil, fmt.Errorf("effort file already exists: %s", effPath)
	}

	eff := Effort{
		Tags:        []string{"kind/effort", "project/" + proj.ID},
		ID:          eid,
		Title:       title,
		Type:        "effort",
		Project:     proj.ID,
		Status:      status,
		Todo:        &todoText,
		Due:         nil,
		StartedOn:   &today,
		UpdatedOn:   today,
		CompletedOn: nil,
		Summary:     summary,
		Threads:     []string{},
		Links:       []Link{},
		Slug:        slug,
		Path:        effPath,
	}
	eff.RelPath, _ = filepath.Rel(v.Root, effPath)
	eff.RelPath = filepath.ToSlash(eff.RelPath)

	var buf bytes.Buffer
	buf.WriteString("---\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&eff); err != nil {
		return nil, err
	}
	_ = enc.Close()
	buf.WriteString("---\n\n")
	projectLink, err := filepath.Rel(filepath.Dir(effPath), proj.Path)
	if err != nil {
		return nil, err
	}
	projectURL := (&url.URL{Path: filepath.ToSlash(projectLink)}).EscapedPath()
	fmt.Fprintf(&buf, "# %s\n\n[Project](%s)\n\n%s\n\n## Log\n\n- **%s** — User todo added via `atlas todo add`.\n", title, projectURL, summary, today)

	if err := WriteFileAtomic(effPath, buf.Bytes(), 0o644); err != nil {
		return nil, err
	}
	return &eff, nil
}

func SetEffortTodo(v *Vault, query string, todoText string, today string) (*Effort, error) {
	eff, err := FindEffort(v, query)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(todoText)
	if trimmed == "" {
		return nil, errors.New("todo text cannot be empty (use `atlas todo clear` to clear)")
	}
	if today == "" {
		today = time.Now().Format("2006-01-02")
	}
	err = MutateFrontmatter(eff.Path, func(mapping *yaml.Node, body string) (string, error) {
		SetMappingScalar(mapping, "todo", &trimmed)
		SetMappingScalar(mapping, "updated_on", &today)
		if eff.Status == "done" {
			active := "active"
			SetMappingScalar(mapping, "status", &active)
			SetMappingScalar(mapping, "completed_on", nil)
		}
		return appendLogEntry(body, today, "Updated user todo: "+trimmed), nil
	})
	if err != nil {
		return nil, err
	}
	reloaded, err := LoadVault(v.Root)
	if err != nil {
		return nil, err
	}
	return FindEffort(reloaded, eff.ID)
}

func CompleteEffortTodo(v *Vault, query string, today string) (*Effort, error) {
	eff, err := FindEffort(v, query)
	if err != nil {
		return nil, err
	}
	if today == "" {
		today = time.Now().Format("2006-01-02")
	}
	done := "done"
	err = MutateFrontmatter(eff.Path, func(mapping *yaml.Node, body string) (string, error) {
		SetMappingScalar(mapping, "status", &done)
		SetMappingScalar(mapping, "todo", nil)
		SetMappingScalar(mapping, "updated_on", &today)
		SetMappingScalar(mapping, "completed_on", &today)
		return appendLogEntry(body, today, "Marked done by user via `atlas todo done`."), nil
	})
	if err != nil {
		return nil, err
	}
	reloaded, err := LoadVault(v.Root)
	if err != nil {
		return nil, err
	}
	return FindEffort(reloaded, eff.ID)
}

func ClearEffortTodo(v *Vault, query string, today string) (*Effort, error) {
	eff, err := FindEffort(v, query)
	if err != nil {
		return nil, err
	}
	if today == "" {
		today = time.Now().Format("2006-01-02")
	}
	err = MutateFrontmatter(eff.Path, func(mapping *yaml.Node, body string) (string, error) {
		SetMappingScalar(mapping, "todo", nil)
		SetMappingScalar(mapping, "updated_on", &today)
		return appendLogEntry(body, today, "Cleared personal todo via `atlas todo clear`."), nil
	})
	if err != nil {
		return nil, err
	}
	reloaded, err := LoadVault(v.Root)
	if err != nil {
		return nil, err
	}
	return FindEffort(reloaded, eff.ID)
}

func appendLogEntry(body string, date string, msg string) string {
	entry := fmt.Sprintf("- **%s** — %s", date, msg)
	idx := strings.Index(body, "\n## Log\n")
	if idx < 0 && strings.HasPrefix(body, "## Log\n") {
		idx = 0
	}
	if idx >= 0 {
		headerEnd := idx + len("\n## Log\n")
		if idx == 0 {
			headerEnd = len("## Log\n")
		}
		rest := strings.TrimPrefix(body[headerEnd:], "\n")
		return body[:headerEnd] + "\n" + entry + "\n" + rest
	}
	return strings.TrimRight(body, "\n") + "\n\n## Log\n\n" + entry + "\n"
}
