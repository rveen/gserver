package ldapauth

import (
	"context"
	"crypto/tls"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-ldap/ldap/v3"
	"github.com/rveen/gserver/v3"
	"github.com/rveen/ogdl/v2"
)

// fakeConn is a directory with one user, jdoe, password "right", in the
// domain itc.example.com.
type fakeConn struct {
	binds    []string
	searches []string
	bound    bool
	closed   bool
	entries  int // users the search finds (default 1)
	attrs    map[string][]string
}

func (f *fakeConn) Bind(u, p string) error {
	f.binds = append(f.binds, u)
	ok := u == "jdoe@itc.example.com" || u == `ITC\jdoe` || u == "CN=John Doe,DC=itc,DC=example,DC=com"
	if ok && p == "right" {
		f.bound = true
		return nil
	}
	// AD ends the message with a NUL byte.
	return ldap.NewError(ldap.LDAPResultInvalidCredentials,
		errors.New("80090308: LdapErr: DSID-0C09044E, comment: AcceptSecurityContext error, data 52e, v4563\x00"))
}

func (f *fakeConn) Search(r *ldap.SearchRequest) (*ldap.SearchResult, error) {
	if r.BaseDN == "" {
		e := ldap.NewEntry("", map[string][]string{"defaultNamingContext": {"DC=itc,DC=example,DC=com"}})
		return &ldap.SearchResult{Entries: []*ldap.Entry{e}}, nil
	}
	f.searches = append(f.searches, r.BaseDN+" "+r.Filter)
	if !f.bound {
		return nil, ldap.NewError(ldap.LDAPResultOperationsError, errors.New("bind first"))
	}
	n := f.entries
	if n == 0 {
		n = 1
	}
	if strings.Contains(r.Filter, "memberOf") && !strings.Contains(r.Filter, "CN=Web") {
		n = -1
	}
	res := &ldap.SearchResult{}
	for i := 0; i < n; i++ {
		res.Entries = append(res.Entries, ldap.NewEntry("CN=John Doe,DC=itc,DC=example,DC=com",
			f.attrs))
	}
	return res, nil
}

func (f *fakeConn) SetTimeout(time.Duration) {}
func (f *fakeConn) Close() error             { f.closed = true; return nil }

func newTest(t *testing.T, cfg string) (*Auth, *fakeConn) {
	t.Helper()
	c, err := ParseConfig(ogdl.FromString(cfg))
	if err != nil {
		t.Fatal(err)
	}
	a, err := New("test", c)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeConn{}
	f.attrs = map[string][]string{"sAMAccountName": {"JDoe"}}
	a.dial = func() (conn, error) { *f = fakeConn{entries: f.entries, attrs: f.attrs}; return f, nil }
	return a, f
}

func TestBindAndSearch(t *testing.T) {
	a, f := newTest(t, "url ldaps://dc.example.com:636\n")

	for _, user := range []string{"jdoe", "jdoe@itc.example.com", `ITC\jdoe`, "CN=John Doe,DC=itc,DC=example,DC=com"} {
		got, err := a.Authenticate(context.Background(), user, "right")
		if err != nil || got != "JDoe" {
			t.Errorf("%s: got %q %v, want JDoe", user, got, err)
		}
		if !f.closed {
			t.Errorf("%s: connection not closed", user)
		}
	}
	if f.binds[0] != `CN=John Doe,DC=itc,DC=example,DC=com` {
		t.Errorf("DN bind as %q", f.binds[0])
	}
	if want := "DC=itc,DC=example,DC=com (&(objectClass=user)(distinguishedName=CN=John Doe,DC=itc,DC=example,DC=com))"; f.searches[0] != want {
		t.Errorf("search %q, want %q", f.searches[0], want)
	}

	// A bare name gets the domain of the RootDSE.
	a.Authenticate(context.Background(), "jdoe", "right")
	if f.binds[0] != "jdoe@itc.example.com" {
		t.Errorf("bare name bound as %q", f.binds[0])
	}
	if want := "(&(objectClass=user)(|(userPrincipalName=jdoe@itc.example.com)(sAMAccountName=jdoe)))"; !strings.HasSuffix(f.searches[0], want) {
		t.Errorf("search %q, want filter %q", f.searches[0], want)
	}
}

