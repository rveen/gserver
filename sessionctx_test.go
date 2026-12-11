package gserver

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/rveen/golib/gosql"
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

// binder is a ContextBinder that records the context it is bound to.
type binder struct{ ctx context.Context }

func (b *binder) WithContext(ctx context.Context) any { return &binder{ctx: ctx} }

// Graph binds the ContextBinder values of its copy to the request's context,
// at any depth, and leaves the server context's values as they are.
func TestGraphBindsContext(t *testing.T) {
	shared := &binder{}
	parent := ogdl.New(nil)
	parent.Set("sql", shared)
	parent.Set("deep.sql", shared)
	parent.Set("plain", "x")

	type key struct{}
	ctx := context.WithValue(context.Background(), key{}, "request")
	sc := newSessionContext(parent)
	sc.Ctx = ctx
	g := sc.Graph()

	for _, path := range [][]string{{"sql"}, {"deep", "sql"}} {
		b, ok := value(g, path...).(*binder)
		if !ok || b == shared || b.ctx != ctx {
			t.Errorf("%v: not bound to the request: %#v", path, value(g, path...))
		}
		if value(parent, path...) != shared {
			t.Errorf("%v: the server context's value changed", path)
		}
	}
	if g.Node("plain").String() != "x" {
		t.Error("plain value changed")
	}

	// Without a request context nothing is bound.
	if value(newSessionContext(parent).Graph(), "sql") != shared {
		t.Error("bound without a context")
	}
}

// value is the data of the first child of the node at names, below g.
func value(g *ogdl.Node, names ...string) any {
	for _, n := range names {
		if g = g.Node(n); g == nil {
			return nil
		}
	}
	if len(g.Out) == 0 {
		return nil
	}
	return g.Out[0].Data
}

// $sql, gosql's Conns, is bound to the request in its copy of the context.
func TestGraphBindsSql(t *testing.T) {
	parent := ogdl.New(nil)
	parent.Set("sql", gosql.NewConns(nil))
	sc := newSessionContext(parent)
	sc.Ctx = context.Background()
	if _, ok := value(sc.Graph(), "sql").(*gosql.BoundConns); !ok {
		t.Errorf("$sql in a request is %T, want *gosql.BoundConns", value(sc.Graph(), "sql"))
	}
	if _, ok := value(parent, "sql").(*gosql.Conns); !ok {
		t.Error("the server context's $sql changed")
	}
}
