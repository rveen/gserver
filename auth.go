package gserver

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/rveen/ogdl/v2"
)

// auth.go: the login methods of the login form.
//
// A login method is a named Authenticator. The methods come from, in order of
// precedence: Options.LoginMethods (code), Options.CheckPassword (code), the
// `login` section of .conf/config.ogdl, and finally Options.UserDB (-userdb),
// the single method of gserver before login methods existed.
//
//	login
//	  message_failed "Wrong user name or password"
//	  max_failures 5
//	  lockout 300
//	  galileo
//	    type htaccess
//	    label "Galileo / SVN"
//	    file ../htpasswd
//	  company
//	    type ldap            # needs the blank import of auth/ldapauth
//	    label "Windows"
//	    url ldaps://dc.example.com:636
//
// The login form names the method in the field LoginMethod. Without it, the
// methods are tried in the order they are configured.

// Authenticator checks a user name and password.
//
// On success it returns the canonical user name: the one the session, the
// userid cookie and the ACL use. It returns ErrBadCredentials (possibly
// wrapped) when the user name or password is wrong, and any other error when
// it could not check them (a server that is down, a missing file).
type Authenticator interface {
	Authenticate(ctx context.Context, user, pass string) (string, error)
}

// AuthFunc adapts a function to an Authenticator.
type AuthFunc func(ctx context.Context, user, pass string) (string, error)

func (f AuthFunc) Authenticate(ctx context.Context, user, pass string) (string, error) {
	return f(ctx, user, pass)
}

// ErrBadCredentials is the error of an Authenticator that rejects the user
// name or the password.
var ErrBadCredentials = errors.New("wrong user name or password")

// LoginMethod is one way of logging in.
type LoginMethod struct {
	Name  string // what the form sends as LoginMethod; unique
	Label string // shown in the login form; default Name
	Type  string // the authenticator type, informational

	// Hidden methods are accepted but not offered in loginMethods (the
	// template context value the login form is made from).
	Hidden bool

	// Lowercase lowercases the canonical user name; UserPrefix is put before
	// it. Both apply after Auth succeeds.
	Lowercase  bool
	UserPrefix string

	Auth Authenticator
}

// AuthFactory makes the Authenticator of a login method of a given type from
// its node in the `login` section. name is the method's name, srv the server
// being opened (its UserDb, for example, is set by the build after Open, so
// read it at login time, not here).
//
// A factory should reject keys it does not know with CheckKeys.
type AuthFactory func(name string, cfg *ogdl.Node, srv *Server) (Authenticator, error)

var (
	authTypesMu sync.RWMutex
	authTypes   = map[string]AuthFactory{}
)

// RegisterAuthType makes typ usable as the `type` of a login method. Packages
// providing a type call it from init, so that a blank import enables the type.
// Registering a type twice panics.
func RegisterAuthType(typ string, f AuthFactory) {
	authTypesMu.Lock()
	defer authTypesMu.Unlock()
	if _, dup := authTypes[typ]; dup {
		panic("gserver: login method type registered twice: " + typ)
	}
	authTypes[typ] = f
}

func authFactory(typ string) (AuthFactory, bool) {
	authTypesMu.RLock()
	defer authTypesMu.RUnlock()
	f, ok := authTypes[typ]
	return f, ok
}

// AuthTypes returns the registered login method types, sorted.
func AuthTypes() []string {
	authTypesMu.RLock()
	defer authTypesMu.RUnlock()
	var s []string
	for k := range authTypes {
		s = append(s, k)
	}
	sort.Strings(s)
	return s
}

// commonMethodKeys are the keys every login method accepts; gserver handles
// them, not the factory.
var commonMethodKeys = []string{"type", "label", "hidden", "lowercase", "user_prefix"}

// CheckKeys returns an error naming the first child of cfg that is neither in
// allowed nor one of the keys common to every login method (type, label,
// hidden, lowercase, user_prefix). Comment lines are skipped.
func CheckKeys(cfg *ogdl.Node, allowed ...string) error {
	if cfg == nil {
		return nil
	}
	ok := map[string]bool{}
	for _, k := range commonMethodKeys {
		ok[k] = true
	}
	for _, k := range allowed {
		ok[k] = true
	}
	for _, n := range cfg.Out {
		k := n.ThisString()
		if k == "" || k[0] == '#' {
			continue
		}
		if !ok[k] {
			return fmt.Errorf("unknown key %s", k)
		}
	}
	return nil
}

