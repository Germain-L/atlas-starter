package atlas

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type T3Session struct {
	ID          string  `json:"id"`
	ProjectID   string  `json:"project_id,omitempty"`
	ProjectName string  `json:"project_name"`
	Title       string  `json:"title"`
	Status      string  `json:"status"`
	StartedAt   *string `json:"started_at,omitempty"`
	CompletedAt *string `json:"completed_at,omitempty"`
	Link        string  `json:"link"`
}

type T3Snapshot struct {
	Available bool        `json:"available"`
	Sessions  []T3Session `json:"sessions"`
	Note      string      `json:"note,omitempty"`
}

func DefaultT3DatabasePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".t3", "userdata", "statev2.sqlite")
}

// QueryT3Sessions reads bounded, read-only thread metadata from T3's local SQLite database
// using /usr/bin/sqlite3 -readonly -json (zero CGO, zero external driver dependencies).
// Schema unavailability or absence never blocks `atlas week`.
func QueryT3Sessions(dbPath string, v *Vault, now time.Time, days int) T3Snapshot {
	snap := T3Snapshot{Sessions: []T3Session{}}
	if dbPath == "" || !isFile(dbPath) {
		snap.Note = "T3 local database not found"
		return snap
	}

	sqliteBin, err := exec.LookPath("sqlite3")
	if err != nil {
		snap.Note = "sqlite3 CLI not found"
		return snap
	}

	wsToProj := make(map[string]string)
	var quotedRoots []string
	portable, err := PortableProfile(v.Root)
	if err != nil {
		snap.Note = err.Error()
		return snap
	}
	for _, p := range v.Projects {
		if p.Workspace == "" {
			continue
		}
		clean := filepath.Clean(workspacePath(v.Root, p.Workspace, portable))
		if _, seen := wsToProj[clean]; !seen {
			wsToProj[clean] = p.ID
			quotedRoots = append(quotedRoots, "'"+strings.ReplaceAll(clean, "'", "''")+"'")
		}
	}
	sort.Strings(quotedRoots)
	if len(quotedRoots) == 0 {
		snap.Available = true
		return snap
	}

	if days <= 0 {
		days = 7
	}
	cutoff := now.UTC().AddDate(0, 0, -days).Format(time.RFC3339)
	cutoffEsc := strings.ReplaceAll(cutoff, "'", "''")

	sqlQuery := fmt.Sprintf(`
SELECT t.thread_id,
       p.title AS project_title,
       t.title AS thread_title,
       r.status AS status,
       json_extract(r.payload_json, '$.startedAt') AS started_at,
       r.completed_at AS completed_at,
       p.workspace_root AS workspace_root
FROM projection_projects p
JOIN orchestration_v2_projection_threads t
  ON t.project_id = p.project_id
JOIN orchestration_v2_projection_runs r
  ON r.thread_id = t.thread_id
 AND r.ordinal = (
     SELECT max(latest.ordinal)
     FROM orchestration_v2_projection_runs latest
     WHERE latest.thread_id = t.thread_id
 )
WHERE p.deleted_at IS NULL
  AND p.workspace_root IN (%s)
  AND t.deleted_at IS NULL
  AND t.archived_at IS NULL
  AND COALESCE(json_extract(t.payload_json, '$.lineage.relationshipToParent'), '') != 'subagent'
  AND (
      r.status IN ('preparing','queued','starting','running','waiting')
      OR (
          COALESCE(json_extract(t.payload_json, '$.settledOverride'), '') != 'settled'
          AND (
              julianday(json_extract(r.payload_json, '$.startedAt')) >= julianday('%s')
              OR julianday(r.completed_at) >= julianday('%s')
          )
      )
  )
ORDER BY CASE WHEN r.status IN ('preparing','queued','starting','running','waiting') THEN 0 ELSE 1 END,
         COALESCE(r.completed_at, json_extract(r.payload_json, '$.startedAt')) DESC,
         t.thread_id
LIMIT 50;
`, strings.Join(quotedRoots, ","), cutoffEsc, cutoffEsc)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, sqliteBin, "-readonly", "-cmd", ".timeout 250", "-json", dbPath, sqlQuery)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		snap.Note = "T3 projection unavailable or schema changed"
		return snap
	}

	raw := bytes.TrimSpace(stdout.Bytes())
	if len(raw) == 0 {
		snap.Available = true
		return snap
	}

	var rows []struct {
		ThreadID      string  `json:"thread_id"`
		ProjectTitle  string  `json:"project_title"`
		ThreadTitle   string  `json:"thread_title"`
		Status        string  `json:"status"`
		StartedAt     *string `json:"started_at"`
		CompletedAt   *string `json:"completed_at"`
		WorkspaceRoot string  `json:"workspace_root"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		snap.Note = "invalid JSON from T3 SQLite query"
		return snap
	}

	for _, r := range rows {
		cleanWS := filepath.Clean(r.WorkspaceRoot)
		escapedID := strings.ReplaceAll(url.PathEscape(r.ThreadID), "%3A", ":")
		snap.Sessions = append(snap.Sessions, T3Session{
			ID:          r.ThreadID,
			ProjectID:   wsToProj[cleanWS],
			ProjectName: r.ProjectTitle,
			Title:       r.ThreadTitle,
			Status:      r.Status,
			StartedAt:   r.StartedAt,
			CompletedAt: r.CompletedAt,
			Link:        "t3-thread://v1/" + escapedID,
		})
	}
	snap.Available = true
	return snap
}
