package gserver

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A missing file is a 404, and no error text reaches the client.
func TestStaticMissingFileIs404(t *testing.T) {
	root := setupRoot(t)
	srv := newTestSrv(t, root)
	h := srv.StaticFileHandler(false, false, false)

	if w := do(h, "/onlyroot.htm"); w.Code != 200 || w.Body.String() != "ROOT-OK" {
		t.Fatalf("existing file: %d %q", w.Code, w.Body.String())
	}
	for _, p := range []string{"/nope.css", "/prot/nope.js", "/.hidden"} {
		w := do(h, p)
		if w.Code != 404 {
			t.Errorf("GET %s: %d, want 404", p, w.Code)
		}
		if body := w.Body.String(); strings.Contains(body, "404 (") || strings.Contains(body, root) {
			t.Errorf("GET %s: error details in the body: %q", p, body)
		}
	}
}

// A file inside a repository is served from the repository, never from the
// host path that its path inside the repository happens to name. The handler
// used to stream os.Open(Path), and inside a repository Path is the path in
// the repository: a file committed at etc/passwd served /etc/passwd.
func TestStaticRepoFileIsNotOpenedOnHost(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}

	host := filepath.Join(t.TempDir(), "host.txt")
	if err := os.WriteFile(host, []byte("HOST"), 0o644); err != nil {
		t.Fatal(err)
	}
	inRepo := strings.TrimPrefix(filepath.ToSlash(host), "/")

	root := t.TempDir()
	wc := t.TempDir()
	env := append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = wc
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	p := filepath.Join(wc, filepath.FromSlash(inRepo))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("REPO"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "repo.git")
	run("init", "-q", "--bare", "-b", "main", repo)
	run("init", "-q", "-b", "main", ".")
	run("add", ".")
	run("commit", "-q", "-m", "c")
	run("push", "-q", "--all", repo)

	srv := newTestSrv(t, root)
	w := do(srv.StaticFileHandler(false, false, false), "/repo.git/"+inRepo)
	if w.Code != 200 || w.Body.String() != "REPO" {
		t.Errorf("GET /repo.git/%s: %d %q, want 200 \"REPO\"", inRepo, w.Code, w.Body.String())
	}
}
