package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

// isolateConfig gives the test its own home directory and clears any
// LITE_GITOPS_* variables inherited from the environment.
func isolateConfig(t *testing.T) string {
	t.Helper()

	home := t.TempDir()
	t.Setenv("HOME", home)

	for _, kv := range os.Environ() {
		key := strings.SplitN(kv, "=", 2)[0]
		if strings.HasPrefix(key, "LITE_GITOPS_") {
			t.Setenv(key, "")
		}
	}

	return home
}

// useConfigFile points the package-level --config flag at path for the
// duration of the test. An empty path restores the default lookup.
func useConfigFile(t *testing.T, path string) {
	t.Helper()

	previous := cfgFile
	t.Cleanup(func() { cfgFile = previous })
	cfgFile = path
}

func loadConfig(t *testing.T) {
	t.Helper()

	if err := initConfig(pflag.NewFlagSet("test", pflag.ContinueOnError)); err != nil {
		t.Fatalf("initConfig: %v", err)
	}
}

func writeConfig(t *testing.T, home, body string) string {
	t.Helper()

	dir := filepath.Join(home, ".lite-gitops")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create config dir: %v", err)
	}

	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	return path
}

func TestInitConfigAppliesDefaults(t *testing.T) {
	isolateConfig(t)
	useConfigFile(t, "")
	loadConfig(t)

	tests := map[string]string{
		"git.branch":           "main",
		"git.remote":           "origin",
		"git.local_path":       "/var/lib/lite-gitops/state",
		"git.repository":       "",
		"git.username":         "",
		"git.token":            "",
		"compose.project_name": "",
		"poll_interval":        "30s",
	}
	for key, want := range tests {
		if got := Viper.GetString(key); got != want {
			t.Fatalf("%s = %q, want %q", key, got, want)
		}
	}

	if got := Viper.GetStringSlice("compose.files"); len(got) != 1 || got[0] != "docker-compose.yml" {
		t.Fatalf("compose.files = %q, want [docker-compose.yml]", got)
	}
	if Viper.GetBool("compose.build") {
		t.Fatal("compose.build = true, want false")
	}
	if Viper.GetBool("verbose") {
		t.Fatal("verbose = true, want false")
	}
}

func TestInitConfigReadsConfigFile(t *testing.T) {
	home := isolateConfig(t)
	useConfigFile(t, "")
	writeConfig(t, home, `git:
  repository: file:///srv/repo
  branch: develop
  remote: upstream
  local_path: /srv/state
  username: bot
  token: secret
compose:
  files:
    - one.yml
    - two.yml
  project_name: demo
  build: true
poll_interval: 45s
verbose: true
`)
	loadConfig(t)

	tests := map[string]string{
		"git.repository":       "file:///srv/repo",
		"git.branch":           "develop",
		"git.remote":           "upstream",
		"git.local_path":       "/srv/state",
		"git.username":         "bot",
		"git.token":            "secret",
		"compose.project_name": "demo",
		"poll_interval":        "45s",
	}
	for key, want := range tests {
		if got := Viper.GetString(key); got != want {
			t.Fatalf("%s = %q, want %q", key, got, want)
		}
	}

	if got := Viper.GetStringSlice("compose.files"); len(got) != 2 || got[0] != "one.yml" || got[1] != "two.yml" {
		t.Fatalf("compose.files = %q, want [one.yml two.yml]", got)
	}
	if !Viper.GetBool("compose.build") {
		t.Fatal("compose.build = false, want true")
	}
	if !Viper.GetBool("verbose") {
		t.Fatal("verbose = false, want true")
	}
}

func TestInitConfigEnvOverridesFile(t *testing.T) {
	home := isolateConfig(t)
	useConfigFile(t, "")
	writeConfig(t, home, `git:
  repository: file:///srv/repo
  branch: develop
compose:
  project_name: file-project
`)
	t.Setenv("LITE_GITOPS_GIT_BRANCH", "release")
	t.Setenv("LITE_GITOPS_COMPOSE_PROJECT_NAME", "env-project")
	loadConfig(t)

	if got := Viper.GetString("git.branch"); got != "release" {
		t.Fatalf("git.branch = %q, want env override %q", got, "release")
	}
	if got := Viper.GetString("compose.project_name"); got != "env-project" {
		t.Fatalf("compose.project_name = %q, want env override %q", got, "env-project")
	}
	if got := Viper.GetString("git.repository"); got != "file:///srv/repo" {
		t.Fatalf("git.repository = %q, want value from config file", got)
	}
}

func TestInitConfigBindsChangedFlags(t *testing.T) {
	isolateConfig(t)
	useConfigFile(t, "")

	flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
	flags.BoolP("verbose", "v", false, "enable verbose logging")
	if err := flags.Set("verbose", "true"); err != nil {
		t.Fatalf("set verbose flag: %v", err)
	}

	if err := initConfig(flags); err != nil {
		t.Fatalf("initConfig: %v", err)
	}
	if !Viper.GetBool("verbose") {
		t.Fatal("verbose = false, want true from flag")
	}
}

func TestInitConfigReturnsErrorForInvalidFile(t *testing.T) {
	isolateConfig(t)

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("git: [broken\n"), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	useConfigFile(t, path)

	if err := initConfig(pflag.NewFlagSet("test", pflag.ContinueOnError)); err == nil {
		t.Fatal("initConfig succeeded, want parse error")
	}
}