// ConfigDuration reads a duration given either in whole seconds ("10") or as
// a Go duration ("10s", "1m30s"). An absent or empty node gives def.
func ConfigDuration(n *ogdl.Node, def time.Duration) (time.Duration, error) {
	s := strings.TrimSpace(n.String())
	if s == "" {
		return def, nil
	}
	if i, err := strconv.Atoi(s); err == nil {
		return time.Duration(i) * time.Second, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("invalid duration %q: want seconds or a duration such as 10s", s)
	}
	return d, nil
}

// ConfigBool reads a boolean ("true", "false", "1", "0", ...). An absent or
// empty node gives def.
func ConfigBool(n *ogdl.Node, def bool) (bool, error) {
	s := strings.TrimSpace(n.String())
	if s == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(s)
	if err != nil {
		return false, fmt.Errorf("invalid boolean %q", s)
	}
	return b, nil
}

// Defaults of the `login` section.
const (
	DefaultLoginFailedMessage      = "Wrong user name or password"
	DefaultLoginLockedMessage      = "Too many failed attempts, try again later"
	DefaultLoginUnavailableMessage = "The login service is not available, try again later"
	DefaultLoginMaxFailures        = 5
	DefaultLoginLockout            = 5 * time.Minute
)

// loginKeys are the keys of the `login` section that are settings, not
// methods.
var loginKeys = map[string]bool{
	"message_failed":      true,
	"message_locked":      true,
	"message_unavailable": true,
	"max_failures":        true,
	"lockout":             true,
}

// loginSettings are the settings of the `login` section.
type loginSettings struct {
	failedMessage  string
	lockedMessage  string
	unavailMessage string
	maxFailures    int           // failures of one user (or 4x of one address) before a lockout; 0: no lockout
	lockout        time.Duration // how long a lockout lasts
}

// parseLoginSection reads the `login` section of config: its settings, and its
// methods (nil if it has none).
func parseLoginSection(config *ogdl.Node, srv *Server) (loginSettings, []LoginMethod, error) {

	ls := loginSettings{
		failedMessage:  DefaultLoginFailedMessage,
		lockedMessage:  DefaultLoginLockedMessage,
		unavailMessage: DefaultLoginUnavailableMessage,
		maxFailures:    DefaultLoginMaxFailures,
		lockout:        DefaultLoginLockout,
	}

	sec := config.Lookup("login")
	if sec == nil {
		return ls, nil, nil
	}

	var methods []LoginMethod
	seen := map[string]bool{}

	for _, n := range sec.Out {
		key := n.ThisString()
		if key == "" || key[0] == '#' {
			continue
		}

		if loginKeys[key] {
			var err error
			switch key {
			case "message_failed":
				ls.failedMessage = n.String()
			case "message_locked":
				ls.lockedMessage = n.String()
			case "message_unavailable":
				ls.unavailMessage = n.String()
			case "max_failures":
				ls.maxFailures, err = strconv.Atoi(strings.TrimSpace(n.String()))
				if err == nil && ls.maxFailures < 0 {
					err = errors.New("must not be negative")
				}
			case "lockout":
				ls.lockout, err = ConfigDuration(n, DefaultLoginLockout)
			}
			if err != nil {
				return ls, nil, fmt.Errorf("login.%s: %v", key, err)
			}
			continue
		}

		// Any other key is a method.
		m, err := parseLoginMethod(key, n, srv)
		if err != nil {
			return ls, nil, fmt.Errorf("login.%s: %w", key, err)
		}
		if seen[m.Name] {
			return ls, nil, fmt.Errorf("login.%s: method defined twice", key)
		}
		seen[m.Name] = true
		methods = append(methods, m)
	}

	return ls, methods, nil
}

