package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cesto93/lite-gitops/pkg/config"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func newOrigin(t *testing.T) string {
	t.Helper()

	dir := filepath.Join(t.TempDir(), "origin")
	repo, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("init origin: %v", err)
	}

	head := plumbing.NewSymbolicReference(plumbing.HEAD, plumbing.NewBranchReferenceName("main"))
	if err := repo.Storer.SetReference(head); err != nil {
		t.Fatalf("set origin HEAD: %v", err)
	}

	if err := os.WriteFile(filepath.Join(dir, "docker-compose.yml"), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatalf("write compose file: %v", err)
	}

	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatalf("origin worktree: %v", err)
	}
	if _, err := worktree.Add("docker-compose.yml"); err != nil {
		t.Fatalf("add compose file: %v", err)
	}
	if _, err := worktree.Commit("initial", &gogit.CommitOptions{
		Author: &object.Signature{
			Name:  "test",
			Email: "test@example.com",
			When:  time.Now(),
		},
	}); err != nil {
		t.Fatalf("commit compose file: %v", err)
	}

	return dir
}

// fakeDocker installs a stub `docker` binary on PATH and returns the path of
// the log file it writes every invocation to.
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
`

	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake docker: %v", err)
	}

	t.Setenv("FAKE_DOCKER_LOG", logFile)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	return logFile
}

func TestNewOnlyEnablesComposeWhenFilesAreConfigured(t *testing.T) {
	a, err := New(&config.Config{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if a.composeMgr != nil {
		t.Fatal("compose manager enabled without configured files")
	}

	a, err = New(&config.Config{Compose: config.ComposeConfig{Files: []string{"docker-compose.yml"}}})
	if err != nil {
		t.Fatalf("New with compose: %v", err)
	}
	if a.composeMgr == nil {
		t.Fatal("compose manager not enabled despite configured files")
	}
}

// TestRunReconcilesOnStartup exercises the whole startup path: clone, take the
// initial HEAD, and run the first reconcile (compose deploy) before observing
// context cancellation.
func TestRunReconcilesOnStartup(t *testing.T) {
	originDir := newOrigin(t)
	logFile := fakeDocker(t)
	localPath := filepath.Join(t.TempDir(), "state")

	a, err := New(&config.Config{
		GitRepo:      "file://" + originDir,
		GitBranch:    "main",
		GitRemote:    "origin",
		GitLocalPath: localPath,
		PollInterval: time.Hour,
		Compose:      config.ComposeConfig{Files: []string{"docker-compose.yml"}},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // shut down as soon as the first reconcile completes

	if err := a.Run(ctx); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if _, err := os.Stat(filepath.Join(localPath, "docker-compose.yml")); err != nil {
		t.Fatalf("repository was not cloned into %s: %v", localPath, err)
	}

	log, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("read docker log: %v", err)
	}
	for _, want := range []string{"compose", "pull", "up", "-d", filepath.Join(localPath, "docker-compose.yml")} {
		if !strings.Contains(string(log), want) {
			t.Fatalf("docker log %q does not contain %q", log, want)
		}
	}
}
