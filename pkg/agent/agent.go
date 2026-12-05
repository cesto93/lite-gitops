package agent

import (
	"context"
	"log/slog"
	"time"

	"github.com/cesto93/lite-gitops/pkg/compose"
	"github.com/cesto93/lite-gitops/pkg/config"
	"github.com/cesto93/lite-gitops/pkg/git"
)

type Agent struct {
	cfg        *config.Config
	repo       *git.Repo
	composeMgr *compose.Manager
	lastHash   string
}

func New(cfg *config.Config) (*Agent, error) {
	a := &Agent{cfg: cfg}
	if len(cfg.Compose.Files) > 0 {
		a.composeMgr = compose.NewManager(cfg.Compose, cfg.GitLocalPath)
		slog.Info("docker compose mode enabled", "files", cfg.Compose.Files)
	}
	return a, nil
}

func (a *Agent) Run(ctx context.Context) error {
	slog.Info("agent starting",
		"repo", a.cfg.GitRepo,
		"branch", a.cfg.GitBranch,
		"poll_interval", a.cfg.PollInterval,
	)

	if err := a.ensureRepo(); err != nil {
		return err
	}

	ticker := time.NewTicker(a.cfg.PollInterval)
	defer ticker.Stop()

	for {
		hash, err := a.repo.HeadHash()
		if err != nil {
			slog.Error("failed to get HEAD hash", "error", err)
		} else {
			slog.Debug("current commit", "hash", hash)
			if a.lastHash == "" {
				a.lastHash = hash
				a.reconcile(hash)
			}
		}

		select {
		case <-ticker.C:
			a.sync()
		case <-ctx.Done():
			slog.Info("agent shutting down")
			return nil
		}
	}
}

func (a *Agent) ensureRepo() error {
	auth := git.Auth{
		Username: a.cfg.GitUsername,
		Token:    a.cfg.GitToken,
	}

	// An empty token means anonymous access, which fails with an opaque
	// "repository not found" for private repos. Surface the state at startup
	// so a missing LITE_GITOPS_GIT_TOKEN is obvious. Never log the token.
	slog.Info("git authentication",
		"configured", auth.Token != "",
		"username", auth.Username,
	)

	r, err := git.OpenOrClone(a.cfg.GitRepo, a.cfg.GitLocalPath, a.cfg.GitBranch, auth)
	if err != nil {
		return err
	}
	a.repo = r
	return nil
}

func (a *Agent) sync() {
	changed, err := a.repo.Pull(a.cfg.GitRemote, a.cfg.GitBranch)
	if err != nil {
		slog.Error("pull failed", "error", err)
		return
	}

	if !changed {
		slog.Debug("no new commits")
		return
	}

	hash, err := a.repo.HeadHash()
	if err != nil {
		slog.Error("failed to get HEAD hash after pull", "error", err)
		return
	}

	slog.Info("new commit detected", "old_hash", a.lastHash, "new_hash", hash)
	a.lastHash = hash
	a.reconcile(hash)
}

func (a *Agent) reconcile(hash string) {
	slog.Info("reconciling state", "hash", hash)

	if a.composeMgr != nil {
		if err := a.composeMgr.Deploy(); err != nil {
			slog.Error("compose deploy failed", "error", err)
			return
		}
	}
}
