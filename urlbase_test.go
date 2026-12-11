package gserver

import (
	"testing"

	"github.com/rveen/golib/fn"
)

func TestURLBase(t *testing.T) {
	cases := []struct {
		name, url, reqPath string
		f                  fn.FNode
		want               string
	}{
		{"root dir", "/", "/", fn.FNode{Root: "./", Path: "./", Type: "dir"}, "/"},
		{"root index", "/", "/", fn.FNode{Root: "./", Path: ".//index.htm", Type: "file"}, "/"},
		{"top file", "/top.htm", "/top.htm", fn.FNode{Root: "./", Path: ".//top.htm", Type: "file"}, "/"},
		{"file", "/sub/page.htm", "/sub/page.htm", fn.FNode{Root: "./", Path: ".//sub/page.htm", Type: "file"}, "/sub/"},
		{"no extension", "/sub/page", "/sub/page", fn.FNode{Root: "/srv", Path: "/srv/sub/page.htm", Type: "file"}, "/sub/"},
		{"dir index", "/sub/", "/sub", fn.FNode{Root: "./", Path: ".//sub/index.htm", Type: "file"}, "/sub/"},
		{"dir listing", "/sub/", "/sub", fn.FNode{Root: "./", Path: ".//sub", Type: "dir"}, "/sub/"},
		{"wildcard", "/item/123/show.htm", "/item/123/show.htm", fn.FNode{Root: "./", Path: ".//item/_id/show.htm", Type: "file"}, "/item/123/"},
		{"wildcard index", "/item/123/", "/item/123", fn.FNode{Root: "./", Path: ".//item/_id/index.htm", Type: "file"}, "/item/123/"},
		{"document section", "/docs/guide/cap2", "/docs/guide/cap2", fn.FNode{Root: "./", Path: ".//docs/guide.md", Type: "document"}, "/docs/"},
		{"multihost", "/sub/page.htm", "example.com/sub/page.htm", fn.FNode{Root: "./", Path: ".//example.com/sub/page.htm", Type: "file"}, "/sub/"},
		{"multihost root", "/", "example.com", fn.FNode{Root: "./", Path: ".//example.com/index.htm", Type: "file"}, "/"},
		// SVN: Root becomes the repository, Path is relative to it.
		{"svn file", "/repo/trunk/file.md", "/repo/trunk/file.md", fn.FNode{Root: "/srv/repo", Path: "/trunk/file.md", Type: "document"}, "/repo/trunk/"},
		{"svn dir", "/repo/trunk/", "/repo/trunk", fn.FNode{Root: "/srv/repo", Path: "/trunk", Type: "dir"}, "/repo/trunk/"},
		{"svn dir no slash", "/repo/trunk", "/repo/trunk", fn.FNode{Root: "/srv/repo", Path: "/trunk", Type: "dir"}, "/repo/trunk/"},
		// Repository directory with a readme.* or index.*: the node is that file.
		{"repo readme dir", "/repo/trunk/methods", "/repo/trunk/methods", fn.FNode{Root: "/srv/repo", Path: "/methods/README.md", Type: "document"}, "/repo/trunk/methods/"},
		{"repo readme dir slash", "/repo/trunk/methods/", "/repo/trunk/methods", fn.FNode{Root: "/srv/repo", Path: "/methods/README.md", Type: "document"}, "/repo/trunk/methods/"},
		{"repo index dir at rev", "/repo/trunk/methods@42", "/repo/trunk/methods@42", fn.FNode{Root: "/srv/repo", Path: "/methods/index.html", Type: "file"}, "/repo/trunk/methods@42/"},
		{"repo readme itself", "/repo/trunk/methods/README.md", "/repo/trunk/methods/README.md", fn.FNode{Root: "/srv/repo", Path: "/methods/README.md", Type: "document"}, "/repo/trunk/methods/"},
		{"repo readme itself at rev", "/repo/trunk/methods/README.md@42", "/repo/trunk/methods/README.md@42", fn.FNode{Root: "/srv/repo", Path: "/methods/README.md", Type: "document"}, "/repo/trunk/methods/"},
		// Older fn: SVN directory with a readme.* typed document_dir, Path the directory.
		{"svn readme dir", "/repo/trunk/methods", "/repo/trunk/methods", fn.FNode{Root: "/srv/repo", Path: "/methods", Type: "document_dir"}, "/repo/trunk/methods/"},
		{"svn readme dir slash", "/repo/trunk/methods/", "/repo/trunk/methods", fn.FNode{Root: "/srv/repo", Path: "/methods", Type: "document_dir"}, "/repo/trunk/methods/"},
	}
	for _, c := range cases {
		f := c.f
		if got := urlBase(c.url, c.reqPath, &f); got != c.want {
			t.Errorf("%s: urlBase(%q) = %q, want %q", c.name, c.url, got, c.want)
		}
	}
}
