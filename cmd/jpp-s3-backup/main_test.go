package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jplein/restic-backup/internal/config"
	"github.com/jplein/restic-backup/internal/restic"
)

// localSetup returns a config and a runner pointed at a repository in a
// temporary directory, so the command logic can run against the real restic
// without S3. Skipped when restic is not on PATH.
func localSetup(t *testing.T) (*config.Config, *restic.Runner, *bytes.Buffer) {
	t.Helper()
	bin, err := exec.LookPath("restic")
	if err != nil {
		t.Skip("restic not on PATH")
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "root")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "file.txt"), []byte("v0"), 0o644); err != nil {
		t.Fatal(err)
	}

	out := &bytes.Buffer{}
	cfg := &config.Config{Bucket: "unused", Region: "unused", Root: root, Host: "test-host"}
	runner := &restic.Runner{
		Bin:  bin,
		Repo: filepath.Join(base, "repo"),
		Env: []string{
			"RESTIC_PASSWORD=command-test",
			"RESTIC_CACHE_DIR=" + filepath.Join(base, "cache"),
			"HOME=" + base,
			"PATH=" + os.Getenv("PATH"),
		},
		Stdout: out,
		Stderr: out,
	}
	return cfg, runner, out
}

func snapshotCount(t *testing.T, runner *restic.Runner) int {
	t.Helper()
	cmd := exec.Command(runner.Bin, "--repo", runner.Repo, "snapshots", "--json")
	cmd.Env = runner.Env
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("restic snapshots: %v", err)
	}
	return strings.Count(string(out), `"short_id"`)
}

func TestInitIsIdempotent(t *testing.T) {
	t.Parallel()
	cfg, runner, out := localSetup(t)

	if err := runInit(cfg, runner); err != nil {
		t.Fatalf("first init: %v\n%s", err, out)
	}
	if err := runBackup(cfg, runner); err != nil {
		t.Fatalf("backup: %v\n%s", err, out)
	}
	// A second init must leave the existing repository and its snapshot alone.
	if err := runInit(cfg, runner); err != nil {
		t.Fatalf("second init: %v\n%s", err, out)
	}
	if got := snapshotCount(t, runner); got != 1 {
		t.Errorf("snapshots after second init = %d, want 1", got)
	}
}

func TestBackupAppliesRetention(t *testing.T) {
	t.Parallel()
	cfg, runner, out := localSetup(t)
	cfg.Retention.KeepLast = 2
	if err := runInit(cfg, runner); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}

	for i := range 3 {
		if err := os.WriteFile(filepath.Join(cfg.Root, "file.txt"), []byte{byte('a' + i)}, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := runBackup(cfg, runner); err != nil {
			t.Fatalf("backup %d: %v\n%s", i, err, out)
		}
	}
	if got := snapshotCount(t, runner); got != 2 {
		t.Errorf("snapshots = %d, want 2 (keep_last)", got)
	}
}

func TestBackupWithoutRetentionKeepsEverything(t *testing.T) {
	t.Parallel()
	cfg, runner, out := localSetup(t)
	if err := runInit(cfg, runner); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	for i := range 2 {
		if err := runBackup(cfg, runner); err != nil {
			t.Fatalf("backup %d: %v\n%s", i, err, out)
		}
	}
	if got := snapshotCount(t, runner); got != 2 {
		t.Errorf("snapshots = %d, want 2", got)
	}
}

func TestIncompleteBackupSkipsRetention(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root can read everything")
	}
	cfg, runner, out := localSetup(t)
	cfg.Retention.KeepLast = 1
	if err := runInit(cfg, runner); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(cfg.Root, "locked.txt"), []byte("x"), 0o000); err != nil {
		t.Fatal(err)
	}

	for i := range 2 {
		err := runBackup(cfg, runner)
		var exitErr *restic.ExitError
		if !errors.As(err, &exitErr) || exitErr.Code != restic.ExitIncomplete {
			t.Fatalf("backup %d error = %v, want exit status %d\n%s", i, err, restic.ExitIncomplete, out)
		}
		if !strings.Contains(err.Error(), "retention policy was not applied") {
			t.Errorf("error %q does not say that retention was skipped", err)
		}
	}
	// keep_last = 1 would have removed one of these.
	if got := snapshotCount(t, runner); got != 2 {
		t.Errorf("snapshots = %d, want 2 (nothing forgotten after an incomplete backup)", got)
	}
}

func TestBackupRootMustBeADirectory(t *testing.T) {
	t.Parallel()
	cfg, runner, _ := localSetup(t)

	cfg.Root = filepath.Join(cfg.Root, "file.txt")
	if err := runBackup(cfg, runner); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("error = %v, want 'not a directory'", err)
	}

	cfg.Root = filepath.Join(filepath.Dir(cfg.Root), "missing")
	if err := runBackup(cfg, runner); err == nil {
		t.Error("backup of a missing root succeeded")
	}
}

func TestLoadRequiresPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	content := "bucket = \"b\"\nregion = \"us-east-1\"\nroot = \"/data\"\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("RESTIC_PASSWORD", "")
	if _, _, err := load(path); err == nil || !strings.Contains(err.Error(), "RESTIC_PASSWORD") {
		t.Errorf("error = %v, want a message about RESTIC_PASSWORD", err)
	}

	t.Setenv("RESTIC_PASSWORD", "secret")
	cfg, runner, err := load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if want := "s3:s3.us-east-1.amazonaws.com/b"; cfg.Repository() != want || runner.Repo != want {
		t.Errorf("repository = %q / %q, want %q", cfg.Repository(), runner.Repo, want)
	}
}