func TestBadCredentials(t *testing.T) {
	a, f := newTest(t, "url ldaps://dc.example.com:636\ndomain itc.example.com\n")

	_, err := a.Authenticate(context.Background(), "jdoe", "wrong")
	if !errors.Is(err, gserver.ErrBadCredentials) || !strings.HasSuffix(err.Error(), "v4563 (AD: invalid credentials)") {
		t.Errorf("wrong password: got %q, want ErrBadCredentials with the AD meaning and no NUL", err)
	}

	// Never an empty password: it would be an anonymous bind.
	f.binds = nil
	if _, err := a.Authenticate(context.Background(), "jdoe", ""); !errors.Is(err, gserver.ErrBadCredentials) || f.binds != nil {
		t.Errorf("empty password: got %v, binds %v; want ErrBadCredentials without a bind", err, f.binds)
	}
}

func TestFilterEscapingAndGroup(t *testing.T) {
	a, f := newTest(t, "url ldaps://dc.example.com:636\ndomain itc.example.com\nbase DC=x\nfilter \"(sAMAccountName={user})\"\nrequire_group \"CN=Web,DC=x\"\n")
	if _, err := a.Authenticate(context.Background(), "jdoe", "right"); err != nil {
		t.Fatal(err)
	}
	want := "DC=x (&(sAMAccountName=jdoe)(memberOf:1.2.840.113556.1.4.1941:=CN=Web,DC=x))"
	if f.searches[0] != want {
		t.Errorf("search %q, want %q", f.searches[0], want)
	}

	if got := a.filter("a*)(x", "a*)(x@d"); !strings.Contains(got, `a\2a\29\28x`) {
		t.Errorf("filter not escaped: %s", got)
	}

	// Not in the group: no entry, refused.
	a, _ = newTest(t, "url ldaps://dc.example.com:636\ndomain itc.example.com\nrequire_group CN=Other\n")
	if _, err := a.Authenticate(context.Background(), "jdoe", "right"); !errors.Is(err, gserver.ErrBadCredentials) {
		t.Errorf("not in group: got %v, want ErrBadCredentials", err)
	}

	// Two entries: ambiguous, refused.
	a, f = newTest(t, "url ldaps://dc.example.com:636\ndomain itc.example.com\n")
	f.entries = 2
	if _, err := a.Authenticate(context.Background(), "jdoe", "right"); !errors.Is(err, gserver.ErrBadCredentials) {
		t.Errorf("two entries: got %v, want ErrBadCredentials", err)
	}
}

func TestNoSearch(t *testing.T) {
	a, f := newTest(t, "url ldaps://dc.example.com:636\ndomain itc.example.com\nsearch false\n")
	for _, user := range []string{"jdoe", "jdoe@itc.example.com", `ITC\jdoe`} {
		if got, err := a.Authenticate(context.Background(), user, "right"); err != nil || got != "jdoe" {
			t.Errorf("%s: got %q %v, want jdoe", user, got, err)
		}
		if len(f.searches) != 0 {
			t.Errorf("%s: searched %v", user, f.searches)
		}
	}
	if _, err := a.Authenticate(context.Background(), "CN=John Doe,DC=itc,DC=example,DC=com", "right"); err == nil {
		t.Error("DN without search: got nil, want an error")
	}
}

