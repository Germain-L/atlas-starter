package atlas

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

type CheckIssue struct {
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
	Rule    string `json:"rule"`
	Message string `json:"message"`
}

type CheckResult struct {
	Valid        bool         `json:"valid"`
	Root         string       `json:"root"`
	ProjectCount int          `json:"project_count"`
	EffortCount  int          `json:"effort_count"`
	TodoCount    int          `json:"todo_count"`
	CheckedFiles int          `json:"checked_files"`
	CheckedLinks int          `json:"checked_links"`
	Issues       []CheckIssue `json:"issues"`
}

var (
	inlineCodeRe = regexp.MustCompile("`[^`]*`")
	mdLinkRe     = regexp.MustCompile(`!?\[[^\]]*\]\(([^)]+)\)`)
)

func CheckVault(root string) CheckResult {
	var issues []CheckIssue
	addIssue := func(file string, line int, rule, msg string) {
		issues = append(issues, CheckIssue{
			File:    file,
			Line:    line,
			Rule:    rule,
			Message: msg,
		})
	}

	portable, profileErr := PortableProfile(root)
	if profileErr != nil {
		addIssue(MarkerFile, 0, "marker", profileErr.Error())
	}
	wrapper := qmdWrapperPath(root)
	_, wrapperErr := os.Lstat(wrapper)
	if profileErr == nil && (!portable || !os.IsNotExist(wrapperErr)) {
		if err := checkQMDConfig(root); err != nil {
			addIssue(qmdConfigFile, 0, "qmd-config", err.Error())
		}
	}
	if portable && !os.IsNotExist(wrapperErr) {
		if err := checkQMDWrapper(wrapper); err != nil {
			addIssue(filepath.Base(wrapper), 0, "qmd-wrapper", err.Error())
		}
	}

	agentsPath := filepath.Join(root, "AGENTS.md")
	var restrictedProjects []string
	if raw, err := os.ReadFile(agentsPath); err != nil {
		addIssue("AGENTS.md", 0, "agents-md", "missing AGENTS.md")
	} else {
		restrictedProjects, err = restrictedProjectIDs(raw)
		if err != nil {
			addIssue("AGENTS.md", 0, "provider-policy", err.Error())
		}
	}

	dirs, err := projectDirectories(root)
	if err != nil {
		addIssue("projects", 0, "projects-dir", err.Error())
		return CheckResult{Valid: false, Root: root, Issues: issues}
	}

	seenEffortIDs := make(map[string]string)
	seenProjectIDs := make(map[string]string)
	projectCount := 0
	effortCount := 0
	todoCount := 0

	for _, projectDir := range dirs {
		dirName := filepath.Base(projectDir)
		projAbs, cardErr := projectCardPath(projectDir)
		if cardErr != nil {
			rel, _ := filepath.Rel(root, projectDir)
			addIssue(filepath.ToSlash(rel), 0, "project-card", cardErr.Error())
			continue
		}
		projRel, _ := filepath.Rel(root, projAbs)
		projRel = filepath.ToSlash(projRel)
		var proj Project
		if _, err := ParseNoteFrontmatter(projAbs, &proj); err != nil {
			addIssue(projRel, 1, "project-frontmatter", err.Error())
			continue
		}
		projectCount++
		if previous, duplicate := seenProjectIDs[strings.ToLower(proj.ID)]; duplicate {
			addIssue(projRel, 1, "project-duplicate-id", fmt.Sprintf("duplicate project id %q (already in %s)", proj.ID, previous))
		}
		seenProjectIDs[strings.ToLower(proj.ID)] = projRel
		inArchive := filepath.Dir(projectDir) == filepath.Join(root, "projects", "archive")
		if inArchive != (proj.Status == "archived") {
			addIssue(projRel, 1, "project-location", "archived projects belong in projects/archive/<id>; other projects belong in projects/<id>")
		}

		if proj.Type != "project" {
			addIssue(projRel, 1, "project-schema", fmt.Sprintf("expected type: project, got %q", proj.Type))
		}
		if proj.ID != dirName {
			addIssue(projRel, 1, "project-schema", fmt.Sprintf("id %q must match directory %q", proj.ID, dirName))
		}
		if strings.TrimSpace(proj.Title) == "" {
			addIssue(projRel, 1, "project-schema", "missing title")
		}
		if strings.TrimSpace(proj.Summary) == "" {
			addIssue(projRel, 1, "project-schema", "missing summary")
		}
		switch proj.Status {
		case "active", "waiting", "paused", "archived":
		default:
			addIssue(projRel, 1, "project-schema", fmt.Sprintf("invalid status %q", proj.Status))
		}
		switch proj.Policy {
		case "client-restricted", "standard":
		default:
			addIssue(projRel, 1, "project-policy", fmt.Sprintf("invalid policy %q (expected client-restricted or standard)", proj.Policy))
		}
		if slices.Contains(restrictedProjects, proj.ID) && proj.Policy != "client-restricted" {
			addIssue(projRel, 1, "project-policy", fmt.Sprintf("restricted project %q must use policy: client-restricted", proj.ID))
		}
		if !validDate(proj.UpdatedOn) {
			addIssue(projRel, 1, "project-schema", fmt.Sprintf("invalid updated_on date %q (expected YYYY-MM-DD)", proj.UpdatedOn))
		}
		if strings.TrimSpace(proj.Workspace) == "" {
			addIssue(projRel, 1, "project-workspace", "missing workspace path")
		} else if st, err := os.Stat(workspacePath(root, proj.Workspace, portable)); err != nil || !st.IsDir() {
			addIssue(projRel, 1, "project-workspace", fmt.Sprintf("workspace directory does not exist: %s", proj.Workspace))
		}

		effDir := filepath.Join(projectDir, "efforts")
		if effEntries, err := os.ReadDir(effDir); err == nil {
			for _, ee := range effEntries {
				if ee.IsDir() || !strings.HasSuffix(ee.Name(), ".md") || strings.HasPrefix(ee.Name(), ".") {
					continue
				}
				effAbs := filepath.Join(effDir, ee.Name())
				effRel, _ := filepath.Rel(root, effAbs)
				effRel = filepath.ToSlash(effRel)
				var eff Effort
				if _, err := ParseNoteFrontmatter(effAbs, &eff); err != nil {
					addIssue(effRel, 1, "effort-frontmatter", err.Error())
					continue
				}
				effortCount++
				if eff.HasTodo() && eff.Status != "done" {
					todoCount++
				}
				if eff.Type != "effort" {
					addIssue(effRel, 1, "effort-schema", fmt.Sprintf("expected type: effort, got %q", eff.Type))
				}
				if strings.TrimSpace(eff.ID) == "" {
					addIssue(effRel, 1, "effort-schema", "missing id")
				} else {
					lowerID := strings.ToLower(eff.ID)
					if prev, dup := seenEffortIDs[lowerID]; dup {
						addIssue(effRel, 1, "effort-duplicate-id", fmt.Sprintf("duplicate effort id %q (already in %s)", eff.ID, prev))
					} else {
						seenEffortIDs[lowerID] = effRel
					}
				}
				if eff.Project != dirName {
					addIssue(effRel, 1, "effort-schema", fmt.Sprintf("project %q must match parent directory %q", eff.Project, dirName))
				}
				if strings.TrimSpace(eff.Title) == "" {
					addIssue(effRel, 1, "effort-schema", "missing title")
				}
				if strings.TrimSpace(eff.Summary) == "" {
					addIssue(effRel, 1, "effort-schema", "missing summary")
				}
				switch eff.Status {
				case "active", "waiting", "parked", "done":
				default:
					addIssue(effRel, 1, "effort-schema", fmt.Sprintf("invalid status %q", eff.Status))
				}
				if !validDate(eff.UpdatedOn) {
					addIssue(effRel, 1, "effort-schema", fmt.Sprintf("invalid updated_on %q", eff.UpdatedOn))
				}
				if eff.StartedOn != nil && *eff.StartedOn != "" && !validDate(*eff.StartedOn) {
					addIssue(effRel, 1, "effort-schema", fmt.Sprintf("invalid started_on %q", *eff.StartedOn))
				}
				if eff.Due != nil && *eff.Due != "" && !validDate(*eff.Due) {
					addIssue(effRel, 1, "effort-schema", fmt.Sprintf("invalid due %q", *eff.Due))
				}
				if eff.CompletedOn != nil && *eff.CompletedOn != "" && !validDate(*eff.CompletedOn) {
					addIssue(effRel, 1, "effort-schema", fmt.Sprintf("invalid completed_on %q", *eff.CompletedOn))
				}
				if eff.Status != "done" && eff.CompletedOn != nil && *eff.CompletedOn != "" {
					addIssue(effRel, 1, "effort-open-date", "unfinished effort must have completed_on: null")
				}
				if eff.Status == "done" {
					if eff.HasTodo() {
						addIssue(effRel, 1, "effort-done-todo", "done effort must have todo: null")
					}
					if eff.CompletedOn == nil || *eff.CompletedOn == "" {
						addIssue(effRel, 1, "effort-done-date", "done effort must set completed_on")
					}
				}
				for _, lk := range eff.Links {
					if msg := checkTarget(root, effAbs, lk.Target); msg != "" {
						addIssue(effRel, 1, "frontmatter-link", msg)
					}
				}
			}
		}
	}

	// Collect all Markdown files across root, projects/, and library/
	var mdFiles []string
	for _, top := range []string{"AGENTS.md", "README.md"} {
		p := filepath.Join(root, top)
		if isFile(p) {
			mdFiles = append(mdFiles, p)
		}
	}
	for _, sub := range []string{"projects", "library"} {
		_ = filepath.WalkDir(filepath.Join(root, sub), func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(d.Name(), ".md") {
				mdFiles = append(mdFiles, p)
			}
			return nil
		})
	}

	type fileScanResult struct {
		links  int
		issues []CheckIssue
	}
	workers := runtime.GOMAXPROCS(0)
	if workers < 2 {
		workers = 2
	}
	jobs := make(chan string, len(mdFiles))
	results := make(chan fileScanResult, len(mdFiles))
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range jobs {
				links, fiss := scanMarkdownLinks(root, f)
				fiss = append(fiss, checkMetadata(root, f)...)
				results <- fileScanResult{links: links, issues: fiss}
			}
		}()
	}
	for _, f := range mdFiles {
		jobs <- f
	}
	close(jobs)
	wg.Wait()
	close(results)

	totalLinks := 0
	for r := range results {
		totalLinks += r.links
		issues = append(issues, r.issues...)
	}

	sort.Slice(issues, func(i, j int) bool {
		if issues[i].File != issues[j].File {
			return issues[i].File < issues[j].File
		}
		if issues[i].Line != issues[j].Line {
			return issues[i].Line < issues[j].Line
		}
		return issues[i].Rule < issues[j].Rule
	})

	if issues == nil {
		issues = []CheckIssue{}
	}

	return CheckResult{
		Valid:        len(issues) == 0,
		Root:         root,
		ProjectCount: projectCount,
		EffortCount:  effortCount,
		TodoCount:    todoCount,
		CheckedFiles: len(mdFiles),
		CheckedLinks: totalLinks,
		Issues:       issues,
	}
}

