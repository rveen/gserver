package gserver

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rveen/ogdl/v2"
)

// testauth: a login method type for the tests, accepting one user.
//
//	m
//	  type testauth
//	  user ana
//	  pass right
//	  canon Ana          # returned user name (default: user)
//	  broken true        # fails as if its server were down
func init() {
	RegisterAuthType("testauth", func(name string, cfg *ogdl.Node, _ *Server) (Authenticator, error) {
		if err := CheckKeys(cfg, "user", "pass", "canon", "broken"); err != nil {
			return nil, err
		}
		u, p, c := cfg.Lookup("user").String(), cfg.Lookup("pass").String(), cfg.Lookup("canon").String()
		broken, _ := ConfigBool(cfg.Lookup("broken"), false)
		if c == "" {
			c = u
		}
		return AuthFunc(func(_ context.Context, user, pass string) (string, error) {
			if broken {
				return "", errors.New("server down")
			}
			if user == u && pass == p {
				return c, nil
			}
			return "", ErrBadCredentials
		}), nil
	})
}

func loginSite(config string, extra map[string]string) map[string]string {
	files := standardSite()
	files[".conf/config.ogdl"] = testConfig + config
	files["login.htm"] = "$for(m,loginMethods)[$m.name:$m.label:$m.type]$end msg=$esc(R.message)"
	for k, v := range extra {
		files[k] = v
	}
	return files
}

