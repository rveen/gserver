package gserver

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/rveen/golib/fn"
	"github.com/rveen/gserver/v3/session"
	"github.com/rveen/ogdl/v2"
)

type login interface {
	Auth(r *http.Request, s *Server) (string, error)
	AuthByCookie(r *http.Request) string
	SetCookie(w http.ResponseWriter, user string)
}

type contextService interface {
	GlobalContext(*Server)
}

type domainConfig interface {
	GetConfig(*ogdl.Node, string, int) *ogdl.Node
}

type Server struct {
	Host           string
	Hosts          []string
	Config         *ogdl.Node
	HostContexts   map[string]*ogdl.Node
	Context        *ogdl.Node
	Root           *fn.FNode
	DocRoot        string
	UploadDir      string
	DefaultUser    string
	UserDb         *sql.DB
	MaxSessions    int
	SessionTimeout time.Duration
	Plugins        []string
	Login          login
	ContextService contextService
	DomainConfig   domainConfig
	Templates      map[string]*ogdl.Template
	Multi          bool
	ContextMu      sync.RWMutex

	// Timeout is the HTTP read and write timeout of Serve (default 10s).
	Timeout time.Duration

	// UserDB is the password check of the login form: "htaccess" or "sql".
	// CheckPassword, when set, replaces it. Both are only used when
	// LoginMethods is empty, as in a server not made by Open.
	UserDB        string
	CheckPassword func(user, pass string) bool

	// LoginMethods are the ways of logging in, set by Open (see auth.go).
	LoginMethods []LoginMethod

	login    loginSettings
	throttle throttle

	// DocFilter post-processes the HTML of DOCV, DocLinksV and docPartV for
	// a logged-in user (Options.DocFilter).
	DocFilter func(html, user string) string

	assets  *Assets
	mu      sync.Mutex // guards server and stopped
	server  *http.Server
	stopped bool
}

func NewWithConfig(host string, config, context *ogdl.Node) (*Server, error) {

	srv := Server{}

	// DocRoot has to end with a slash
	srv.DocRoot = "./"

	// UploadDir has to end with a slash
	srv.UploadDir = "files/"

	// Default host
	srv.Host = host

	// Server configuration
	srv.Config = config

	// Base context
	srv.Context = context

	// Preload templates
	tpls := srv.Config.Lookup("templates")
	srv.Templates = make(map[string]*ogdl.Template)
	if tpls.Len() > 0 {
		for _, tpl := range tpls.Out {
			t, err := ogdl.ParseTemplateV1(tpl.String())
			if err != nil {
				return nil, fmt.Errorf("config: template %s: %w", tpl.ThisString(), err)
			}
			srv.Templates[tpl.ThisString()] = t
			log.Printf("Template configured for %s\n", tpl.ThisString())
		}
	}

	srv.registerRemoteFunctions()

	srv.Hosts = append(srv.Hosts, srv.Host)

	// Default Auth
	// srv.Login = LoginService{}

	// Default context builder
	srv.ContextService = nil

	// Session manager
	srv.InitSessions()

	return &srv, nil

}

// InitSessions installs the global session manager. It discards every stored
// session, so it must only be called at startup.
func (srv *Server) InitSessions() {
	srv.MaxSessions = 100000
	srv.SessionTimeout = 30 * time.Minute
	session.Init(session.Options{
		AllowHTTP:    true,
		CookieMaxAge: time.Hour * 24 * 90,
		MaxSessions:  srv.MaxSessions,
	})
}

// SetMaxSessions caps the number of concurrently stored sessions. Sessions are
// only stored for authenticated users, so this bounds concurrent logins; past
// the cap the least recently used session is evicted. 0 means unlimited.
func (srv *Server) SetMaxSessions(n int) {
	srv.MaxSessions = n
	session.SetMaxSessions(n)
}