func restrictedProjectIDs(raw []byte) ([]string, error) {
	_, body, _, err := SplitFrontmatter(raw)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(body, "\n")
	var policyDoc *yaml.Node
	for i := 0; i < len(lines); i++ {
		opener := strings.TrimSpace(lines[i])
		ch, width, ok := parseFencePrefix(opener)
		if !ok {
			continue
		}
		info := strings.Fields(opener[width:])
		start := i + 1
		for i++; i < len(lines); i++ {
			closer := strings.TrimSpace(lines[i])
			endCh, endWidth, ok := parseFencePrefix(closer)
			if ok && endCh == ch && endWidth >= width && closer[endWidth:] == "" {
				break
			}
		}
		if len(info) == 0 || (info[0] != "yaml" && info[0] != "yml") {
			continue
		}
		doc, err := fencedPolicyDocument(strings.Join(lines[start:i], "\n"))
		if err != nil {
			return nil, err
		}
		if doc == nil {
			continue
		}
		if i == len(lines) || policyDoc != nil {
			return nil, fmt.Errorf("expected a single closed fenced YAML block declaring policies")
		}
		policyDoc = doc
	}
	if policyDoc == nil {
		return nil, fmt.Errorf("missing fenced YAML block declaring policies")
	}
	var declaration struct {
		Policies map[string]struct {
			Projects         yaml.Node `yaml:"projects"`
			AllowedProviders yaml.Node `yaml:"allowed_providers"`
		} `yaml:"policies"`
	}
	if err := policyDoc.Decode(&declaration); err != nil {
		return nil, fmt.Errorf("invalid policies declaration: %w", err)
	}
	restricted := declaration.Policies["client-restricted"]
	if !isPolicyList(restricted.Projects) || !isPolicyList(restricted.AllowedProviders) {
		return nil, fmt.Errorf("client-restricted policy must declare projects and allowed_providers as lists of strings")
	}
	ids := make([]string, 0, len(restricted.Projects.Content))
	for _, id := range restricted.Projects.Content {
		ids = append(ids, id.Value)
	}
	return ids, nil
}

