package gserver

import (
	"fmt"
	"html"
	"log"
	"mime"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/chmike/securecookie"
	"github.com/rveen/golib/fn"
	"github.com/rveen/gserver/v3/session"
	"github.com/rveen/ogdl/v2"
)

type Request struct {
	HttpRequest *http.Request
	User        string
	Context     *ogdl.Node
	Params      *ogdl.Node
	Path        string
	File        *fn.FNode
	Mime        string
	// Session is nil for anonymous requests: a session is only stored once a
	// user authenticates.
	Session *session.Session
}

var TplExtensions []string = []string{".htm", ".txt", ".csv", ".json", ".g", ".ogdl", ".xml", ".svg", ".ics"}

func ConvertRequest(r *http.Request, w http.ResponseWriter, host bool, srv *Server) *Request {

	rq := &Request{HttpRequest: r}

	var s *session.Session

	rq.Context, s = getSession(r, w, host, srv)
	if rq.Context == nil {
		// Could not create a new session
		return nil
	}
	rq.User = rq.Context.Lookup("user").String()
	rq.Session = s

	// Add host name in case of multihost
	if host {
		rq.Path = r.Host + "/" + r.URL.Path
	} else {
		rq.Path = r.URL.Path
	}

	rq.Path = filepath.Clean(rq.Path)

	// load a pointer to a copy: do not touch srv.Root.
	// Achtung!!: this doesn't work: rq.File = &(*srv.Root)
	f := *srv.Root
	rq.File = &f

	return rq
}

func getSession(r *http.Request, w http.ResponseWriter, host bool, srv *Server) (*ogdl.Node, *session.Session) {

	// May be nil, and that is the normal case: anonymous requests get no stored
	// session. One is created lazily below, only once an authenticated user is
	// known. See ensure().
	sess := session.Get(r)

	// Build a per-request overlay: local nodes (user, userACL, R.*) shadow the
	// shared read-only server context without copying it.
	srv.ContextMu.RLock()
	var parent *ogdl.Node
	if !host {
		parent = srv.Context
	} else {
		parent = srv.HostContexts[r.Host]
	}
	srv.ContextMu.RUnlock()

	if parent == nil {
		// Multihost with an unknown Host header: there is no context to overlay.
		log.Println("no context for host:", r.Host)
		return nil, nil
	}

	sc := newSessionContext(parent)
	sc.Ctx = r.Context()

	// ensure returns the stored session, creating and registering it on first
	// use. Only ever called once an authenticated user is known, so that an
	// anonymous flood cannot fill the session table.
	ensure := func() *session.Session {
		if sess == nil {
			sess = session.NewSession(session.SessOptions{Timeout: srv.SessionTimeout})
			session.Add(sess, w)
		}
		return sess
	}

	// Restore session-persistent scalars
	if sess != nil {
		if u, ok := sess.Attr("user").(string); ok && u != "" {
			sc.Set("user", u)
		}
		if a, ok := sess.Attr("userACL").(string); ok && a != "" {
			sc.Set("userACL", a)
		}
	}

	// Iff the userCookie is set, set 'user' to its value
	user := UserCookieValue(r)
	if user != "" && user != "-" {
		sc.Set("user", user)
		ensure().SetAttr("user", user)
	}

	// An externally-resolved identity (bearer token / trusted header) injected
	// by an upstream Authenticate middleware takes precedence over the session
	// cookie. See authbridge.go.
	if iu := userFromContext(r.Context()); iu != nil && iu.UID != "" {
		user = iu.UID
		sc.Set("user", user)
		ensure().SetAttr("user", user)
		if iu.ACL != "" {
			sc.Set("userACL", iu.ACL)
			ensure().SetAttr("userACL", iu.ACL)
		}
	}

	// If there is no user set and there is an auto-login user defined.
	// Deliberately does not touch `user` below, so an auto-login deployment
	// still allocates no session for anonymous traffic.
	u := sc.Node("user").String()
	if (u == "" || u == "nobody") && srv.DefaultUser != "" {
		sc.Set("user", srv.DefaultUser)
	}

	// Set ACL. This can be done better (also set in LoginAdapter
	// TODO move this to LoginAdapter (which is run anyway every request)
	acl := ""
	if user != "" && user != "nobody" {
		acl = sc.Get("userACL").String()
		if acl == "" {
			// A user found with an empty acl has every right, and is carried
			// as "*" (gstore.AllRights): the empty string is anonymous, and is
			// what a user that is not in the users table stays.
			var found bool
			acl, found = GetACL(user, srv)
			if found && acl == "" {
				acl = "*"
			}
			if acl != "" {
				sc.Set("userACL", acl)
				ensure().SetAttr("userACL", acl)
			}
		}
	}

	// Add request specific parameters
	data := sc.Create("R")
	ur := r.URL.Path
	if ur == "" {
		ur = "/"
	}
	data.Set("url", ur)
	data.Set("home", srv.Root.Root)

	r.ParseForm()

	// Add GET, POST, PUT parameters into context
	for k, vv := range r.Form {

		var n *ogdl.Node

		for _, v := range vv {

			v = removeControlChars(v)

			if strings.HasSuffix(k, "._ogdl") {
				k = k[0 : len(k)-6]
				g := ogdl.FromString(v)
				if n == nil {
					data.Set(k, g)
					n = data.Lookup(k)
				} else {
					n.Add(g)
				}
			} else {
				if n == nil {
					data.Set(k, v)
					n = data.Lookup(k)
				} else {
					n.Add(v)
				}
			}
		}
	}

	// Expose the HTTP method (authoritative: set after the form loop so a form
	// field named "method" cannot shadow it). Templates use R.method to gate
	// state-changing operations to POST requests.
	data.Set("method", r.Method)

	return sc.Graph(), sess
}

