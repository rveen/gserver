// Package gosqlctx registers golib/gosql under the "sql" context name.
// Blank import it in main.go to enable: import _ ".../context/plugins/gosqlctx"
//
// The object is a *gosql.Conns built from the `sql` section of the server
// configuration (.conf/config.ogdl): named connection pools, opened on first
// use and shared by all requests. Templates name the connection in each call
// and pass values as arguments for the ? placeholders:
//
//	$(q=sql.Query2("mahle", "select * from T where Code = ?", R.code))
//	$sql.Exec("mahle", R)
//
// See gosql.Conns for the configuration and for what Exec accepts.
package gosqlctx

import (
	"sync"

	"github.com/rveen/golib/gosql"
	"github.com/rveen/gserver/v3/context/ctxreg"
	"github.com/rveen/ogdl/v2"
)

var (
	mu    sync.Mutex
	conns *gosql.Conns
)

func init() {
	ctxreg.Register("sql", factory)
}

// factory is called whenever the server (re)installs its contexts. It returns
// the same *gosql.Conns each time and only reconfigures it, so that reloads
// keep the open pools instead of leaking them.
func factory(cfg *ogdl.Node) any {
	var section *ogdl.Node
	if cfg != nil {
		section = cfg.Node("sql")
	}

	mu.Lock()
	defer mu.Unlock()
	if conns == nil {
		conns = gosql.NewConns(section)
	} else {
		conns.Configure(section)
	}
	return conns
}
