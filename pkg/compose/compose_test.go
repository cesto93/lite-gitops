package compose

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cesto93/lite-gitops/pkg/config"
)

// fakeDocker puts a stub `docker` binary at the front of PATH and returns the
// path of the file where every invocation is logged. Each invocation is logged
// one argument per line and terminated by a "--" line. If FAKE_DOCKER_FAIL_ON
// names an argument, the stub exits non-zero when that argument is present.
func fakeDocker(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	logFile := filepath.Join(dir, "docker.log")
	script := `#!/bin/sh
{
	for arg in "$@"; do
		printf '%s\n' "$arg"
	done
	printf '%s\n' '--'
} >> "$FAKE_DOCKER_LOG"

if [ -n "$FAKE_DOCKER_FAIL_ON" ]; then
	for arg in "$@"; do
		if [ "$arg" = "$FAKE_DOCKER_FAIL_ON" ]; then
			printf 'simulated failure\n' >&2
			exit 42
		fi
	done
fi
`

	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake docker: %v", err)
	}

	t.Setenv("FAKE_DOCKER_LOG", logFile)
	t.Setenv("FAKE_DOCKER_FAIL_ON", "")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	return logFile
}

func readInvocations(t *testing.T, logFile string) [][]string {
	t.Helper()

	data, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("read docker log: %v", err)
	}

	var invocations [][]string
	var current []string
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		if line == "--" {
			invocations = append(invocations, current)
			current = nil
			continue
		}
		current = append(current, line)
	}
	if len(current) > 0 {
		t.Fatalf("unterminated docker invocation in log %q", data)
	}

	return invocations
}

func assertInvocations(t *testing.T, got, want [][]string) {
	t.Helper()

	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Fatalf("docker invocations = %q, want %q", got, want)
	}
}

func TestDeployRunsComposePullAndUp(t *testing.T) {
	logFile := fakeDocker(t)
	repoPath := t.TempDir()

	m := NewManager(config.ComposeConfig{
		Files:       []string{"docker-compose.yml", "override.yml"},
		ProjectName: "demo",
		Build:       true,
	}, repoPath)

	if err := m.Deploy(); err != nil {
		t.Fatalf("deploy: %v", err)
	}

	first := filepath.Join(repoPath, "docker-compose.yml")
	second := filepath.Join(repoPath, "override.yml")
	assertInvocations(t, readInvocations(t, logFile), [][]string{
		{"compose", "-f", first, "-f", second, "-p", "demo", "pull"},
		{"compose", "-f", first, "-f", second, "-p", "demo", "up", "-d", "--build"},
	})
}

func TestDeployOmitsOptionalFlags(t *testing.T) {
	logFile := fakeDocker(t)
	repoPath := t.TempDir()

	m := NewManager(config.ComposeConfig{
		Files: []string{"compose.yaml"},
	}, repoPath)

	if err := m.Deploy(); err != nil {
		t.Fatalf("deploy: %v", err)
	}

	composeFile := filepath.Join(repoPath, "compose.yaml")
	assertInvocations(t, readInvocations(t, logFile), [][]string{
		{"compose", "-f", composeFile, "pull"},
		{"compose", "-f", composeFile, "up", "-d"},
	})
}

func TestDeployStopsWhenPullFails(t *testing.T) {
	logFile := fakeDocker(t)
	t.Setenv("FAKE_DOCKER_FAIL_ON", "pull")

	m := NewManager(config.ComposeConfig{
		Files: []string{"docker-compose.yml"},
	}, t.TempDir())

	err := m.Deploy()
	if err == nil {
		t.Fatal("deploy succeeded, want pull failure")
	}
	if !strings.Contains(err.Error(), "docker compose pull failed") {
		t.Fatalf("error = %q, want pull failure context", err)
	}
	if !strings.Contains(err.Error(), "simulated failure") {
		t.Fatalf("error = %q, want command stderr", err)
	}

	// `up` must not run when `pull` failed.
	assertInvocations(t, readInvocations(t, logFile), [][]string{
		{"compose", "-f", filepath.Join(m.repoPath, "docker-compose.yml"), "pull"},
	})
}

func TestDeployStopsWhenUpFails(t *testing.T) {
	logFile := fakeDocker(t)
	t.Setenv("FAKE_DOCKER_FAIL_ON", "up")

	m := NewManager(config.ComposeConfig{
		Files: []string{"docker-compose.yml"},
	}, t.TempDir())

	err := m.Deploy()
	if err == nil {
		t.Fatal("deploy succeeded, want up failure")
	}
	if !strings.Contains(err.Error(), "docker compose up failed") {
		t.Fatalf("error = %q, want up failure context", err)
	}

	invocations := readInvocations(t, logFile)
	if len(invocations) != 2 {
		t.Fatalf("got %d docker invocations, want 2 (pull and up)", len(invocations))
	}
}
