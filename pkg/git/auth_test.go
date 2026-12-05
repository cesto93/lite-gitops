package git

import (
	"path/filepath"
	"testing"

	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
)

func TestAuthMethod(t *testing.T) {
	tests := []struct {
		name     string
		auth     Auth
		wantNil  bool
		wantUser string
		wantPass string
	}{
		{
			name:    "no token means anonymous access",
			auth:    Auth{},
			wantNil: true,
		},
		{
			name:     "token only uses GitHub x-access-token convention",
			auth:     Auth{Token: "ghp_secret"},
			wantUser: "x-access-token",
			wantPass: "ghp_secret",
		},
		{
			name:     "explicit username is preserved",
			auth:     Auth{Username: "octocat", Token: "ghp_secret"},
			wantUser: "octocat",
			wantPass: "ghp_secret",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			method := tt.auth.method()
			if tt.wantNil {
				if method != nil {
					t.Fatalf("method = %#v, want nil", method)
				}
				return
			}

			basic, ok := method.(*githttp.BasicAuth)
			if !ok {
				t.Fatalf("method = %T, want *http.BasicAuth", method)
			}
			if basic.Username != tt.wantUser {
				t.Fatalf("username = %q, want %q", basic.Username, tt.wantUser)
			}
			if basic.Password != tt.wantPass {
				t.Fatalf("password = %q, want %q", basic.Password, tt.wantPass)
			}
		})
	}
}

func TestOpenOrCloneReopensExistingRepository(t *testing.T) {
	originDir := filepath.Join(t.TempDir(), "origin")
	origin := initRepo(t, originDir)
	want := commit(t, origin, "app.txt", "v1")

	cloneDir := filepath.Join(t.TempDir(), "clone")
	first, err := OpenOrClone("file://"+originDir, cloneDir, testBranch, Auth{})
	if err != nil {
		t.Fatalf("initial clone: %v", err)
	}

	// The URL is deliberately unreachable: an existing checkout must be
	// reused instead of cloned again.
	second, err := OpenOrClone("file:///does/not/exist", cloneDir, testBranch, Auth{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}

	for name, repo := range map[string]*Repo{"first": first, "second": second} {
		got, err := repo.HeadHash()
		if err != nil {
			t.Fatalf("%s head hash: %v", name, err)
		}
		if got != want.String() {
			t.Fatalf("%s HEAD = %s, want %s", name, got, want)
		}
	}
}

func TestOpenOrCloneFailsWhenRemoteIsMissing(t *testing.T) {
	cloneDir := filepath.Join(t.TempDir(), "clone")
	missing := "file://" + filepath.Join(t.TempDir(), "missing")

	if _, err := OpenOrClone(missing, cloneDir, testBranch, Auth{}); err == nil {
		t.Fatal("OpenOrClone succeeded, want clone error")
	}
}

func TestPullUnknownRemoteReturnsError(t *testing.T) {
	originDir := filepath.Join(t.TempDir(), "origin")
	origin := initRepo(t, originDir)
	commit(t, origin, "app.txt", "v1")

	cloneDir := cloneShallow(t, originDir)
	repo, err := OpenOrClone("file://"+originDir, cloneDir, testBranch, Auth{})
	if err != nil {
		t.Fatalf("open clone: %v", err)
	}

	if _, err := repo.Pull("upstream", testBranch); err == nil {
		t.Fatal("Pull succeeded, want unknown remote error")
	}
}