// New prepares a Server{} structure initialized with
// configuration information and a base context that will be
// the initial context of each request.
func New(host string) (*Server, error) {

	// Server configuration file (optional)
	config, err := readOgdl(os.DirFS("."), ".conf/config.ogdl")
	if err != nil {
		return nil, err
	}

	// Base context for templates (optional)
	context, err := readOgdl(os.DirFS("."), ".conf/context.ogdl")
	if err != nil {
		return nil, err
	}

	return NewWithConfig(host, config, context)
}

// New prepares a Server{} structure initialized with
// configuration information and a base context that will be
// the initial context of each request.
func NewMulti() (*Server, error) {

	srv := Server{}
	srv.Multi = true

	// DocRoot has to end with a slash
	srv.DocRoot = "./"

	// UploadDir has to end with a slash
	srv.UploadDir = "files/"

	// Default host
	srv.Host = ":80"

	// Server configuration file (optional)
	srv.Config = ogdl.FromFile(".conf/config.ogdl")
	if srv.Config == nil {
		srv.Config = ogdl.New(nil)
	}

	// Base context for templates
	// Each host gets its own
	files, _ := os.ReadDir(".")
	srv.HostContexts = make(map[string]*ogdl.Node)

	for _, f := range files {

		// make sure 'file' and other similar entries are filtered out
		if f.Name()[0] == '.' || f.Name()[0] == '_' || !strings.Contains(f.Name(), ".") {
			continue
		}
		fi, err := os.Stat(f.Name())
		if err != nil {
			continue
		}

		if !fi.IsDir() {
			continue
		}

		hctx, err := readOgdl(os.DirFS(f.Name()), ".conf/context.ogdl")
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			// v1 read a malformed file as an empty or partial context.
			log.Println("host", f.Name(), ":", err)
		}
		srv.HostContexts[f.Name()] = hctx
		log.Println("context loaded for host", f.Name())

		srv.Hosts = append(srv.Hosts, f.Name())
	}

	// Preload templates
	tpls := srv.Config.Lookup("templates")
	srv.Templates = make(map[string]*ogdl.Template)
	if tpls.Len() > 0 {
		for _, tpl := range tpls.Out {
			t, err := ogdl.ParseTemplateV1(tpl.String())
			if err != nil {
				return nil, fmt.Errorf("config: template %s: %w", tpl.ThisString(), err)
			}
			srv.Templates[tpl.ThisString()] = t
		}
	}

	srv.registerRemoteFunctions()

	// Default Auth
	// srv.Login = LoginService{}

	// Default context builder
	srv.ContextService = nil

	// Session manager
	srv.InitSessions()

	return &srv, nil
}

// WatchContext watches the given context.ogdl file and reloads srv.Context
// whenever the file is written or replaced. Intended to be run as a goroutine.
func (srv *Server) WatchContext(path string) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		log.Println("fsnotify: cannot create watcher:", err)
		return
	}
	defer watcher.Close()

	if err := watcher.Add(path); err != nil {
		log.Println("fsnotify: cannot watch", path, ":", err)
		return
	}
	log.Println("watching", path)

	for {
		select {
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			if event.Has(fsnotify.Write) || event.Has(fsnotify.Create) {
				newCtx := ogdl.FromFile(path)
				if newCtx == nil {
					log.Println("context reload failed: invalid file", path)
					continue
				}
				// Only the context is swapped, with the built-in functions,
				// remote functions and plugins installed into it first. Re-initialising the session
				// manager here would discard every stored session, dropping
				// the userACL cache and any pending redirect, and would reset
				// SessionTimeout to its default, undoing the -ts flag.
				srv.installInto(newCtx)
				srv.ContextMu.Lock()
				srv.Context = newCtx
				srv.ContextMu.Unlock()
				if srv.ContextService != nil {
					srv.ContextService.GlobalContext(srv)
				}
				log.Println("context reloaded from", path)
			}
		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			log.Println("fsnotify error:", err)
		}
	}
}