func TestConfigErrors(t *testing.T) {
	dir := t.TempDir()
	notPEM := filepath.Join(dir, "x.pem")
	os.WriteFile(notPEM, []byte("not a certificate"), 0o644)

	for _, c := range []struct{ cfg, want string }{
		{"url ldap://dc:389\n", "clear text"},
		{"url ldaps://dc:636\nstarttls true\n", "starttls"},
		{"url http://dc\n", "url"},
		{"url ldaps://dc:636\ntls_min 2\n", "tls_min"},
		{"url ldaps://dc:636\ncolour red\n", "unknown key colour"},
		{"url ldaps://dc:636\ncacert " + notPEM + "\n", "no PEM"},
		{"url ldaps://dc:636\ncacert /nonexistent.pem\n", "cacert"},
		{"url ldaps://dc:636\nfilter (uid=x)\n", "{user}"},
		{"url ldaps://dc:636\ntimeout soon\n", "timeout"},
	} {
		cfg, err := ParseConfig(ogdl.FromString(c.cfg))
		if err == nil {
			_, err = New("t", cfg)
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: got %v, want an error with %q", c.cfg, err, c.want)
		}
	}

	// ldap:// with StartTLS is fine.
	cfg, _ := ParseConfig(ogdl.FromString("url ldap://dc:389\nstarttls true\ntimeout 5s\n"))
	if _, err := New("t", cfg); err != nil || cfg.Timeout != 5*time.Second {
		t.Errorf("starttls: got %v, timeout %v", err, cfg.Timeout)
	}
}

// TestLive binds against a real server when GSERVER_LDAP_URL, _USER and _PASS
// are set (and optionally GSERVER_LDAP_CACERT).
func TestLive(t *testing.T) {
	u, user, pass := os.Getenv("GSERVER_LDAP_URL"), os.Getenv("GSERVER_LDAP_USER"), os.Getenv("GSERVER_LDAP_PASS")
	if u == "" || user == "" || pass == "" {
		t.Skip("GSERVER_LDAP_URL, GSERVER_LDAP_USER and GSERVER_LDAP_PASS not set")
	}
	cfg := Config{URL: u, CACert: os.Getenv("GSERVER_LDAP_CACERT"), TLSMin: tls.VersionTLS12, Timeout: 10 * time.Second, Search: true, UserAttr: "sAMAccountName"}
	a, err := New("live", cfg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.Authenticate(context.Background(), user, pass)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("logged in as %q", got)
	if _, err := a.Authenticate(context.Background(), user, pass+"-wrong"); !errors.Is(err, gserver.ErrBadCredentials) {
		t.Errorf("wrong password: got %v, want ErrBadCredentials", err)
	}
}

func TestUserNameFromMail(t *testing.T) {
	cfg := "url ldaps://dc.example.com:636\ndomain itc.example.com\nuser_attr \"mail, sAMAccountName\"\nstrip_domain true\n"

	a, f := newTest(t, cfg)
	f.attrs = map[string][]string{"sAMAccountName": {"M0058186"}, "mail": {"Rolf.Veen@example.com"}}
	if got, err := a.Authenticate(context.Background(), "jdoe", "right"); err != nil || got != "Rolf.Veen" {
		t.Errorf("with mail: got %q %v, want Rolf.Veen", got, err)
	}

	// No mail: the next attribute.
	f.attrs = map[string][]string{"sAMAccountName": {"M0058186"}}
	if got, err := a.Authenticate(context.Background(), "jdoe", "right"); err != nil || got != "M0058186" {
		t.Errorf("without mail: got %q %v, want M0058186", got, err)
	}

	// Neither: an error, not an empty user.
	f.attrs = map[string][]string{}
	if got, err := a.Authenticate(context.Background(), "jdoe", "right"); err == nil {
		t.Errorf("no attribute: got %q, want an error", got)
	}

	for _, bad := range []string{"user_attr \" , \"\n", "strip_domain maybe\n"} {
		c, err := ParseConfig(ogdl.FromString("url ldaps://dc:636\n" + bad))
		if err == nil {
			_, err = New("t", c)
		}
		if err == nil {
			t.Errorf("%q: got nil, want an error", bad)
		}
	}
}
