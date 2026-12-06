package restic

import (
	"slices"
	"strings"
	"testing"
)

func TestBackupArgs(t *testing.T) {
	got := backupArgs(BackupOptions{
		Root:          "/Users/someone",
		Excludes:      []string{"node_modules", "-odd", "/Users/someone/Library/Caches"},
		ExcludeCaches: true,
		Host:          "my-mac",
	})
	want := []string{
		"backup",
		"--host=my-mac",
		"--exclude=node_modules",
		"--exclude=-odd",
		"--exclude=/Users/someone/Library/Caches",
		"--exclude-caches",
		"--", "/Users/someone",
	}
	if !slices.Equal(got, want) {
		t.Errorf("backupArgs =\n  %q\nwant\n  %q", got, want)
	}

	got = backupArgs(BackupOptions{Root: "/data"})
	if want := []string{"backup", "--", "/data"}; !slices.Equal(got, want) {
		t.Errorf("minimal backupArgs = %q, want %q", got, want)
	}
}

func TestForgetArgs(t *testing.T) {
	got, err := forgetArgs(ForgetOptions{Root: "/data", Host: "my-mac", KeepDaily: 7, KeepMonthly: 12})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"forget", "--prune", "--path=/data", "--host=my-mac", "--keep-daily=7", "--keep-monthly=12"}
	if !slices.Equal(got, want) {
		t.Errorf("forgetArgs = %q, want %q", got, want)
	}

	got, err = forgetArgs(ForgetOptions{Root: "/data", KeepLast: 1, KeepWeekly: 2, KeepYearly: 3})
	if err != nil {
		t.Fatal(err)
	}
	want = []string{"forget", "--prune", "--path=/data", "--keep-last=1", "--keep-weekly=2", "--keep-yearly=3"}
	if !slices.Equal(got, want) {
		t.Errorf("forgetArgs = %q, want %q", got, want)
	}
}

func TestForgetArgsRequiresPolicy(t *testing.T) {
	if _, err := forgetArgs(ForgetOptions{Root: "/data"}); err == nil {
		t.Error("forgetArgs without a policy succeeded, want error")
	}
}

func TestRestoreArgs(t *testing.T) {
	filters := []string{"--path=/Users/someone", "--host=my-mac"}

	got := restoreArgs("latest", "/Users/someone/Documents/taxes", "dir", "/tmp/out", filters)
	want := []string{"restore", "--path=/Users/someone", "--host=my-mac", "--target=/tmp/out", "latest:/Users/someone/Documents/taxes"}
	if !slices.Equal(got, want) {
		t.Errorf("dir restoreArgs =\n  %q\nwant\n  %q", got, want)
	}

	got = restoreArgs("abc123", "/Users/someone/Documents/we[i]rd*.txt", "file", "/tmp/out", nil)
	want = []string{"restore", "--target=/tmp/out", `--include=/we\[i]rd\*.txt`, "abc123:/Users/someone/Documents"}
	if !slices.Equal(got, want) {
		t.Errorf("file restoreArgs =\n  %q\nwant\n  %q", got, want)
	}
}

func TestSourcePath(t *testing.T) {
	const root = "/Users/someone"
	ok := map[string]string{
		"Documents/taxes":     "/Users/someone/Documents/taxes",
		"Documents/taxes/":    "/Users/someone/Documents/taxes",
		"./Documents":         "/Users/someone/Documents",
		".":                   "/Users/someone",
		"":                    "/Users/someone",
		"a/../b":              "/Users/someone/b",
		"..hidden/file":       "/Users/someone/..hidden/file",
		"Documents/a..b/file": "/Users/someone/Documents/a..b/file",
	}
	for src, want := range ok {
		got, err := SourcePath(root, src)
		if err != nil {
			t.Errorf("SourcePath(%q): %v", src, err)
		} else if got != want {
			t.Errorf("SourcePath(%q) = %q, want %q", src, got, want)
		}
	}

	for _, src := range []string{"..", "../other", "a/../../other", "/Users/someone/Documents", "/etc/passwd"} {
		if got, err := SourcePath(root, src); err == nil {
			t.Errorf("SourcePath(%q) = %q, want error", src, got)
		}
	}
}

func TestChildEnv(t *testing.T) {
	got := childEnv([]string{
		"PATH=/bin",
		"RESTIC_REPOSITORY=/elsewhere",
		"RESTIC_PASSWORD=secret",
		"RESTIC_REPOSITORY_FILE=/some/file",
		"AWS_ACCESS_KEY_ID=key",
	})
	want := []string{"PATH=/bin", "RESTIC_PASSWORD=secret", "AWS_ACCESS_KEY_ID=key"}
	if !slices.Equal(got, want) {
		t.Errorf("childEnv = %q, want %q", got, want)
	}
}

func TestExitErrorMessage(t *testing.T) {
	err := &ExitError{Command: "backup", Code: 3}
	if !strings.Contains(err.Error(), "backup") || !strings.Contains(err.Error(), "3") {
		t.Errorf("unexpected message %q", err.Error())
	}
}
