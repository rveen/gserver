package gserver

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitSiteRepo creates the bare repository dir/repo.git, with x.txt on main,
// x.txt changed on branch feature/x, and tag v1.0 on main.
func gitSiteRepo(t *testing.T, dir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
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
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(wc, "x.txt"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := filepath.Abs(filepath.Join(dir, "repo.git"))
	if err != nil {
		t.Fatal(err)
	}
	run("init", "-q", "--bare", "-b", "main", repo)
	run("init", "-q", "-b", "main", ".")
	write("main\n")
	run("add", ".")
	run("commit", "-q", "-m", "first <commit>")
	run("tag", "v1.0")
	run("switch", "-q", "-c", "feature/x")
	write("feature\n")
	run("commit", "-q", "-am", "on feature")
	run("push", "-q", "--all", repo)
	run("push", "-q", "--tags", repo)
}

func TestGitRepoFiles(t *testing.T) {
	srv := openSite(t, Options{}, standardSite())
	gitSiteRepo(t, srv.Root.Root)
	mux := srv.Mux()

	for _, c := range []struct{ path, want string }{
		{"/repo.git/x.txt", "main\n"},
		{"/repo.git/x.txt@feature/x", "feature\n"},
		{"/repo.git/@feature/x/x.txt", "feature\n"},
		{"/repo.git@feature/x/x.txt", "feature\n"},
		{"/repo.git/x.txt@v1.0", "main\n"},
	} {
		if w := get(t, mux, c.path); w.Code != 200 || w.Body.String() != c.want {
			t.Errorf("GET %s: got %d %q, want 200 %q", c.path, w.Code, w.Body.String(), c.want)
		}
	}
	if w := get(t, mux, "/repo.git/x.txt@nope"); w.Code != 404 {
		t.Errorf("GET unknown revision: got %d, want 404", w.Code)
	}
}

// Without a refs template, the branches and tags are a built-in page, with
// links to the repository at each of them.
func TestGitRefsBuiltin(t *testing.T) {
	srv := openSite(t, Options{}, standardSite())
	gitSiteRepo(t, srv.Root.Root)
	mux := srv.Mux()

	for _, path := range []string{"/repo.git/@refs", "/repo.git/@refs/", "/repo.git@refs"} {
		w := get(t, mux, path)
		body := w.Body.String()
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("GET %s: got %d %q", path, w.Code, w.Header().Get("Content-Type"))
		}
		for _, want := range []string{
			`href="/repo.git/@main/"><b>main</b>`, // the default branch
			`href="/repo.git/@feature/x/">feature/x`,
			`href="/repo.git/@v1.0/">v1.0`,
			"first &lt;commit&gt;", // escaped once, by fn
		} {
			if !strings.Contains(body, want) {
				t.Errorf("GET %s: missing %q in\n%s", path, want, body)
			}
		}
	}

	// The links lead to the repository at that branch.
	if w := get(t, mux, "/repo.git/@feature/x/"); w.Code != 200 {
		t.Errorf("GET /repo.git/@feature/x/: got %d", w.Code)
	}
}

// A site's own refs template gets the refs in path.data, with R.urlbase on
// the repository.
func TestGitRefsTemplate(t *testing.T) {
	site := standardSite()
	site[".conf/templates.ogdl"] = testTemplates + "refs\n  \"REFS $R.urlbase $path.data.main.type\"\n"
	srv := openSite(t, Options{}, site)
	gitSiteRepo(t, srv.Root.Root)

	w := get(t, srv.Mux(), "/repo.git/@refs/")
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != "REFS /repo.git/ branch" {
		t.Errorf("got %d %q", w.Code, w.Body.String())
	}
}
