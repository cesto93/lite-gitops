# lite-gitops agent

This project is a lightweight GitOps agent in Go.

## Deploy

Docker Compose is supported natively. When `compose.files` is configured in the YAML config,
the `reconcile()` method runs `docker compose pull && docker compose up -d` against the
synced repo directory. The compose binary must be available on the system PATH.

## Private repositories

Private GitHub repositories are supported over HTTPS via `git.username` + `git.token`
in the config, or the `LITE_GITOPS_GIT_USERNAME` / `LITE_GITOPS_GIT_TOKEN` environment
variables. `pkg/git/git.go` builds a `transport/http.BasicAuth` and passes it to both
clone and pull. When only a token is set, the username defaults to `x-access-token`.
SSH URLs are not authenticated by this mechanism.

## Repository sync

Repos are cloned with `Depth: 1` (shallow) to keep the clone small. For that
reason `Repo.Pull` does **not** use go-git's fast-forward pull: a shallow repo
lacks the intermediate commits needed to prove fast-forwardness, so
`Worktree.Pull` fails with `non-fast-forward update` (or `object not found`)
whenever the remote branch advanced or was rewritten.

Instead `Pull` fetches the branch with a forced refspec
(`+refs/heads/<branch>:refs/remotes/<remote>/<branch>`, `Depth: 1`) and
hard-resets the worktree to the fetched commit. The remote branch is the source
of truth, so local changes and rewritten history are discarded on purpose.
`Pull` reports `true` only when HEAD actually moved.

`pkg/git/git_test.go` covers both cases: a branch that advanced by more commits
than the fetch depth, and a branch whose history was amended/force-pushed.

## Build

Module path is `github.com/cesto93/lite-gitops`, so internal imports use that prefix.

```bash
go build -o lite-gitops .
go install .   # installs to $(go env GOPATH)/bin
```

## Container

`Dockerfile` produces a minimal Alpine image via multi-stage Go build.
The container bundles docker-cli, docker-compose, git, and openssh so it
can clone repos and run Compose on the host Docker socket.

`docker-compose.yml` runs the agent with the Docker socket mounted,
a read-only config mount at `/etc/lite-gitops/config.yaml`, and a
persistent volume for the Git clone state.

`.github/workflows/ci.yml` runs `go vet`, `go test` (with a coverage report
printed via `go tool cover -func`) and `go build` on pushes to `main` and on
pull requests, and validates the Docker image build (without pushing) on
pushes to `main`.

`.github/workflows/release.yml` builds and pushes the multi-arch image to
`ghcr.io/<owner>/<repo>` when a GitHub release is published, tagging it with
the semver version (`X.Y.Z`, `X.Y`, `X`) plus `latest`.

## Related

- `pkg/compose/compose.go` — Docker Compose deployment logic
- `pkg/agent/agent.go` — Agent loop and reconcile entry point
- `pkg/config/config.go` — Config struct including ComposeConfig and Git credentials
- `pkg/git/git.go` — Clone/pull with HTTPS token authentication and hard-reset sync
