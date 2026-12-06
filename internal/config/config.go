// Package config loads and validates the jpp-s3-backup configuration file.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config is the content of ~/.config/jpp-s3-backup/config.toml.
type Config struct {
	// Bucket is the name of the S3 bucket holding the restic repository.
	Bucket string `toml:"bucket"`
	// Region is the AWS region of the bucket, for example "us-east-1".
	Region string `toml:"region"`
	// Prefix is an optional path inside the bucket for the repository.
	Prefix string `toml:"prefix"`
	// Root is the absolute path of the directory to back up.
	Root string `toml:"root"`
	// Exclude holds restic exclude patterns, passed to restic unchanged.
	Exclude []string `toml:"exclude"`
	// ExcludeCaches skips directories tagged with a CACHEDIR.TAG file.
	ExcludeCaches bool `toml:"exclude_caches"`
	// Host is an optional fixed host name to record in snapshots, so that a
	// changing macOS hostname does not split the snapshot history.
	Host string `toml:"host"`
	// Retention is the optional policy applied after each clean backup.
	Retention Retention `toml:"retention"`
}

// Retention says how many snapshots to keep. Zero values are not applied.
type Retention struct {
	KeepLast    int `toml:"keep_last"`
	KeepDaily   int `toml:"keep_daily"`
	KeepWeekly  int `toml:"keep_weekly"`
	KeepMonthly int `toml:"keep_monthly"`
	KeepYearly  int `toml:"keep_yearly"`
}

// Enabled reports whether any retention rule is set.
func (r Retention) Enabled() bool {
	return r.KeepLast > 0 || r.KeepDaily > 0 || r.KeepWeekly > 0 || r.KeepMonthly > 0 || r.KeepYearly > 0
}

// DefaultPath returns ~/.config/jpp-s3-backup/config.toml.
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locating home directory: %w", err)
	}
	return filepath.Join(home, ".config", "jpp-s3-backup", "config.toml"), nil
}

// Load reads, normalizes and validates the configuration file at path.
func Load(path string) (*Config, error) {
	var c Config
	meta, err := toml.DecodeFile(path, &c)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("config file %s does not exist (see config.example.toml)", path)
	}
	if err != nil {
		return nil, fmt.Errorf("reading config %s: %w", path, err)
	}
	if undecoded := meta.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, len(undecoded))
		for i, k := range undecoded {
			keys[i] = k.String()
		}
		return nil, fmt.Errorf("config %s: unknown setting(s): %s", path, strings.Join(keys, ", "))
	}

	c.Prefix = strings.Trim(c.Prefix, "/")
	if c.Root != "" {
		c.Root = filepath.Clean(c.Root)
	}

	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return &c, nil
}

// Validate checks that the configuration is complete and well formed.
func (c *Config) Validate() error {
	switch {
	case c.Bucket == "":
		return errors.New("bucket is required")
	case strings.Contains(c.Bucket, "/"):
		return fmt.Errorf("bucket %q must be a bucket name without slashes; use prefix for a path inside the bucket", c.Bucket)
	case c.Region == "":
		return errors.New("region is required")
	case c.Root == "":
		return errors.New("root is required")
	case !filepath.IsAbs(c.Root):
		return fmt.Errorf("root %q must be an absolute path", c.Root)
	}
	for i, pattern := range c.Exclude {
		if strings.TrimSpace(pattern) == "" {
			return fmt.Errorf("exclude entry %d is empty", i+1)
		}
	}
	for name, n := range map[string]int{
		"keep_last":    c.Retention.KeepLast,
		"keep_daily":   c.Retention.KeepDaily,
		"keep_weekly":  c.Retention.KeepWeekly,
		"keep_monthly": c.Retention.KeepMonthly,
		"keep_yearly":  c.Retention.KeepYearly,
	} {
		if n < 0 {
			return fmt.Errorf("retention.%s must not be negative", name)
		}
	}
	return nil
}

// Repository returns the restic repository location for the bucket.
func (c *Config) Repository() string {
	repo := "s3:s3." + c.Region + ".amazonaws.com/" + c.Bucket
	if c.Prefix != "" {
		repo += "/" + c.Prefix
	}
	return repo
}
