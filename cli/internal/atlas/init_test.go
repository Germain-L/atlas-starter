package atlas

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestInitVaultAndCheckRelativeWorkspace(t *testing.T) {
	parent := t.TempDir()
	t.Chdir(parent)
	root, err := InitVault("New Vault")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if want := []string{".atlas", "AGENTS.md", "library", "projects", "templates"}; !slices.Equal(names, want) {
		t.Fatalf("initialized files = %v, want %v", names, want)
	}
	if result := CheckVault(root); !result.Valid || result.ProjectCount != 0 || result.EffortCount != 0 {
		t.Fatalf("invalid empty vault: %+v", result)
	}
	if _, err := InitVault(root); !errors.Is(err, os.ErrExist) {
		t.Fatalf("reinitialization should refuse an existing vault: %v", err)
	}

	template, err := os.ReadFile(filepath.Join(root, "templates", "project.md"))
	if err != nil {
		t.Fatal(err)
	}
	projectDir := filepath.Join(root, "projects", "demo")
	if err := os.Mkdir(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	card := strings.NewReplacer("PROJECT_ID", "demo", "PROJECT_TITLE", "Demo", "PROJECT_SUMMARY", "Synthetic", "YYYY-MM-DD", "2026-11-30").Replace(string(template))
	// Windows editors may add a UTF-8 BOM and use CRLF line endings.
	card = "\uFEFF" + strings.ReplaceAll(card, "\n", "\r\n")
	if err := os.WriteFile(filepath.Join(projectDir, "Demo.md"), []byte(card), 0o644); err != nil {
		t.Fatal(err)
	}
	if result := CheckVault(root); !result.Valid || result.ProjectCount != 1 {
		t.Fatalf("vault-relative workspace from outside the vault: %+v", result)
	}
}

func TestPublishVaultDoesNotReplaceAnExistingEmptyDirectory(t *testing.T) {
	parent := t.TempDir()
	stage := filepath.Join(parent, "stage")
	if _, err := InitVault(stage); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(parent, "destination")
	if err := os.Mkdir(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := publishVault(stage, dest); err == nil {
		t.Fatal("published over an existing directory")
	}
	if entries, err := os.ReadDir(dest); err != nil || len(entries) != 0 {
		t.Fatalf("existing directory was modified: entries=%v err=%v", entries, err)
	}
	if result := CheckVault(stage); !result.Valid {
		t.Fatalf("staged vault was modified: %+v", result)
	}
}

func TestBackupRejectsEnclosingGitRepository(t *testing.T) {
	parent := t.TempDir()
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "--quiet", "-m", "Synthetic parent"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", parent}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
	}
	root, err := InitVault(filepath.Join(parent, "nested"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", filepath.Join(parent, ".git"))
	t.Setenv("GIT_WORK_TREE", root)
	dest := filepath.Join(t.TempDir(), "output")
	if _, err := RunBackup(root, dest, time.Now()); err == nil || !strings.Contains(err.Error(), "own Git repository") {
		t.Fatalf("backup should reject an enclosing repository: %v", err)
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatalf("backup created output for the enclosing repository: %v", err)
	}
}

func TestRestrictedPolicyDeclaration(t *testing.T) {
	const block = "~~~yaml policy\n\npolicies:\n  client-restricted:\n    projects: [demo]\n    allowed_providers: []\n~~~\n"
	if ids, err := restrictedProjectIDs([]byte(block)); err != nil || !slices.Equal(ids, []string{"demo"}) {
		t.Fatalf("formatted policy declaration: ids=%v err=%v", ids, err)
	}
	for _, bad := range []string{
		strings.Replace(block, "projects", "project", 1),
		strings.Replace(block, "allowed_providers: []", "allowed_providers: true", 1),
		strings.Replace(block, "allowed_providers: []", "allowed_providers: [true]", 1),
		strings.TrimSuffix(block, "~~~\n"),
		block + "\n" + block,
		block + "\n" + strings.Replace(block, "policies:", `"policies":`, 1),
		strings.Replace(block, "\n~~~", "\n---\nadditional: true\n~~~", 1),
	} {
		if _, err := restrictedProjectIDs([]byte(bad)); err == nil {
			t.Fatalf("accepted ambiguous or invalid policy declaration:\n%s", bad)
		}
	}
}