func parseLoginMethod(name string, n *ogdl.Node, srv *Server) (LoginMethod, error) {

	m := LoginMethod{Name: name}

	if !validMethodName(name) {
		return m, fmt.Errorf("invalid method name: use letters, digits, '-' and '_'")
	}

	m.Type = strings.TrimSpace(n.Lookup("type").String())
	if m.Type == "" {
		if n.Len() == 0 {
			return m, fmt.Errorf("unknown setting (a method needs a type)")
		}
		return m, fmt.Errorf("missing type")
	}
	f, ok := authFactory(m.Type)
	if !ok {
		return m, fmt.Errorf("unknown type %q (known: %s; ldap needs a blank import of github.com/rveen/gserver/v3/auth/ldapauth)", m.Type, strings.Join(AuthTypes(), ", "))
	}

	m.Label = n.Lookup("label").String()
	if m.Label == "" {
		m.Label = name
	}
	var err error
	if m.Hidden, err = ConfigBool(n.Lookup("hidden"), false); err != nil {
		return m, fmt.Errorf("hidden: %v", err)
	}
	if m.Lowercase, err = ConfigBool(n.Lookup("lowercase"), false); err != nil {
		return m, fmt.Errorf("lowercase: %v", err)
	}
	m.UserPrefix = n.Lookup("user_prefix").String()

	if m.Auth, err = f(name, n, srv); err != nil {
		return m, err
	}
	return m, nil
}

func validMethodName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return false
		}
	}
	return true
}

// legacyLoginMethods are the methods of a server without a `login` section:
// CheckPassword if set, else the one selected by userdb.
func legacyLoginMethods(userdb string, srv *Server) []LoginMethod {

	if srv.CheckPassword != nil {
		check := srv.CheckPassword
		return []LoginMethod{{
			Name: "custom", Label: "custom", Type: "func",
			Auth: AuthFunc(func(_ context.Context, user, pass string) (string, error) {
				if check(user, pass) {
					return user, nil
				}
				return "", ErrBadCredentials
			}),
		}}
	}

	switch userdb {
	case "sql", "sqlite":
		return []LoginMethod{{Name: "sql", Label: "sql", Type: "sql", Auth: &sqlAuth{srv: srv, table: "users", userCol: "user", passCol: "passwd"}}}
	case "htaccess", "":
		return []LoginMethod{{Name: "htaccess", Label: "htaccess", Type: "htaccess", Auth: newHtaccessAuth(DefaultHtpasswdFile)}}
	}
	return nil
}

// setupLogin sets srv.LoginMethods and the login settings from o and the
// server's config. Called by Open.
func (srv *Server) setupLogin(o Options) error {

	ls, methods, err := parseLoginSection(srv.Config, srv)
	if err != nil {
		return fmt.Errorf("config.ogdl: %w", err)
	}
	srv.login = ls

	switch {
	case len(o.LoginMethods) > 0:
		if len(methods) > 0 {
			log.Println("login: Options.LoginMethods set; the methods of the login section are ignored")
		}
		methods = o.LoginMethods
	case o.CheckPassword != nil:
		if len(methods) > 0 {
			log.Println("login: CheckPassword set; the methods of the login section are ignored")
		}
		methods = legacyLoginMethods("", srv)
	case len(methods) > 0:
		if o.UserDB != "" && o.UserDB != DefaultUserDB {
			log.Printf("login: the login section of config.ogdl is used; userdb %s is ignored", o.UserDB)
		}
	default:
		methods = legacyLoginMethods(o.UserDB, srv)
	}

	seen := map[string]bool{}
	for _, m := range methods {
		if m.Auth == nil || m.Name == "" {
			return fmt.Errorf("login method %q: needs a name and an Authenticator", m.Name)
		}
		if seen[m.Name] {
			return fmt.Errorf("login method %q defined twice", m.Name)
		}
		seen[m.Name] = true
	}

	srv.LoginMethods = methods
	for _, m := range methods {
		log.Printf("login method %s: type %s, label %q, hidden %v", m.Name, m.Type, m.Label, m.Hidden)
	}
	return nil
}

// loginMethods returns the server's methods, or the legacy ones of userdb for
// a server not made by Open.
func (srv *Server) loginMethods(userdb string) []LoginMethod {
	if len(srv.LoginMethods) > 0 {
		return srv.LoginMethods
	}
	return legacyLoginMethods(userdb, srv)
}

// loginSettings returns the server's login settings, with the defaults for a
// server not made by Open.
func (srv *Server) loginSettings() loginSettings {
	if srv.login.failedMessage == "" {
		ls, _, _ := parseLoginSection(ogdl.New(nil), srv)
		return ls
	}
	return srv.login
}

// errLocked is returned by authenticate when the user or the address is
// locked out after too many failures.
var errLocked = errors.New("too many failed login attempts")

