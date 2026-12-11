package gserver

import (
	"os"
	"sync"
	"testing"

	"github.com/rveen/ogdl/v2"
)

// render processes tpl with a request context over parent for user.
func renderAs(t *testing.T, parent *ogdl.Node, user, tpl string) string {
	t.Helper()
	sc := newSessionContext(parent)
	sc.Set("user", user)
	tp, err := ogdl.ParseTemplateV1(tpl)
	if err != nil {
		t.Fatal(err)
	}
	out, err := tp.Process(sc.Graph())
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A template's assignments stay in its request: at the top level, below a
// shared entry (an existing node and a new one) and through a loop variable.
func TestGraphWritesStayInRequest(t *testing.T) {
	parent := ogdl.FromString("brand\n  name Intranet\n  color red\nlist\n  a\n  b\n")
	before := parent.Text()

	for tpl, want := range map[string]string{
		`$(q="alice")$q`:                        "alice",
		`$(brand.name=user)$brand.name`:         "alice",
		`$(brand.secret="alice")$brand.secret`:  "alice",
		`$for(x,list)$(x.mark=user)$end$list.a`: "",
	} {
		if got := renderAs(t, parent, "alice", tpl); want != "" && got != want {
			t.Errorf("alice: %s = %q, want %q", tpl, got, want)
		}
	}
	if got := renderAs(t, parent, "bob", `[$q][$brand.name][$brand.secret][$list.a.mark]`); got != "[][Intranet][][]" {
		t.Errorf("bob sees %q", got)
	}
	if parent.Text() != before {
		t.Errorf("shared context changed:\n%s\nwas\n%s", parent.Text(), before)
	}
}

// Concurrent requests writing below a shared entry do not race (go test -race).
func TestGraphConcurrentWrites(t *testing.T) {
	parent := ogdl.FromString("brand\n  name Intranet\n")
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(user string) {
			defer wg.Done()
			if got := renderAs(t, parent, user, `$(brand.name=user)$brand.name`); got != user {
				t.Errorf("%s got %q", user, got)
			}
		}(string(rune('a' + i%26)))
	}
	wg.Wait()
}

// BenchmarkGraph measures Graph over the intranet's context, when it is there.
func BenchmarkGraph(b *testing.B) {
	src, err := os.ReadFile("../../trukeio/intranet/site/.conf/context.ogdl")
	if err != nil {
		b.Skip("no intranet context:", err)
	}
	parent := ogdl.FromString(string(src))
	sc := newSessionContext(parent)
	sc.Set("user", "u")
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sc.Graph()
	}
}
