package gserver

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// bareRepo creates the bare Git repository repo with files (name: content)
// committed on main.
func bareRepo(t *testing.T, repo string, files map[string]string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	repo, err := filepath.Abs(repo) // git runs in the working copy
	if err != nil {
		t.Fatal(err)
	}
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
	writeSite(t, wc, files)
	run("init", "-q", "--bare", "-b", "main", repo)
	run("init", "-q", "-b", "main", ".")
	run("add", ".")
	run("commit", "-q", "-m", "c")
	run("push", "-q", "--all", repo)
}

// A repository directory with an index.* or readme.* is served as on disk:
// index.html is the page, as HTML; a readme gets the document_dir template,
// with the listing. index.html used to come back as raw bytes with no MIME
// type.
func TestRepoDirectoryWithIndex(t *testing.T) {
	site := standardSite()
	site[".conf/templates.ogdl"] = "document\n  <main>$path.content</main>\ndocument_dir\n  <dir>$path.content</dir>\n"
	srv := openSite(t, Options{}, site)
	bareRepo(t, filepath.Join(srv.Root.Root, "repo.git"), map[string]string{
		"web/index.html":  "<p>INDEX</p>",
		"notes/README.md": "# Notes\n\nNOTES\n",
		"notes/n.txt":     "n",
	})
	mux := srv.Mux()

	w := get(t, mux, "/repo.git/web/")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "INDEX") ||
		!strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
		t.Errorf("index.html: %d %q %q", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}

	w = get(t, mux, "/repo.git/notes/")
	if body := w.Body.String(); w.Code != 200 || !strings.HasPrefix(body, "<dir>") || !strings.Contains(body, "NOTES") {
		t.Errorf("readme: %d %q", w.Code, body)
	}
}
