package atlas

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

var qmdSubcommands = map[string]bool{
	"query":      true,
	"search":     true,
	"vsearch":    true,
	"get":        true,
	"multi-get":  true,
	"status":     true,
	"collection": true,
	"ls":         true,
	"context":    true,
	"mcp":        true,
}

const qmdConfigFile = ".qmd/index.yml"

func qmdWrapperPath(root string) string {
	name := "qmd-local"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(root, name)
}

func checkQMDWrapper(path string) error {
	if _, err := exec.LookPath(path); err != nil {
		return fmt.Errorf("QMD wrapper %s is unavailable: %w", path, err)
	}
	return nil
}

func checkQMDConfig(root string) error {
	if !isFile(filepath.Join(root, qmdConfigFile)) {
		return fmt.Errorf("missing %s", qmdConfigFile)
	}
	return nil
}

func qmdCommandWrapper(root string) (string, error) {
	portable, err := PortableProfile(root)
	if err != nil {
		return "", err
	}
	wrapper := qmdWrapperPath(root)
	if err := checkQMDWrapper(wrapper); err != nil {
		return "", err
	}
	if portable {
		if err := checkQMDConfig(root); err != nil {
			return "", err
		}
	}
	return wrapper, nil
}

func RunSearch(root string, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: atlas search <query...> (or `atlas search status`)")
	}
	wrapper, err := qmdCommandWrapper(root)
	if err != nil {
		return err
	}
	cmdArgs := args
	if !qmdSubcommands[args[0]] && !strings.HasPrefix(args[0], "-") {
		cmdArgs = append([]string{"query"}, args...)
	}
	cmd := exec.Command(wrapper, cmdArgs...)
	cmd.Dir = root
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

func RunIndex(root string, stdout, stderr io.Writer) error {
	wrapper, err := qmdCommandWrapper(root)
	if err != nil {
		return err
	}
	for _, step := range [][]string{{"update"}, {"embed"}} {
		cmd := exec.Command(wrapper, step...)
		cmd.Dir = root
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("qmd-local %s failed: %w", step[0], err)
		}
	}
	return nil
}

type BackupManifest struct {
	CreatedAt    string `json:"created_at"`
	VaultRoot    string `json:"vault_root"`
	HeadCommit   string `json:"head_commit"`
	BundlePath   string `json:"bundle_path"`
	BundleBytes  int64  `json:"bundle_bytes"`
	BundleSHA256 string `json:"bundle_sha256"`
	FsckVerified bool   `json:"fsck_verified"`
}

func DefaultBackupBaseDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Backups", "atlas"), nil
}

// RunBackup creates a full Git bundle of the Atlas repository and verifies round-trip
// integrity via an isolated bare clone + `git fsck --full`.
func RunBackup(root string, destBase string, now time.Time) (*BackupManifest, error) {
	repoVars, err := exec.Command("git", "rev-parse", "--local-env-vars").Output()
	if err != nil {
		return nil, fmt.Errorf("read Git repository environment variables: %w", err)
	}
	repoKeys := strings.Fields(string(repoVars))
	env := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		key, _, _ := strings.Cut(entry, "=")
		key = strings.ToUpper(key)
		return slices.Contains(repoKeys, key) || key == "GIT_ALLOW_PROTOCOL" || key == "GIT_NAMESPACE"
	})
	env = append(env, "GIT_ALLOW_PROTOCOL=file")
	git := func(args ...string) *exec.Cmd {
		cmd := exec.Command("git", args...)
		cmd.Env = env
		return cmd
	}

	top, gitErr := git("-C", root, "rev-parse", "--show-toplevel").Output()
	repoInfo, repoErr := os.Stat(strings.TrimRight(string(top), "\r\n"))
	rootInfo, rootErr := os.Stat(root)
	if gitErr != nil || repoErr != nil || rootErr != nil || !os.SameFile(rootInfo, repoInfo) {
		return nil, fmt.Errorf("backup requires the vault folder to be its own Git repository: %s", root)
	}
	if destBase == "" {
		var err error
		destBase, err = DefaultBackupBaseDir()
		if err != nil {
			return nil, err
		}
	}
	destBase = expandHome(destBase)

	headOut, err := git("-C", root, "rev-parse", "HEAD").Output()
	if err != nil {
		return nil, fmt.Errorf("git rev-parse HEAD failed (does vault have at least one commit?): %w", err)
	}
	headCommit := strings.TrimSpace(string(headOut))

	stamp := now.UTC().Format("20060102T150405Z")
	outDir := filepath.Join(destBase, stamp)
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return nil, err
	}
	bundlePath := filepath.Join(outDir, "atlas.bundle")

	if out, err := git("-C", root, "bundle", "create", bundlePath, "--all").CombinedOutput(); err != nil {
		return nil, fmt.Errorf("git bundle create failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	// Verify round-trip clone + fsck in an ephemeral temp directory
	tmpDir, err := os.MkdirTemp("", "atlas-backup-verify-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	bareClone := filepath.Join(tmpDir, "verify.git")
	if out, err := git("clone", "--quiet", "--bare", bundlePath, bareClone).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("backup verification clone failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	if out, err := git("-C", bareClone, "fsck", "--full").CombinedOutput(); err != nil {
		return nil, fmt.Errorf("backup git fsck failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	clonedHead, err := git("-C", bareClone, "rev-parse", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(clonedHead)) != headCommit {
		return nil, fmt.Errorf("backup HEAD mismatch: got %q, want %q", strings.TrimSpace(string(clonedHead)), headCommit)
	}

	hash, size, err := fileSHA256(bundlePath)
	if err != nil {
		return nil, err
	}

	manifest := &BackupManifest{
		CreatedAt:    now.UTC().Format(time.RFC3339),
		VaultRoot:    root,
		HeadCommit:   headCommit,
		BundlePath:   bundlePath,
		BundleBytes:  size,
		BundleSHA256: hash,
		FsckVerified: true,
	}
	mBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	mBytes = append(mBytes, '\n')
	if err := WriteFileAtomic(filepath.Join(outDir, "manifest.json"), mBytes, 0o600); err != nil {
		return nil, err
	}
	return manifest, nil
}

func fileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
