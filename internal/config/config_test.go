package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadFull(t *testing.T) {
	path := writeConfig(t, `
bucket = "my-bucket"
region = "us-east-1"
prefix = "/mac/"
root = "/Users/someone/"
exclude = ["node_modules", "/Users/someone/Library/Caches"]
exclude_caches = true
host = "my-mac"

[retention]
keep_daily = 7
keep_monthly = 12
`)
	c, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Bucket != "my-bucket" || c.Region != "us-east-1" || c.Host != "my-mac" || !c.ExcludeCaches {
		t.Errorf("unexpected config: %+v", c)
	}
	if c.Prefix != "mac" {
		t.Errorf("Prefix = %q, want slashes trimmed", c.Prefix)
	}
	if c.Root != "/Users/someone" {
		t.Errorf("Root = %q, want cleaned path", c.Root)
	}
	if len(c.Exclude) != 2 || c.Exclude[1] != "/Users/someone/Library/Caches" {
		t.Errorf("Exclude = %v", c.Exclude)
	}
	if c.Retention.KeepDaily != 7 || c.Retention.KeepMonthly != 12 || !c.Retention.Enabled() {
		t.Errorf("Retention = %+v", c.Retention)
	}
	if got, want := c.Repository(), "s3:s3.us-east-1.amazonaws.com/my-bucket/mac"; got != want {
		t.Errorf("Repository() = %q, want %q", got, want)
	}
}

func TestLoadMinimal(t *testing.T) {
	c, err := Load(writeConfig(t, `
bucket = "b"
region = "eu-west-1"
root = "/data"
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Retention.Enabled() {
		t.Error("retention should be disabled when the section is omitted")
	}
	if got, want := c.Repository(), "s3:s3.eu-west-1.amazonaws.com/b"; got != want {
		t.Errorf("Repository() = %q, want %q", got, want)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name    string
		content string
		wantErr string
	}{
		{"missing bucket", `region = "r"` + "\n" + `root = "/x"`, "bucket is required"},
		{"bucket with path", `bucket = "b/sub"` + "\n" + `region = "r"` + "\n" + `root = "/x"`, "without slashes"},
		{"missing region", `bucket = "b"` + "\n" + `root = "/x"`, "region is required"},
		{"missing root", `bucket = "b"` + "\n" + `region = "r"`, "root is required"},
		{"relative root", `bucket = "b"` + "\n" + `region = "r"` + "\n" + `root = "x/y"`, "absolute path"},
		{"empty exclude", `bucket = "b"` + "\n" + `region = "r"` + "\n" + `root = "/x"` + "\n" + `exclude = ["a", " "]`, "exclude entry 2 is empty"},
		{"unknown key", `bucket = "b"` + "\n" + `region = "r"` + "\n" + `root = "/x"` + "\n" + `excludes = ["a"]`, "unknown setting(s): excludes"},
		{"unknown retention key", `bucket = "b"` + "\n" + `region = "r"` + "\n" + `root = "/x"` + "\n" + "[retention]\nkeep_hourly = 1", "retention.keep_hourly"},
		{"negative retention", `bucket = "b"` + "\n" + `region = "r"` + "\n" + `root = "/x"` + "\n" + "[retention]\nkeep_daily = -1", "retention.keep_daily must not be negative"},
		{"invalid toml", `bucket = `, "reading config"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(writeConfig(t, tt.content))
			if err == nil {
				t.Fatal("Load succeeded, want error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

// The example shipped in the repo must stay a valid configuration.
func TestExampleConfigLoads(t *testing.T) {
	c, err := Load(filepath.Join("..", "..", "config.example.toml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got, want := c.Repository(), "s3:s3.us-east-1.amazonaws.com/jpp-s3-backup"; got != want {
		t.Errorf("Repository() = %q, want %q", got, want)
	}
	if len(c.Exclude) == 0 || !c.Retention.Enabled() {
		t.Errorf("example should show exclusions and a retention policy: %+v", c)
	}
}

func TestLoadMissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "nope.toml"))
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("error = %v, want a 'does not exist' message", err)
	}
}

func TestDefaultPath(t *testing.T) {
	t.Setenv("HOME", "/Users/someone")
	got, err := DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if want := "/Users/someone/.config/jpp-s3-backup/config.toml"; got != want {
		t.Errorf("DefaultPath() = %q, want %q", got, want)
	}
}
