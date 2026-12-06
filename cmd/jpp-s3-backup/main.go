// Command jpp-s3-backup backs up a directory to an S3 bucket using restic.
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/jplein/restic-backup/internal/config"
	"github.com/jplein/restic-backup/internal/restic"
)

// resticPath is the restic binary to run. The Nix package sets it at build
// time to the pinned restic in the Nix store; otherwise restic is looked up
// on PATH.
var resticPath = "restic"

func main() {
	if err := newRootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "jpp-s3-backup:", err)
		var exitErr *restic.ExitError
		if errors.As(err, &exitErr) && exitErr.Code > 0 {
			os.Exit(exitErr.Code)
		}
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	var configPath string

	root := &cobra.Command{
		Use:   "jpp-s3-backup",
		Short: "Back up a directory to S3 with restic",
		Long: `Back up a directory to S3 with restic.

Settings are read from ~/.config/jpp-s3-backup/config.toml.

Secrets are read from the environment and passed to restic unchanged:
  RESTIC_PASSWORD   the repository password (required)
  AWS credentials   AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY, or AWS_PROFILE`,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().StringVar(&configPath, "config", "", "config file (default ~/.config/jpp-s3-backup/config.toml)")

	root.AddCommand(&cobra.Command{
		Use:   "init",
		Short: "Create the restic repository in the bucket if it does not exist yet",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, runner, err := load(configPath)
			if err != nil {
				return err
			}
			return runInit(cfg, runner)
		},
	})

	root.AddCommand(&cobra.Command{
		Use:   "backup",
		Short: "Back up the configured root directory",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, runner, err := load(configPath)
			if err != nil {
				return err
			}
			return runBackup(cfg, runner)
		},
	})

	var src, dest, snapshot string
	restore := &cobra.Command{
		Use:   "restore --src <path> --dest <directory>",
		Short: "Restore a file or directory from the backup",
		Long: `Restore a file or directory from the backup.

--src is relative to the configured root; use "." for everything. The
contents of a directory are restored directly into --dest, and a single file
is restored to <dest>/<file name>. Existing files in --dest are overwritten.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, runner, err := load(configPath)
			if err != nil {
				return err
			}
			abs, err := restic.SourcePath(cfg.Root, src)
			if err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "Restoring %s from %s to %s\n", abs, cfg.Repository(), dest)
			return runner.Restore(restic.RestoreOptions{
				Root:     cfg.Root,
				Src:      src,
				Dest:     dest,
				Snapshot: snapshot,
				Host:     cfg.Host,
			})
		},
	}
	restore.Flags().StringVar(&src, "src", "", "file or directory to restore, relative to the backup root")
	restore.Flags().StringVar(&dest, "dest", "", "directory to restore into")
	restore.Flags().StringVar(&snapshot, "snapshot", restic.Latest, "snapshot ID to restore from")
	_ = restore.MarkFlagRequired("src")
	_ = restore.MarkFlagRequired("dest")
	root.AddCommand(restore)

	return root
}

// load reads the configuration and checks that the repository password is
// available before anything talks to S3.
func load(configPath string) (*config.Config, *restic.Runner, error) {
	if configPath == "" {
		path, err := config.DefaultPath()
		if err != nil {
			return nil, nil, err
		}
		configPath = path
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		return nil, nil, err
	}
	if os.Getenv("RESTIC_PASSWORD") == "" {
		return nil, nil, errors.New("RESTIC_PASSWORD is not set; export the repository password before running")
	}
	return cfg, restic.New(resticPath, cfg.Repository()), nil
}

func runInit(cfg *config.Config, runner *restic.Runner) error {
	exists, err := runner.RepoExists()
	if err != nil {
		return err
	}
	if exists {
		fmt.Fprintf(os.Stderr, "Repository already exists at %s; nothing to do\n", cfg.Repository())
		return nil
	}
	fmt.Fprintf(os.Stderr, "Creating repository at %s\n", cfg.Repository())
	return runner.Init()
}

func runBackup(cfg *config.Config, runner *restic.Runner) error {
	info, err := os.Stat(cfg.Root)
	if err != nil {
		return fmt.Errorf("backup root: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("backup root %s is not a directory", cfg.Root)
	}

	fmt.Fprintf(os.Stderr, "Backing up %s to %s\n", cfg.Root, cfg.Repository())
	err = runner.Backup(restic.BackupOptions{
		Root:          cfg.Root,
		Excludes:      cfg.Exclude,
		ExcludeCaches: cfg.ExcludeCaches,
		Host:          cfg.Host,
	})
	if err != nil {
		var exitErr *restic.ExitError
		if errors.As(err, &exitErr) && exitErr.Code == restic.ExitIncomplete {
			msg := "a snapshot was saved, but some files could not be read (see the errors above)"
			if cfg.Retention.Enabled() {
				msg += "; the retention policy was not applied"
			}
			return fmt.Errorf("%w: %s", err, msg)
		}
		return err
	}

	if !cfg.Retention.Enabled() {
		return nil
	}
	fmt.Fprintln(os.Stderr, "Applying retention policy")
	return runner.Forget(restic.ForgetOptions{
		Root:        cfg.Root,
		Host:        cfg.Host,
		KeepLast:    cfg.Retention.KeepLast,
		KeepDaily:   cfg.Retention.KeepDaily,
		KeepWeekly:  cfg.Retention.KeepWeekly,
		KeepMonthly: cfg.Retention.KeepMonthly,
		KeepYearly:  cfg.Retention.KeepYearly,
	})
}