// errUnavailable is returned by authenticate when no method could check the
// password (all of them failed with an error other than ErrBadCredentials).
var errUnavailable = errors.New("login service not available")

// authenticate checks user and pass with the method named method, or with
// each method in order when method is empty. It returns the canonical user
// name and the name of the method that accepted it.
func (srv *Server) authenticate(ctx context.Context, methods []LoginMethod, method, user, pass, addr string) (string, string, error) {

	user = strings.TrimSpace(user)
	if user == "" || pass == "" || len(user) > 256 || len(pass) > 1024 || hasControl(user) {
		return "", "", ErrBadCredentials
	}

	ls := srv.loginSettings()
	th := &srv.throttle
	uKey, aKey := "u:"+strings.ToLower(user), "a:"+addrHost(addr)
	if ls.maxFailures > 0 && (th.locked(uKey, ls.maxFailures) || th.locked(aKey, 4*ls.maxFailures)) {
		return "", "", errLocked
	}

	var try []LoginMethod
	if method != "" {
		for _, m := range methods {
			if m.Name == method {
				try = []LoginMethod{m}
				break
			}
		}
		if try == nil {
			log.Printf("login failed: user %q from %s: unknown login method %q", user, addr, method)
			return "", "", ErrBadCredentials
		}
	} else {
		try = methods
	}

	rejected := false
	for _, m := range try {
		canon, err := m.Auth.Authenticate(ctx, user, pass)
		if err == nil {
			canon = strings.TrimSpace(canon)
			if canon == "" || hasControl(canon) {
				log.Printf("login method %s: invalid user name %q returned for %q", m.Name, canon, user)
				continue
			}
			if m.Lowercase {
				canon = strings.ToLower(canon)
			}
			canon = m.UserPrefix + canon
			th.reset(uKey)
			log.Printf("login ok: user %q as %q, method %s, from %s", user, canon, m.Name, addr)
			return canon, m.Name, nil
		}
		if errors.Is(err, ErrBadCredentials) {
			rejected = true
			log.Printf("login method %s: user %q rejected: %v", m.Name, user, err)
		} else {
			log.Printf("login method %s: user %q not checked: %v", m.Name, user, err)
		}
	}

	if !rejected {
		// Nothing said the password is wrong: not a failure to count.
		log.Printf("login failed: user %q from %s: no login method could check the password", user, addr)
		return "", "", errUnavailable
	}
	if ls.maxFailures > 0 {
		th.fail(uKey, ls.lockout)
		th.fail(aKey, ls.lockout)
	}
	log.Printf("login failed: user %q from %s", user, addr)
	return "", "", ErrBadCredentials
}

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// addrHost strips the port of a host:port address.
func addrHost(addr string) string {
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return addr
}

// throttle counts login failures per key (user name, client address) within a
// window; past a limit the key is locked until the window ends. It protects
// the backends (an AD account locks after a few wrong passwords) and slows
// down password guessing.
type throttle struct {
	mu sync.Mutex
	m  map[string]*failures
}

type failures struct {
	n     int
	until time.Time // the window: failures are forgotten after it
}

const maxThrottleEntries = 100000

func (t *throttle) locked(key string, max int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	f := t.m[key]
	if f == nil {
		return false
	}
	if time.Now().After(f.until) {
		delete(t.m, key)
		return false
	}
	return f.n >= max
}

func (t *throttle) fail(key string, window time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	if t.m == nil {
		t.m = map[string]*failures{}
	}
	if len(t.m) >= maxThrottleEntries {
		for k, f := range t.m {
			if now.After(f.until) {
				delete(t.m, k)
			}
		}
		if len(t.m) >= maxThrottleEntries {
			t.m = map[string]*failures{}
		}
	}
	f := t.m[key]
	if f == nil || now.After(f.until) {
		f = &failures{}
		t.m[key] = f
	}
	f.n++
	f.until = now.Add(window)
}

func (t *throttle) reset(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.m, key)
}

// loginMethodsNode is the template context value loginMethods: a list of the
// methods that are not hidden, each with name, label and type.
func (srv *Server) loginMethodsNode() *ogdl.Node {
	lm := ogdl.New("loginMethods")
	for _, m := range srv.loginMethods(srv.UserDB) {
		if m.Hidden {
			continue
		}
		e := lm.Add("-")
		e.Set("name", m.Name)
		e.Set("label", m.Label)
		e.Set("type", m.Type)
	}
	return lm
}
