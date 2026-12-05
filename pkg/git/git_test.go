package git

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

const testBranch = "main"

func initRepo(t *testing.T, dir string) *gogit.Repository {
	t.Helper()

	r, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("init repo: %v", err)
	}

	head := plumbing.NewSymbolicReference(plumbing.HEAD, plumbing.NewBranchReferenceName(testBranch))
	if err := r.Storer.SetReference(head); err != nil {
		t.Fatalf("set HEAD: %v", err)
	}

	return r
}

func commit(t *testing.T, r *gogit.Repository, file, content string) plumbing.Hash {
	t.Helper()

	w, err := r.Worktree()
	if err != nil {
		t.Fatalf("worktree: %v", err)
	}

	if err := os.WriteFile(filepath.Join(w.Filesystem.Root(), file), []byte(content), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	if _, err := w.Add(file); err != nil {
		t.Fatalf("add: %v", err)
	}

	hash, err := w.Commit("update "+file, &gogit.CommitOptions{
		Author: &object.Signature{
			Name:  "test",
			Email: "test@example.com",
			When:  time.Now(),
		},
	})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}

	return hash
}

func cloneShallow(t *testing.T, originDir string) string {
	t.Helper()

	cloneDir := filepath.Join(t.TempDir(), "clone")
	if _, err := gogit.PlainClone(cloneDir, false, &gogit.CloneOptions{
		URL:           "file://" + originDir,
		ReferenceName: plumbing.NewBranchReferenceName(testBranch),
		SingleBranch:  true,
		Depth:         1,
	}); err != nil {
		t.Fatalf("clone: %v", err)
	}

	return cloneDir
}

func assertPullsTo(t *testing.T, repo *Repo, cloneDir string, want plumbing.Hash, wantContent string) {
	t.Helper()

	changed, err := repo.Pull("origin", testBranch)
	if err != nil {
		t.Fatalf("pull: %v", err)
	}
	if !changed {
		t.Fatal("pull reported no change, expected HEAD to advance")
	}

	got, err := repo.HeadHash()
	if err != nil {
		t.Fatalf("head hash: %v", err)
	}
	if got != want.String() {
		t.Fatalf("HEAD = %s, want %s", got, want)
	}

	content, err := os.ReadFile(filepath.Join(cloneDir, "app.txt"))
	if err != nil {
		t.Fatalf("read worktree file: %v", err)
	}
	if string(content) != wantContent {
		t.Fatalf("worktree content = %q, want %q", content, wantContent)
	}

	// Nothing new on the remote: the next poll must be a no-op.
	changed, err = repo.Pull("origin", testBranch)
	if err != nil {
		t.Fatalf("second pull: %v", err)
	}
	if changed {
		t.Fatal("second pull reported a change, expected no-op")
	}
}

// TestPullShallowCloneAdvances covers a depth-1 clone pulling a branch that
// moved forward by more commits than the fetch depth.
func TestPullShallowCloneAdvances(t *testing.T) {
	originDir := filepath.Join(t.TempDir(), "origin")
	origin := initRepo(t, originDir)

	commit(t, origin, "app.txt", "v1")
	commit(t, origin, "app.txt", "v2")

	cloneDir := cloneShallow(t, originDir)

	commit(t, origin, "app.txt", "v3")
	want := commit(t, origin, "app.txt", "v4")

	repo, err := OpenOrClone("file://"+originDir, cloneDir, testBranch, Auth{})
	if err != nil {
		t.Fatalf("open clone: %v", err)
	}

	assertPullsTo(t, repo, cloneDir, want, "v4")
}

// TestPullRecoversFromRewrittenHistory covers the case reported in the logs:
// the remote branch was rewritten (amend/rebase/force-push), so the local HEAD
// is not an ancestor of the new tip. A fast-forward pull fails with
// "non-fast-forward update" forever; the agent must adopt the remote state.
func TestPullRecoversFromRewrittenHistory(t *testing.T) {
	originDir := filepath.Join(t.TempDir(), "origin")
	origin := initRepo(t, originDir)

	first := commit(t, origin, "app.txt", "v1")
	commit(t, origin, "app.txt", "v2")

	cloneDir := cloneShallow(t, originDir)

	// Rewrite history: drop the commit the clone is sitting on and replace it.
	w, err := origin.Worktree()
	if err != nil {
		t.Fatalf("worktree: %v", err)
	}
	if err := w.Reset(&gogit.ResetOptions{Commit: first, Mode: gogit.HardReset}); err != nil {
		t.Fatalf("reset origin: %v", err)
	}
	want := commit(t, origin, "app.txt", "v2-rewritten")

	repo, err := OpenOrClone("file://"+originDir, cloneDir, testBranch, Auth{})
	if err != nil {
		t.Fatalf("open clone: %v", err)
	}

	assertPullsTo(t, repo, cloneDir, want, "v2-rewritten")
}
