package gosqlctx

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/rveen/ogdl/v2"
)

// tplDriver answers every query with one row: db (the DSN) and args (the
// arguments joined by '|'). Exec records the statement and its arguments.
type tplDriver struct{}
type tplConn struct{ dsn string }
type tplStmt struct {
	c *tplConn
	q string
}
type tplRows struct {
	vals []driver.Value
	done bool
}

var (
	execMu   sync.Mutex
	lastExec string
)

func init() { sql.Register("gosqlctxfake", tplDriver{}) }

func (tplDriver) Open(dsn string) (driver.Conn, error) { return &tplConn{dsn}, nil }
func (c *tplConn) Prepare(q string) (driver.Stmt, error) { return &tplStmt{c, q}, nil }
func (c *tplConn) Close() error                          { return nil }
func (c *tplConn) Begin() (driver.Tx, error)             { return nil, errors.New("no tx") }
func (s *tplStmt) Close() error                          { return nil }
func (s *tplStmt) NumInput() int                         { return -1 }
func (s *tplStmt) Exec(a []driver.Value) (driver.Result, error) {
	execMu.Lock()
	lastExec = fmt.Sprintf("%s %q", s.q, a)
	execMu.Unlock()
	return driver.RowsAffected(1), nil
}
func (s *tplStmt) Query(a []driver.Value) (driver.Rows, error) {
	var ss []string
	for _, v := range a {
		ss = append(ss, fmt.Sprint(v))
	}
	return &tplRows{vals: []driver.Value{s.c.dsn, strings.Join(ss, "|")}}, nil
}
func (r *tplRows) Columns() []string { return []string{"db", "args"} }
func (r *tplRows) Close() error      { return nil }
func (r *tplRows) Next(dest []driver.Value) error {
	if r.done {
		return io.EOF
	}
	r.done = true
	copy(dest, r.vals)
	return nil
}

func parse(t *testing.T, s string) *ogdl.Node {
	t.Helper()
	g, err := ogdl.ParseV1(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// render processes a v1 template, as gserver does for .htm pages, with the
// sql object from the factory and the request data R.
func render(t *testing.T, cfg, r, tpl string) string {
	t.Helper()
	ctx := ogdl.New(nil)
	ctx.Set("sql", factory(parse(t, cfg)))
	ctx.Set("R", parse(t, r))
	tp, err := ogdl.ParseTemplateV1(tpl)
	if err != nil {
		t.Fatal(err)
	}
	out, err := tp.Process(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

const cfg = `
sql
  mahle
    driver gosqlctxfake
    dsn "mahle-dsn"
    write
`

func TestTemplateCalls(t *testing.T) {
	// Variadic arguments built with string concatenation, as in cdb's search.
	got := render(t, cfg, "q \"O'Brien\"\n",
		`$(q=sql.mahle.Rows("select ?, ?", "%"+R.q+"%", R.q))$q.n $for(c,q.rows)$c.db:$c.args$end`)
	if got != "1 mahle-dsn:%O'Brien%|O'Brien" {
		t.Errorf("Rows from template = %q", got)
	}

	// The deprecated form still works.
	got = render(t, cfg, "q x\n",
		`$(q=sql.Query2("mahle", "select ?", R.q))$for(c,q.rows)$c.args$end`)
	if got != "x" {
		t.Errorf("Query2 from template = %q", got)
	}

	// A code that looks like a number keeps its leading zero.
	got = render(t, cfg, "code 0153463A00\n",
		`$(p=sql.mahle.Row("select ?", R.code))$p.args`)
	if got != "0153463A00" {
		t.Errorf("code argument = %q", got)
	}

	// Exec: the template's statement, the request's values as arguments.
	render(t, cfg, "code C-1\ntext \"it's ok\"\n",
		`$sql.mahle.Exec("insert into PartNotes (code, text) values (?, ?)", R.code, R.text)`)
	execMu.Lock()
	defer execMu.Unlock()
	if lastExec != "insert into PartNotes (code, text) values (?, ?) [\"C-1\" \"it's ok\"]" {
		t.Errorf("Exec from template: %s", lastExec)
	}
}

func TestFactoryKeepsInstance(t *testing.T) {
	a := factory(parse(t, cfg))
	b := factory(nil)
	if a != b {
		t.Error("factory made a new object on reinstall; pools would leak")
	}
}