// Remove control characters except TAB and LN
func removeControlChars(s string) string {
	var b strings.Builder
	b.Grow(len(s))

	for _, r := range s {
		// Keep TAB (0x09) and LF (0x0A)
		if r == 0x09 || r == 0x0A {
			b.WriteRune(r)
			continue
		}

		// Filter control characters
		if (r >= 0x00 && r <= 0x1F) || (r >= 0x7F && r <= 0x9F) {
			continue
		}

		b.WriteRune(r)
	}

	return b.String()
}

// Get is a direct map from URL to file (binary content + params)
// TODO: Clean r.Path vs r.File.Path dicotomy
func (r *Request) Get() error {
	// Get the file

	var err error

	// log.Printf("URL.Path (0): %s\n", r.Path)

	if r.HttpRequest.FormValue("m") == "raw" {
		err = r.File.GetRaw(r.Path)
	} else {
		err = r.File.Get(r.Path)
	}

	if err != nil {
		return err
	}

	// Set R.urlbase (for setting <base href="$R.urlbase"> allowing relative URLs)
	data := r.Context.Node("R")
	data.Set("urlbase", urlBase(r.HttpRequest.URL.Path, r.Path, r.File))

	// Add parameters found in the file path (_token)
	for k, v := range r.File.Params {
		data.Set(k, v)
	}
	return nil
}

