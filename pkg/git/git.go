package git

import (
	"errors"
	"fmt"
	"log/slog"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
)

// Auth holds the credentials used to access private repositories over HTTPS.
// For GitHub, Token is a personal access token (or a fine-grained token) and
// Username can be the GitHub username. When Username is empty, the
// "x-access-token" convention used by GitHub is applied.
type Auth struct {
	Username string
	Token    string
}

func (a Auth) method() transport.AuthMethod {
	if a.Token == "" {
		return nil
	}

	username := a.Username
	if username == "" {
		username = "x-access-token"
	}

	return &githttp.BasicAuth{
		Username: username,
		Password: a.Token,
	}
}

type Repo struct {
	repo *gogit.Repository
	path string
	auth Auth
}

func OpenOrClone(repoURL, path, branch string, auth Auth) (*Repo, error) {
	r, err := gogit.PlainOpen(path)
	if err == nil {
		slog.Debug("repo already exists, opened", "path", path)
		return &Repo{repo: r, path: path, auth: auth}, nil
	}

	if !errors.Is(err, gogit.ErrRepositoryNotExists) {
		return nil, err
	}

	slog.Info("cloning repository", "url", repoURL, "branch", branch)
	r, err = gogit.PlainClone(path, false, &gogit.CloneOptions{
		URL:           repoURL,
		ReferenceName: plumbing.ReferenceName("refs/heads/" + branch),
		SingleBranch:  true,
		Depth:         1,
		Progress:      nil,
		Auth:          auth.method(),
	})
	if err != nil {
		return nil, err
	}

	return &Repo{repo: r, path: path, auth: auth}, nil
}

// Pull fetches branch from remoteName and hard-resets the worktree to the
// fetched commit. It reports whether HEAD moved.
//
// A regular fast-forward pull is not used on purpose. The repository is cloned
// with a depth of 1, so the intermediate commits needed to prove that the new
// remote tip descends from the local HEAD are missing. go-git's fast-forward
// check then fails and Pull returns "non-fast-forward update" on every poll,
// even though the update is perfectly valid. A GitOps agent treats the remote
// branch as the source of truth anyway, so fetching and hard-resetting is both
// correct and immune to the missing history.
func (r *Repo) Pull(remoteName, branch string) (bool, error) {
	w, err := r.repo.Worktree()
	if err != nil {
		return false, err
	}

	before, err := r.HeadHash()
	if err != nil {
		return false, err
	}

	remote, err := r.repo.Remote(remoteName)
	if err != nil {
		return false, err
	}

	// The leading "+" forces the remote-tracking ref update. Without it the
	// same shallow-history fast-forward check rejects the ref update.
	refSpec := config.RefSpec(fmt.Sprintf(
		"+refs/heads/%s:refs/remotes/%s/%s", branch, remoteName, branch,
	))

	err = remote.Fetch(&gogit.FetchOptions{
		RemoteName: remoteName,
		RefSpecs:   []config.RefSpec{refSpec},
		Depth:      1,
		Progress:   nil,
		Auth:       r.auth.method(),
	})
	if err != nil && !errors.Is(err, gogit.NoErrAlreadyUpToDate) {
		return false, err
	}

	remoteRef, err := r.repo.Reference(
		plumbing.NewRemoteReferenceName(remoteName, branch), true,
	)
	if err != nil {
		return false, err
	}

	after := remoteRef.Hash().String()
	if after == before {
		return false, nil
	}

	if err := w.Reset(&gogit.ResetOptions{
		Commit: remoteRef.Hash(),
		Mode:   gogit.HardReset,
	}); err != nil {
		return false, err
	}

	slog.Debug("pull successful", "old_hash", before, "new_hash", after)
	return true, nil
}

func (r *Repo) HeadHash() (string, error) {
	ref, err := r.repo.Head()
	if err != nil {
		return "", err
	}
	return ref.Hash().String(), nil
}
