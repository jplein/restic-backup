package restic

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// These tests run the real restic binary against a repository in a temporary
// directory. They are skipped when restic is not on PATH.

type fixture struct {
	runner *Runner
	root   string
	out    *bytes.Buffer
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	bin, err := exec.LookPath("restic")
	if err != nil {
		t.Skip("restic not on PATH")
	}

	// Resolve symlinks (/var -> /private/var on macOS) so that the paths we
	// ask for match the paths restic records.
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "root")
	files := map[string]string{
		"Documents/taxes/2024.pdf":     "2024",
		"Documents/taxes/2025.pdf":     "2025",
		"Documents/taxes/old/2023.pdf": "2023",
		"Documents/note.txt":           "note",
		"Documents/we[i]rd*.txt":       "weird",
		"Library/Caches/app/blob":      "cache",
		"project/node_modules/x.js":    "module",
		"project/main.go":              "main",
	}
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	out := &bytes.Buffer{}
	return &fixture{
		root: root,
		out:  out,
		runner: &Runner{
			Bin:  bin,
			Repo: filepath.Join(base, "repo"),
			Env: []string{
				"RESTIC_PASSWORD=integration-test",
				"RESTIC_CACHE_DIR=" + filepath.Join(base, "cache"),
				"HOME=" + base,
				"PATH=" + os.Getenv("PATH"),
			},
			Stdout: out,
			Stderr: out,
		},
	}
}

func (f *fixture) backup(t *testing.T) {
	t.Helper()
	err := f.runner.Backup(BackupOptions{
		Root:     f.root,
		Excludes: []string{filepath.Join(f.root, "Library", "Caches"), "node_modules"},
		Host:     "test-host",
	})
	if err != nil {
		t.Fatalf("Backup: %v\n%s", err, f.out)
	}
}

// tree lists the regular files under dir, relative to dir.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			files = append(files, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	return files
}

func TestIntegrationInitIsDetected(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	exists, err := f.runner.RepoExists()
	if err != nil {
		t.Fatalf("RepoExists before init: %v\n%s", err, f.out)
	}
	if exists {
		t.Fatal("RepoExists = true before init")
	}

	if err := f.runner.Init(); err != nil {
		t.Fatalf("Init: %v\n%s", err, f.out)
	}

	exists, err = f.runner.RepoExists()
	if err != nil {
		t.Fatalf("RepoExists after init: %v\n%s", err, f.out)
	}
	if !exists {
		t.Fatal("RepoExists = false after init")
	}
}

func TestIntegrationRepoExistsWrongPassword(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if err := f.runner.Init(); err != nil {
		t.Fatalf("Init: %v\n%s", err, f.out)
	}

	f.runner.Env = slices.Clone(f.runner.Env)
	f.runner.Env[0] = "RESTIC_PASSWORD=wrong"
	exists, err := f.runner.RepoExists()
	if err == nil {
		t.Fatalf("RepoExists with the wrong password = %v, want an error", exists)
	}
	var exitErr *ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("error = %v, want an ExitError", err)
	}
}

