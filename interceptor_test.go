package gserver

import (
	"net/http"
	"testing"

	"github.com/rveen/golib/fn"
	"github.com/rveen/golib/fn/httphook"
)

// An interceptor that resolves a path on the root it is given must not
// change the server's shared root.
func TestInterceptorGetsACopyOfTheRoot(t *testing.T) {
	httphook.Register(func(root *fn.FNode, w http.ResponseWriter, r *http.Request, p string) bool {
		if r.URL.Path != "/interceptor-probe" {
			return false
		}
		root.Get("onlyroot.htm")
		return false
	})

	root := setupRoot(t)
	srv := newTestSrv(t, root)
	do(srv.DynamicHandler(false), "/interceptor-probe")

	if srv.Root.Path != "" || srv.Root.Type != "" || srv.Root.Content != nil {
		t.Errorf("srv.Root changed by an interceptor: path %q type %q", srv.Root.Path, srv.Root.Type)
	}
}
