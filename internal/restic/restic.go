// Package restic runs the restic binary for the operations jpp-s3-backup needs.
package restic

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// Exit codes documented by restic.
const (
	// ExitIncomplete means backup saved a snapshot but could not read some files.
	ExitIncomplete = 3
	// ExitNoRepository means there is no repository at the given location.
	ExitNoRepository = 10
)

// Latest selects the most recent snapshot.
const Latest = "latest"

// ExitError reports that restic ran and exited with a non-zero status.
type ExitError struct {
	Command string
	Code    int
}

func (e *ExitError) Error() string {
	return fmt.Sprintf("restic %s exited with status %d", e.Command, e.Code)
}

// Runner runs restic against one repository.
type Runner struct {
	// Bin is the restic binary, as a path or a name to look up on PATH.
	Bin string
	// Repo is the restic repository location.
	Repo string
	// Env is the environment for restic. Credentials and the repository
	// password are passed through it untouched.
	Env    []string
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
}

// New returns a Runner that inherits this process's environment and terminal.
func New(bin, repo string) *Runner {
	return &Runner{
		Bin:    bin,
		Repo:   repo,
		Env:    childEnv(os.Environ()),
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
	}
}

// childEnv drops the variables that would compete with the --repo flag.
func childEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if strings.HasPrefix(kv, "RESTIC_REPOSITORY=") || strings.HasPrefix(kv, "RESTIC_REPOSITORY_FILE=") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

// exec runs restic with args and waits for it. Interrupts are forwarded so
// restic can clean up (remove its lock) before both processes exit.
func (r *Runner) exec(stdout, stderr io.Writer, args ...string) error {
	cmd := exec.Command(r.Bin, append([]string{"--repo", r.Repo}, args...)...)
	cmd.Env = r.Env
	cmd.Stdin = r.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigs)

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting restic: %w", err)
	}
	done := make(chan struct{})
	go func() {
		for {
			select {
			case s := <-sigs:
				_ = cmd.Process.Signal(s)
			case <-done:
				return
			}
		}
	}()
	err := cmd.Wait()
	close(done)

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return &ExitError{Command: args[0], Code: exitErr.ExitCode()}
	}
	return err
}

// RepoExists reports whether a restic repository exists at r.Repo. Any other
// failure (credentials, network, wrong password) is returned as an error.
func (r *Runner) RepoExists() (bool, error) {
	var stderr bytes.Buffer
	err := r.exec(io.Discard, &stderr, "cat", "config")
	if err == nil {
		return true, nil
	}
	var exitErr *ExitError
	if errors.As(err, &exitErr) && exitErr.Code == ExitNoRepository {
		return false, nil
	}
	_, _ = r.Stderr.Write(stderr.Bytes())
	return false, err
}

// Init creates a new repository at r.Repo.
func (r *Runner) Init() error {
	return r.exec(r.Stdout, r.Stderr, "init")
}

// BackupOptions describes one backup run.
type BackupOptions struct {
	// Root is the absolute directory to back up.
	Root string
	// Excludes are restic exclude patterns.
	Excludes []string
	// ExcludeCaches skips directories tagged with CACHEDIR.TAG.
	ExcludeCaches bool
	// Host overrides the host name recorded in the snapshot, if set.
	Host string
}

// Backup creates a snapshot of o.Root.
func (r *Runner) Backup(o BackupOptions) error {
	return r.exec(r.Stdout, r.Stderr, backupArgs(o)...)
}

func backupArgs(o BackupOptions) []string {
	args := []string{"backup"}
	if o.Host != "" {
		args = append(args, "--host="+o.Host)
	}
	for _, pattern := range o.Excludes {
		args = append(args, "--exclude="+pattern)
	}
	if o.ExcludeCaches {
		args = append(args, "--exclude-caches")
	}
	return append(args, "--", o.Root)
}

// ForgetOptions describes a retention run. Keep values of zero are not applied.
type ForgetOptions struct {
	// Root limits the policy to snapshots of this directory.
	Root string
	// Host limits the policy to snapshots from this host, if set.
	Host        string
	KeepLast    int
	KeepDaily   int
	KeepWeekly  int
	KeepMonthly int
	KeepYearly  int
}

// Forget removes snapshots outside the retention policy and prunes their data.
func (r *Runner) Forget(o ForgetOptions) error {
	args, err := forgetArgs(o)
	if err != nil {
		return err
	}
	return r.exec(r.Stdout, r.Stderr, args...)
}