func TestIntegrationBackupAndRestore(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if err := f.runner.Init(); err != nil {
		t.Fatalf("Init: %v\n%s", err, f.out)
	}
	f.backup(t)

	restore := func(t *testing.T, src string) []string {
		t.Helper()
		dest := t.TempDir()
		err := f.runner.Restore(RestoreOptions{Root: f.root, Src: src, Dest: dest, Host: "test-host"})
		if err != nil {
			t.Fatalf("Restore(%q): %v\n%s", src, err, f.out)
		}
		return tree(t, dest)
	}

	t.Run("directory contents land directly in dest", func(t *testing.T) {
		got := restore(t, "Documents/taxes")
		want := []string{"2024.pdf", "2025.pdf", "old/2023.pdf"}
		if !slices.Equal(got, want) {
			t.Errorf("restored %q, want %q", got, want)
		}
	})

	t.Run("single file lands at dest/name", func(t *testing.T) {
		got := restore(t, "Documents/note.txt")
		if want := []string{"note.txt"}; !slices.Equal(got, want) {
			t.Errorf("restored %q, want %q", got, want)
		}
	})

	t.Run("file name with pattern characters", func(t *testing.T) {
		got := restore(t, "Documents/we[i]rd*.txt")
		if want := []string{"we[i]rd*.txt"}; !slices.Equal(got, want) {
			t.Errorf("restored %q, want %q", got, want)
		}
	})

	t.Run("whole root, with exclusions applied at backup time", func(t *testing.T) {
		got := restore(t, ".")
		want := []string{
			"Documents/note.txt",
			"Documents/taxes/2024.pdf",
			"Documents/taxes/2025.pdf",
			"Documents/taxes/old/2023.pdf",
			"Documents/we[i]rd*.txt",
			"project/main.go",
		}
		if !slices.Equal(got, want) {
			t.Errorf("restored %q, want %q", got, want)
		}
	})

	t.Run("file content survives", func(t *testing.T) {
		dest := t.TempDir()
		if err := f.runner.Restore(RestoreOptions{Root: f.root, Src: "project/main.go", Dest: dest}); err != nil {
			t.Fatalf("Restore: %v\n%s", err, f.out)
		}
		got, err := os.ReadFile(filepath.Join(dest, "main.go"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "main" {
			t.Errorf("content = %q, want %q", got, "main")
		}
	})

	t.Run("missing path is an error", func(t *testing.T) {
		dest := t.TempDir()
		err := f.runner.Restore(RestoreOptions{Root: f.root, Src: "Documents/nope", Dest: dest})
		if err == nil || !strings.Contains(err.Error(), "is not in snapshot") {
			t.Errorf("error = %v, want 'is not in snapshot'", err)
		}
		if got := tree(t, dest); len(got) != 0 {
			t.Errorf("restored %q for a missing path", got)
		}
	})

	t.Run("excluded path is not in the snapshot", func(t *testing.T) {
		err := f.runner.Restore(RestoreOptions{Root: f.root, Src: "Library/Caches", Dest: t.TempDir()})
		if err == nil {
			t.Error("restoring an excluded directory succeeded")
		}
	})

	t.Run("latest for another host finds nothing", func(t *testing.T) {
		err := f.runner.Restore(RestoreOptions{Root: f.root, Src: "Documents", Dest: t.TempDir(), Host: "other-host"})
		if err == nil {
			t.Error("restore with a non-matching host succeeded")
		}
	})
}

func TestIntegrationRestoreSpecificSnapshot(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if err := f.runner.Init(); err != nil {
		t.Fatalf("Init: %v\n%s", err, f.out)
	}
	f.backup(t)

	// Find the ID of the first snapshot, then change a file and back up again.
	var ids bytes.Buffer
	if err := f.runner.exec(&ids, f.out, "snapshots", "--quiet", "--compact", "--json"); err != nil {
		t.Fatalf("snapshots: %v\n%s", err, f.out)
	}
	_, after, found := strings.Cut(ids.String(), `"short_id":"`)
	if !found {
		t.Fatalf("no snapshot ID in %s", ids.String())
	}
	first, _, _ := strings.Cut(after, `"`)

	note := filepath.Join(f.root, "Documents", "note.txt")
	if err := os.WriteFile(note, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.backup(t)

	read := func(snapshot string) string {
		t.Helper()
		dest := t.TempDir()
		err := f.runner.Restore(RestoreOptions{Root: f.root, Src: "Documents/note.txt", Dest: dest, Snapshot: snapshot})
		if err != nil {
			t.Fatalf("Restore(%q): %v\n%s", snapshot, err, f.out)
		}
		got, err := os.ReadFile(filepath.Join(dest, "note.txt"))
		if err != nil {
			t.Fatal(err)
		}
		return string(got)
	}

	if got := read(first); got != "note" {
		t.Errorf("first snapshot content = %q, want %q", got, "note")
	}
	if got := read(""); got != "changed" {
		t.Errorf("latest snapshot content = %q, want %q", got, "changed")
	}
}

func TestIntegrationForget(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if err := f.runner.Init(); err != nil {
		t.Fatalf("Init: %v\n%s", err, f.out)
	}
	for i := range 3 {
		path := filepath.Join(f.root, "Documents", "note.txt")
		if err := os.WriteFile(path, []byte{byte('a' + i)}, 0o644); err != nil {
			t.Fatal(err)
		}
		f.backup(t)
	}

	count := func() int {
		t.Helper()
		var out bytes.Buffer
		if err := f.runner.exec(&out, f.out, "snapshots", "--json"); err != nil {
			t.Fatalf("snapshots: %v\n%s", err, f.out)
		}
		return strings.Count(out.String(), `"short_id"`)
	}

	if got := count(); got != 3 {
		t.Fatalf("snapshots before forget = %d, want 3", got)
	}
	if err := f.runner.Forget(ForgetOptions{Root: f.root, Host: "test-host", KeepLast: 1}); err != nil {
		t.Fatalf("Forget: %v\n%s", err, f.out)
	}
	if got := count(); got != 1 {
		t.Errorf("snapshots after forget = %d, want 1", got)
	}
}

func TestIntegrationIncompleteBackupExitCode(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root can read everything")
	}
	f := newFixture(t)
	if err := f.runner.Init(); err != nil {
		t.Fatalf("Init: %v\n%s", err, f.out)
	}
	locked := filepath.Join(f.root, "locked.txt")
	if err := os.WriteFile(locked, []byte("x"), 0o000); err != nil {
		t.Fatal(err)
	}

	err := f.runner.Backup(BackupOptions{Root: f.root})
	var exitErr *ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != ExitIncomplete {
		t.Errorf("Backup error = %v, want exit status %d", err, ExitIncomplete)
	}
}