func postLoginMethod(t *testing.T, h http.Handler, method, user, pass string) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{"Login": {"Login"}, "User": {user}, "Password": {pass}}
	if method != "" {
		form.Set("LoginMethod", method)
	}
	r := httptest.NewRequest("POST", "/prot/secret.htm", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = "192.0.2.1:1234"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// loggedInAs returns the user of the userid cookie a response set, or "".
func loggedInAs(w *httptest.ResponseRecorder) string {
	r := httptest.NewRequest("GET", "/", nil)
	for _, c := range w.Result().Cookies() {
		r.AddCookie(c)
	}
	return UserCookieValue(r)
}

func shaEntry(user, pass string) string {
	h := sha1.Sum([]byte(pass))
	return user + ":{SHA}" + base64.StdEncoding.EncodeToString(h[:]) + "\n"
}

const twoMethods = `login
  message_failed "Nope <b>"
  galileo
    type htaccess
    label "Galileo / SVN"
    file .conf/htpasswd
  corp
    type testauth
    label Windows
    user Jdoe
    pass right
    lowercase true
  hidden1
    type testauth
    hidden true
    user root
    pass toor
    user_prefix x:
`

func TestLoginMethodsFromConfig(t *testing.T) {
	srv := openSite(t, Options{}, loginSite(twoMethods, map[string]string{".conf/htpasswd": shaEntry("rolf", "pw")}))
	mux := srv.Mux()

	var names []string
	for _, m := range srv.LoginMethods {
		names = append(names, m.Name)
	}
	if got := strings.Join(names, " "); got != "galileo corp hidden1" {
		t.Fatalf("methods %q, want galileo corp hidden1 in config order", got)
	}

	cases := []struct {
		method, user, pass, want string
	}{
		{"galileo", "rolf", "pw", "rolf"},
		{"", "rolf", "pw", "rolf"},            // no method: tried in order
		{"corp", "Jdoe", "right", "jdoe"},     // lowercase
		{"", "Jdoe", "right", "jdoe"},         // found in the second method
		{"hidden1", "root", "toor", "x:root"}, // hidden still accepted, user_prefix
		{"galileo", "Jdoe", "right", ""},      // the named method only
		{"nosuch", "rolf", "pw", ""},          // unknown method
		{"galileo", "rolf", "", ""},           // empty password
		{"galileo", "", "pw", ""},             // empty user
	}
	for _, c := range cases {
		w := postLoginMethod(t, mux, c.method, c.user, c.pass)
		got := ""
		if w.Code == http.StatusSeeOther {
			got = loggedInAs(w)
		}
		if got != c.want {
			t.Errorf("login %q %q via %q: got %d user %q, want user %q", c.user, c.pass, c.method, w.Code, got, c.want)
		}
	}
}

func TestLoginFailureRedirect(t *testing.T) {
	srv := openSite(t, Options{}, loginSite(twoMethods, map[string]string{".conf/htpasswd": shaEntry("rolf", "pw")}))
	mux := srv.Mux()

	w := postLoginMethod(t, mux, "corp", "Jdoe", "wrong")
	loc := w.Header().Get("Location")
	if w.Code != http.StatusFound || !strings.HasPrefix(loc, "/login?redirect=/prot/secret.htm&") {
		t.Fatalf("got %d -> %q, want 302 -> /login?redirect=/prot/secret.htm&...", w.Code, loc)
	}
	u, _ := url.Parse(loc)
	if m := u.Query().Get("message"); m != "Nope <b>" {
		t.Errorf("message %q, want the configured one", m)
	}
	if m := u.Query().Get("LoginMethod"); m != "corp" {
		t.Errorf("LoginMethod %q, want corp", m)
	}

	// The login page lists the visible methods and escapes the message.
	w = get(t, mux, loc)
	body := w.Body.String()
	want := "[galileo:Galileo / SVN:htaccess][corp:Windows:testauth] msg=Nope &lt;b&gt;"
	if body != want {
		t.Errorf("login page %q, want %q", body, want)
	}
}

func TestLoginLockout(t *testing.T) {
	cfg := strings.Replace(twoMethods, "login\n", "login\n  max_failures 3\n  lockout 60\n  message_locked Locked\n", 1)
	srv := openSite(t, Options{}, loginSite(cfg, map[string]string{".conf/htpasswd": shaEntry("rolf", "pw")}))
	mux := srv.Mux()

	for i := 0; i < 3; i++ {
		postLoginMethod(t, mux, "", "rolf", "bad")
	}
	w := postLoginMethod(t, mux, "", "rolf", "pw")
	u, _ := url.Parse(w.Header().Get("Location"))
	if w.Code != http.StatusFound || u.Query().Get("message") != "Locked" {
		t.Errorf("after 3 failures: got %d %q, want a lockout", w.Code, w.Header().Get("Location"))
	}
	// Another user is not locked (the address allows 4x as many failures).
	if w := postLoginMethod(t, mux, "", "Jdoe", "right"); loggedInAs(w) != "jdoe" {
		t.Errorf("other user: got %d, want a login", w.Code)
	}

	// A success resets the user's count.
	srv.throttle.reset("u:rolf")
	postLoginMethod(t, mux, "", "rolf", "bad")
	postLoginMethod(t, mux, "", "rolf", "bad")
	if w := postLoginMethod(t, mux, "", "rolf", "pw"); loggedInAs(w) != "rolf" {
		t.Fatalf("2 failures then right password: got %d, want a login", w.Code)
	}
	postLoginMethod(t, mux, "", "rolf", "bad")
	postLoginMethod(t, mux, "", "rolf", "bad")
	if w := postLoginMethod(t, mux, "", "rolf", "pw"); loggedInAs(w) != "rolf" {
		t.Errorf("count not reset by the successful login")
	}
}

func TestLoginBrokenMethodFallsThrough(t *testing.T) {
	cfg := `login
  down
    type testauth
    broken true
  up
    type testauth
    user ana
    pass right
`
	srv := openSite(t, Options{}, loginSite(cfg+"  max_failures 1\n  message_unavailable Down\n", nil))
	mux := srv.Mux()
	if w := postLoginMethod(t, mux, "", "ana", "right"); loggedInAs(w) != "ana" {
		t.Errorf("got %d, want the second method to log ana in", w.Code)
	}

	// Only the broken method: an unavailable message, and no lockout.
	for i := 0; i < 3; i++ {
		w := postLoginMethod(t, mux, "down", "ana", "right")
		u, _ := url.Parse(w.Header().Get("Location"))
		if w.Code != http.StatusFound || u.Query().Get("message") != "Down" {
			t.Errorf("broken method: got %d %q, want the unavailable message", w.Code, w.Header().Get("Location"))
		}
	}
	if w := postLoginMethod(t, mux, "up", "ana", "right"); loggedInAs(w) != "ana" {
		t.Errorf("after errors of a broken method: got %d, want a login (no lockout)", w.Code)
	}
}

func TestLoginConfigErrors(t *testing.T) {
	for _, c := range []struct{ cfg, want string }{
		{"login\n  x\n    type nosuch\n", "unknown type"},
		{"login\n  x\n    label X\n", "missing type"},
		{"login\n  x\n    type testauth\n    colour red\n", "unknown key colour"},
		{"login\n  max_failure 3\n", "login.max_failure"},
		{"login\n  max_failures -1\n", "max_failures"},
		{"login\n  lockout soon\n", "lockout"},
		{"login\n  x\n    type htaccess\n    hidden maybe\n", "hidden"},
		{"login\n  x\n    type sql\n    table \"users; drop\"\n", "SQL identifier"},
	} {
		t.Run(c.want, func(t *testing.T) {
			t.Chdir(t.TempDir())
			site := t.TempDir()
			writeSite(t, site, loginSite(c.cfg, nil))
			_, err := Open(Options{Root: site})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want an error with %q", err, c.want)
			}
		})
	}
}