// urlBase returns the directory of the current URL, with a trailing slash, for
// <base href="$R.urlbase">: the URL itself when it names a directory, the
// URL's directory when it names a file.
//
// It is built from the URL, never from the filesystem path. The two differ: a
// wildcard directory matches /item/123/ with item/_id/, a multihost tree puts
// the host name in front, and an SVN node carries a repository-relative path
// under a different root. The resolved file only says how many URL segments
// make up its directory. That also keeps the base on the file's directory
// when the URL continues into it (/docs/guide/chapter2 is a section of
// docs/guide.md: the base is /docs/, so a link to img.png in the document
// works from any section).
//
// reqPath is the cleaned request path given to Get; in multihost mode it has
// the host prepended, which urlPath does not.
func urlBase(urlPath, reqPath string, f *fn.FNode) string {

	urlSegs := urlParts(urlPath)

	// The branches and tags of a Git repository (repo.git/@refs or
	// repo.git@refs): the base is the repository, so that @branch/ links to
	// a branch.
	if f.Type == "refs" && len(urlSegs) > 0 {
		last := len(urlSegs) - 1
		if urlSegs[last] == "@refs" {
			return joinBase(urlSegs[:last])
		}
		if repo, ok := strings.CutSuffix(urlSegs[last], "@refs"); ok {
			return joinBase(append(urlSegs[:last:last], repo))
		}
	}

	if strings.HasPrefix(f.Path, f.Root) {
		rel := urlParts(filepath.ToSlash(f.Path[len(f.Root):]))
		// Drop the segments reqPath has in front of the URL (the host).
		if extra := len(urlParts(reqPath)) - len(urlSegs); extra > 0 && extra <= len(rel) {
			rel = rel[extra:]
		}
		k := len(rel)
		if !isDirType(f.Type) {
			k-- // the file name
		}
		if k >= 0 && k <= len(urlSegs) {
			return joinBase(urlSegs[:k])
		}
	}

	// The node path cannot be mapped onto the URL (a Git or SVN node): take
	// the URL's own directory.
	//
	// A repository directory with an index.* or readme.* resolves to that
	// file, as on disk: the URL then names the directory, unless its last
	// segment is the file itself (with or without an @revision).
	if len(urlSegs) > 0 && isIndexName(path.Base(f.Path)) {
		last, _, _ := strings.Cut(urlSegs[len(urlSegs)-1], "@")
		if !strings.EqualFold(last, path.Base(f.Path)) {
			return joinBase(urlSegs)
		}
	}
	if isDirType(f.Type) || strings.HasSuffix(urlPath, "/") || len(urlSegs) == 0 {
		return joinBase(urlSegs)
	}
	return joinBase(urlSegs[:len(urlSegs)-1])
}

// isDirType reports whether a node of type t is a directory. Older fn typed
// a repository directory with an index "<type>_dir" (document_dir, data_dir)
// on the directory's path; fn now resolves it to the index file, as on disk.
func isDirType(t string) bool {
	return t == "dir" || strings.HasSuffix(t, "_dir")
}

// isIndexName reports whether name is a directory's index.* or readme.*.
func isIndexName(name string) bool {
	name = strings.ToLower(name)
	return strings.HasPrefix(name, "index.") || strings.HasPrefix(name, "readme.")
}

func joinBase(segs []string) string {
	if len(segs) == 0 {
		return "/"
	}
	return "/" + strings.Join(segs, "/") + "/"
}

func urlParts(p string) []string {
	var pp []string
	for _, s := range strings.Split(p, "/") {
		if s != "" && s != "." {
			pp = append(pp, s)
		}
	}
	return pp
}

// Process processes templates, remaining path fragments and sets mime the type
func (r *Request) Process(srv *Server) error {
	// Process templates
	//
	// Some types have predefined templates, some ARE templates. Predefined
	// templates are taken from the main context, while the content (this
	// path) is injected into the context so that the template can pick it up.

	// Process 'dir', 'file', 'document', 'data', 'log' or 'refs' (the
	// branches and tags of a Git repository)
	// If !raw:
	// If file, process .htm and .txt as templates
	// If dir, document or data, use corresponding template
	// When there is a readme, type is 'dir' and fn.Content is not empty

	r.Mime = ""

	if r.HttpRequest.FormValue("m") != "raw" {
		switch r.File.Type {

		case "document", "document_dir":
			r.File.Document.Context = r.Context
			r.File.Content = []byte(r.File.Document.Html())
			fallthrough
		case "dir", "data", "log", "refs":
			// log.Println("r.Process: ", r.File.Type)

			r.Context.Set("path.content", string(r.File.Content))
			r.Context.Set("path.data", r.File.Data)

			tp := r.HttpRequest.FormValue("t")
			if tp == "" {
				if strings.HasSuffix(strings.ToLower(r.File.Path), "readme.md") {
					// A directory with a readme comes back as a 'document' at
					// .../readme.md, on disk and in repositories alike; it
					// still needs its listing: the document_dir template.
					tp = "document_dir"
				} else {
					tp = r.File.Type
				}
			}

			tpl := srv.Templates[tp]
			if tpl == nil {
				// A directory with no index.* still has to answer with its
				// listing: that is the whole content of the response, and
				// without a configured template there is nothing else to
				// serve. Other types have a file behind them, so a missing
				// template is a configuration fault worth reporting.
				if r.File.Type == "dir" {
					r.File.Content = dirListing(r)
					r.Mime = "text/html"
					return nil
				}
				// Same for the branches and tags of a Git repository: no
				// site has a refs template unless it was written for it.
				if r.File.Type == "refs" {
					r.File.Content = refsListing(r)
					r.Mime = "text/html"
					return nil
				}
				return fmt.Errorf("no template configured for type %q", tp)
			}
			r.File.Content = process(tpl, r.Context, tp)
			r.Mime = "text/html"

		default: // 'file'. Check if it is a template
			if hasTplExtension(r.File.Path) {
				tpl, err := ogdl.ParseTemplateV1(string(r.File.Content))
				if err != nil {
					return fmt.Errorf("template %s: %w", r.File.Path, err)
				}

				r.Context.Set("mime", "")
				r.File.Content = process(tpl, r.Context, r.File.Path)

				// Allow templates to return arbitrary mime types
				mime := r.Context.Lookup("mime").String()
				if mime != "" {
					r.Mime = mime
					r.File.Content = r.Context.Lookup("content").Bytes()
				}
			}
		}
	} else {
		// raw content with template
		if t := r.HttpRequest.FormValue("t"); t != "" {
			tpl := srv.Templates[t]
			if tpl == nil {
				return fmt.Errorf("no template named %q", t)
			}
			r.File.Content = process(tpl, r.Context, t)
			r.Mime = "text/html"
		}
	}

	// Set Content-Type (MIME type)
	if r.Mime == "" {
		ext := filepath.Ext(r.File.Path)
		r.Mime = mime.TypeByExtension(ext)
	}

	return nil
}