func forgetArgs(o ForgetOptions) ([]string, error) {
	args := []string{"forget", "--prune", "--path=" + o.Root}
	if o.Host != "" {
		args = append(args, "--host="+o.Host)
	}
	policy := 0
	for _, keep := range []struct {
		flag string
		n    int
	}{
		{"--keep-last", o.KeepLast},
		{"--keep-daily", o.KeepDaily},
		{"--keep-weekly", o.KeepWeekly},
		{"--keep-monthly", o.KeepMonthly},
		{"--keep-yearly", o.KeepYearly},
	} {
		if keep.n > 0 {
			args = append(args, keep.flag+"="+strconv.Itoa(keep.n))
			policy++
		}
	}
	if policy == 0 {
		return nil, errors.New("no retention policy set")
	}
	return args, nil
}

// RestoreOptions describes one restore.
type RestoreOptions struct {
	// Root is the absolute directory that was backed up.
	Root string
	// Src is the file or directory to restore, relative to Root.
	Src string
	// Dest is the directory to restore into.
	Dest string
	// Snapshot is a snapshot ID, or empty or Latest for the newest snapshot
	// of Root.
	Snapshot string
	// Host limits the choice of the latest snapshot to this host, if set.
	Host string
}

// Restore restores o.Src into o.Dest. The contents of a directory land
// directly in o.Dest; a single file lands at o.Dest/<file name>.
func (r *Runner) Restore(o RestoreOptions) error {
	abs, err := SourcePath(o.Root, o.Src)
	if err != nil {
		return err
	}
	snapshot := o.Snapshot
	if snapshot == "" {
		snapshot = Latest
	}
	if strings.HasPrefix(snapshot, "-") || strings.Contains(snapshot, ":") {
		return fmt.Errorf("invalid snapshot %q", snapshot)
	}

	// Filters only matter when restic has to pick the latest snapshot.
	var filters []string
	if snapshot == Latest {
		filters = append(filters, "--path="+o.Root)
		if o.Host != "" {
			filters = append(filters, "--host="+o.Host)
		}
	}

	nodeType, err := r.nodeType(snapshot, abs, filters)
	if err != nil {
		return err
	}
	return r.exec(r.Stdout, r.Stderr, restoreArgs(snapshot, abs, nodeType, o.Dest, filters)...)
}

// SourcePath returns the absolute path inside a snapshot for src, which must
// be relative to root and stay inside it.
func SourcePath(root, src string) (string, error) {
	if filepath.IsAbs(src) {
		return "", fmt.Errorf("source %q must be relative to the backup root %s", src, root)
	}
	abs := filepath.Join(root, src)
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("source %q is outside the backup root %s", src, root)
	}
	return abs, nil
}

// nodeType asks restic what kind of node abs is in the snapshot ("dir",
// "file", "symlink", ...).
func (r *Runner) nodeType(snapshot, abs string, filters []string) (string, error) {
	args := append([]string{"ls", "--json"}, filters...)
	args = append(args, snapshot, abs)

	var stdout, stderr bytes.Buffer
	if err := r.exec(&stdout, &stderr, args...); err != nil {
		_, _ = r.Stderr.Write(stderr.Bytes())
		return "", err
	}

	dec := json.NewDecoder(&stdout)
	for {
		var node struct {
			StructType string `json:"struct_type"`
			Type       string `json:"type"`
			Path       string `json:"path"`
		}
		err := dec.Decode(&node)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("reading restic ls output: %w", err)
		}
		if node.StructType == "node" && node.Path == abs {
			return node.Type, nil
		}
	}
	return "", fmt.Errorf("%s is not in snapshot %s", abs, snapshot)
}

func restoreArgs(snapshot, abs, nodeType, dest string, filters []string) []string {
	args := append([]string{"restore"}, filters...)
	args = append(args, "--target="+dest)
	if nodeType == "dir" {
		// snapshot:dir makes dir the root of the restore, so its contents
		// land directly in the target.
		return append(args, snapshot+":"+abs)
	}
	// restic can only root a restore at a directory, so root it at the parent
	// and include just the one entry.
	return append(args, "--include=/"+escapePattern(path.Base(abs)), snapshot+":"+path.Dir(abs))
}

// escapePattern makes name match literally in a restic include pattern.
func escapePattern(name string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(name)
}