// Without a login section, -userdb htaccess reads ../htpasswd as before.
func TestLoginLegacyHtaccess(t *testing.T) {
	t.Chdir(t.TempDir())
	parent := t.TempDir()
	site := filepath.Join(parent, "site")
	writeSite(t, site, loginSite("", nil))
	if err := os.WriteFile(filepath.Join(parent, "htpasswd"), []byte(shaEntry("ana", "pw")), 0o644); err != nil {
		t.Fatal(err)
	}
	srv, err := Open(Options{Root: site})
	if err != nil {
		t.Fatal(err)
	}
	if len(srv.LoginMethods) != 1 || srv.LoginMethods[0].Type != "htaccess" {
		t.Fatalf("methods %+v, want one htaccess", srv.LoginMethods)
	}
	mux := srv.Mux()
	if w := postLoginMethod(t, mux, "", "ana", "pw"); loggedInAs(w) != "ana" {
		t.Errorf("right password: got %d, want a login", w.Code)
	}
	if w := postLoginMethod(t, mux, "", "ana", "nope"); w.Code != http.StatusFound {
		t.Errorf("wrong password: got %d, want 302", w.Code)
	}
}

// A missing htpasswd file fails the login, it does not panic.
func TestLoginMissingHtpasswd(t *testing.T) {
	srv := openSite(t, Options{}, loginSite("login\n  g\n    type htaccess\n    file nothere\n", nil))
	if w := postLoginMethod(t, srv.Mux(), "", "ana", "pw"); w.Code != http.StatusFound {
		t.Errorf("got %d, want 302 to /login", w.Code)
	}
}

// Options.LoginMethods replaces the config.
func TestLoginMethodsFromOptions(t *testing.T) {
	m := LoginMethod{Name: "code", Type: "func", Auth: AuthFunc(func(_ context.Context, u, p string) (string, error) {
		if p == "x" {
			return "code-" + u, nil
		}
		return "", ErrBadCredentials
	})}
	srv := openSite(t, Options{LoginMethods: []LoginMethod{m}}, loginSite(twoMethods, nil))
	if w := postLoginMethod(t, srv.Mux(), "code", "ana", "x"); loggedInAs(w) != "code-ana" {
		t.Errorf("got %d %q, want code-ana", w.Code, loggedInAs(w))
	}
}