// dirListing renders a directory index in the absence of a configured "dir"
// template. It is deliberately plain: a site that wants anything else supplies
// the template, which always wins.
//
// Every href is relative, which is correct only because redirectToDirectory
// has already guaranteed the URL ends in a slash.
//
// Entries beginning with '_' are omitted. Those are gserver's path variables
// (/_user resolves for any path element), not files a visitor can follow, so
// linking them would produce dead entries. Dot entries are dropped upstream,
// by fn.dir.
func dirListing(r *Request) []byte {

	var b strings.Builder

	base := r.Context.Lookup("R.url").String()
	if base == "" {
		base = "/"
	}

	b.WriteString("<!doctype html>\n<html><head><meta charset=\"utf-8\">\n")
	b.WriteString("<title>Index of " + html.EscapeString(base) + "</title>\n")
	b.WriteString("<style>body{font-family:system-ui,sans-serif;margin:2rem}" +
		"table{border-collapse:collapse}td{padding:.15rem 1.5rem .15rem 0}" +
		"td.n{text-align:right;color:#666;font-variant-numeric:tabular-nums}</style>\n")
	b.WriteString("</head><body>\n<h1>Index of " + html.EscapeString(base) + "</h1>\n<table>\n")

	if base != "/" {
		b.WriteString("<tr><td><a href=\"../\">../</a></td><td></td></tr>\n")
	}

	if r.File.Data != nil {
		for _, e := range r.File.Data.Out {
			name := e.ThisString()
			if name == "" || name[0] == '_' {
				continue
			}

			isDir := e.Lookup("type").String() == "dir"

			link := name
			label := name
			if isDir {
				link += "/"
				label += "/"
			}

			size := ""
			if !isDir {
				size = strconv.FormatInt(e.Lookup("size").Int64(0), 10)
			}

			b.WriteString("<tr><td><a href=\"" + html.EscapeString(link) + "\">" +
				html.EscapeString(label) + "</a></td><td class=\"n\">" + size + "</td></tr>\n")
		}
	}

	b.WriteString("</table>\n</body></html>\n")

	return []byte(b.String())
}