func fencedPolicyDocument(block string) (*yaml.Node, error) {
	dec := yaml.NewDecoder(strings.NewReader(block))
	var policy *yaml.Node
	var docs int
	for {
		var node yaml.Node
		err := dec.Decode(&node)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid fenced YAML: %w", err)
		}
		docs++
		if len(node.Content) == 0 || node.Content[0].Kind != yaml.MappingNode {
			continue
		}
		entries := node.Content[0].Content
		for i := 0; i < len(entries); i += 2 {
			if entries[i].Value == "policies" {
				policy = &node
				break
			}
		}
	}
	if policy != nil && docs != 1 {
		return nil, fmt.Errorf("expected a single YAML document in the policy block")
	}
	return policy, nil
}

func isPolicyList(node yaml.Node) bool {
	if node.Kind != yaml.SequenceNode {
		return false
	}
	for _, entry := range node.Content {
		if entry.Tag != "!!str" || strings.TrimSpace(entry.Value) == "" {
			return false
		}
	}
	return true
}

func validDate(s string) bool {
	if len(s) != 10 {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

func scanMarkdownLinks(root, absFile string) (int, []CheckIssue) {
	raw, err := os.ReadFile(absFile)
	if err != nil {
		rel, _ := filepath.Rel(root, absFile)
		return 0, []CheckIssue{{File: filepath.ToSlash(rel), Rule: "io", Message: err.Error()}}
	}
	relFile, _ := filepath.Rel(root, absFile)
	relFile = filepath.ToSlash(relFile)

	lines := strings.Split(strings.ReplaceAll(strings.TrimPrefix(string(raw), "\uFEFF"), "\r\n", "\n"), "\n")
	inFrontmatter := false
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0
	linksChecked := 0
	var issues []CheckIssue

	for idx, line := range lines {
		lineNo := idx + 1
		if idx == 0 && line == "---" {
			inFrontmatter = true
			continue
		}
		if inFrontmatter {
			if line == "---" {
				inFrontmatter = false
			}
			continue
		}

		trimmed := strings.TrimLeft(line, " \t")
		if ch, n, ok := parseFencePrefix(trimmed); ok {
			if !inFence {
				inFence = true
				fenceChar = ch
				fenceLen = n
				continue
			} else if ch == fenceChar && n >= fenceLen && strings.TrimSpace(trimmed[n:]) == "" {
				inFence = false
				continue
			}
		}
		if inFence {
			continue
		}

		// Strip inline code spans before scanning Markdown links
		scrubbed := inlineCodeRe.ReplaceAllString(line, "")
		matches := mdLinkRe.FindAllStringSubmatch(scrubbed, -1)
		for _, m := range matches {
			target := strings.TrimSpace(m[1])
			linksChecked++
			if msg := checkTarget(root, absFile, target); msg != "" {
				rule := "broken-link"
				if strings.Contains(msg, ".t3/worktrees") {
					rule = "forbidden-worktree-link"
				}
				issues = append(issues, CheckIssue{
					File:    relFile,
					Line:    lineNo,
					Rule:    rule,
					Message: msg,
				})
			}
		}
	}
	return linksChecked, issues
}

func parseFencePrefix(s string) (byte, int, bool) {
	if len(s) < 3 {
		return 0, 0, false
	}
	ch := s[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(s) && s[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	return ch, n, true
}

func checkTarget(root, sourceFile, rawTarget string) string {
	target := strings.TrimSpace(rawTarget)
	if target == "" {
		return "empty link target"
	}
	if strings.HasSuffix(target, `"`) {
		if idx := strings.Index(target, ` "`); idx > 0 {
			target = strings.TrimSpace(target[:idx])
		}
	}
	if strings.HasPrefix(target, "<") && strings.HasSuffix(target, ">") {
		target = target[1 : len(target)-1]
	}

	if strings.Contains(target, ".t3/worktrees") {
		return fmt.Sprintf("forbidden ephemeral worktree link: %s", target)
	}

	for _, scheme := range []string{"http://", "https://", "mailto:", "t3-thread://", "obsidian://", "viking://", "tel:"} {
		if strings.HasPrefix(target, scheme) {
			return ""
		}
	}
	if strings.HasPrefix(target, "#") {
		return ""
	}

	pathPart := target
	if idx := strings.IndexByte(pathPart, '#'); idx >= 0 {
		pathPart = pathPart[:idx]
	}
	if pathPart == "" {
		return ""
	}

	if unescaped, err := url.PathUnescape(pathPart); err == nil {
		pathPart = unescaped
	}

	if strings.HasPrefix(pathPart, "file://") {
		fsPath := strings.TrimPrefix(pathPart, "file://")
		if _, err := os.Stat(fsPath); err != nil {
			return fmt.Sprintf("missing local file target: %s", target)
		}
		return ""
	}

	if filepath.IsAbs(pathPart) || strings.HasPrefix(pathPart, "~/") {
		expanded := expandHome(pathPart)
		if _, err := os.Stat(expanded); err != nil {
			return fmt.Sprintf("missing absolute path target: %s", target)
		}
		return ""
	}

	resolved := filepath.Clean(filepath.Join(filepath.Dir(sourceFile), pathPart))
	relToRoot, err := filepath.Rel(root, resolved)
	if err != nil || strings.HasPrefix(relToRoot, "..") {
		return fmt.Sprintf("relative link escapes vault root: %s", target)
	}
	if _, err := os.Stat(resolved); err != nil {
		return fmt.Sprintf("broken relative link: %s", target)
	}
	return ""
}