// refsListing renders the branches and tags of a Git repository (fn type
// "refs") as a plain HTML page, each linking to the repository at that branch
// or tag. It is used when the site has no refs template.
func refsListing(r *Request) []byte {

	var b strings.Builder

	base := r.Context.Lookup("R.urlbase").String()
	if base == "" {
		base = "/"
	}

	b.WriteString("<!doctype html>\n<html><head><meta charset=\"utf-8\">\n")
	b.WriteString("<title>Branches and tags of " + html.EscapeString(base) + "</title>\n")
	b.WriteString("<style>body{font-family:system-ui,sans-serif;margin:2rem}" +
		"table{border-collapse:collapse}td{padding:.15rem 1.5rem .15rem 0}" +
		"td.n{color:#666;font-variant-numeric:tabular-nums}</style>\n")
	b.WriteString("</head><body>\n<h1>Branches and tags of " + html.EscapeString(base) + "</h1>\n<table>\n")

	if r.File.Data != nil {
		for _, e := range r.File.Data.Out {
			name := e.ThisString()

			segs := strings.Split(name, "/")
			for i, s := range segs {
				segs[i] = url.PathEscape(s)
			}
			link := base + "@" + strings.Join(segs, "/") + "/"

			label := html.EscapeString(name)
			if e.Lookup("default").String() == "true" {
				label = "<b>" + label + "</b>"
			}
			rev := e.Lookup("revision").String()
			if len(rev) > 10 {
				rev = rev[:10]
			}

			// msg is HTML-escaped by fn.
			b.WriteString("<tr><td><a href=\"" + html.EscapeString(link) + "\">" + label + "</a></td>" +
				"<td>" + html.EscapeString(e.Lookup("type").String()) + "</td>" +
				"<td class=\"n\">" + html.EscapeString(rev) + "</td>" +
				"<td class=\"n\">" + html.EscapeString(e.Lookup("date").String()) + "</td>" +
				"<td>" + e.Lookup("msg").String() + "</td></tr>\n")
		}
	}

	b.WriteString("</table>\n</body></html>\n")

	return []byte(b.String())
}

func hasTplExtension(s string) bool {
	for _, v := range TplExtensions {
		if strings.HasSuffix(s, v) {
			return true
		}
	}

	return false
}

func UserCookie() *securecookie.Obj {

	// Key is configurable via SetUserCookieKey (see authbridge.go).
	userCookie := securecookie.MustNew("userid", cookieKey(), securecookie.Params{
		Path:   "/",
		MaxAge: 0,
		Secure: false, // cookie received with HTTP for testing purpose
	})
	return userCookie
}

func UserCookieValue(r *http.Request) string {

	userCookie := UserCookie()

	b, err := userCookie.GetValue(nil, r)
	if err != nil {
		return ""
	}
	return string(b)
}

func DeleteUserCookie(w http.ResponseWriter) {

	c := &http.Cookie{
		Name:     "userid",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
	}

	http.SetCookie(w, c)
}

// RedirectCookie holds the post-login destination across the login form POST.
// It is a signed cookie rather than a session attribute because /login is
// reached anonymously, and stashing it server-side would let any unauthenticated
// client fill the session table.
func RedirectCookie() *securecookie.Obj {

	return securecookie.MustNew("redirect", cookieKey(), securecookie.Params{
		Path:     "/",
		MaxAge:   600,
		HTTPOnly: true,
		Secure:   false, // cookie received with HTTP for testing purpose
	})
}

func SetRedirectCookie(w http.ResponseWriter, path string) {
	RedirectCookie().SetValue(w, []byte(path)) //nolint:errcheck
}

func RedirectCookieValue(r *http.Request) string {

	b, err := RedirectCookie().GetValue(nil, r)
	if err != nil {
		return ""
	}
	return string(b)
}

func DeleteRedirectCookie(w http.ResponseWriter) {

	c := &http.Cookie{
		Name:     "redirect",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
	}

	http.SetCookie(w, c)
}

// safeRedirect confines a post-login redirect to this host. A bare "//host"
// or an absolute URL would otherwise send the user off-site.
func safeRedirect(p string) string {
	if strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") {
		return p
	}
	return "/"
}

// process renders a template, parsed in v2's v1 mode (ParseTemplateV1): a
// failed expression renders nothing and processing goes on, as in v1. The
// errors are logged.
func process(t *ogdl.Template, ctx *ogdl.Node, name string) []byte {
	s, err := t.Process(ctx)
	if err != nil {
		log.Printf("template %s: %v", name, err)
	}
	return []byte(s)
}
