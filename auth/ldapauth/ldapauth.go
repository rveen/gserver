// Package ldapauth adds the login method type "ldap" to gserver: a simple bind
// against an LDAP server, typically Active Directory over LDAPS.
//
// Enable it with a blank import in the server's main package:
//
//	import _ "github.com/rveen/gserver/v3/auth/ldapauth"
//
// and configure it in the login section of .conf/config.ogdl:
//
//	login
//	  company
//	    type ldap
//	    label "Windows"
//	    url ldaps://dc.example.com:636   # or ldap://host:389 with starttls true
//	    servername dc.example.com        # TLS name; default: host of url
//	    cacert .conf/company-ca.pem      # extra trusted CA(s), PEM; default: system CAs only
//	    insecure false                   # true: do not verify the certificate (testing only)
//	    starttls false                   # with an ldap:// url
//	    tls_min 1.2                      # 1.0, 1.1, 1.2 or 1.3
//	    timeout 10                       # seconds (or 10s) per network operation
//	    domain example.com               # UPN suffix of bare user names; default: from the RootDSE
//	    search true                      # look the user up after the bind
//	    base DC=example,DC=com           # search base; default: RootDSE defaultNamingContext
//	    filter "(&(objectClass=user)(sAMAccountName={user}))"
//	    user_attr sAMAccountName         # attribute(s) that become the gserver user name
//	    strip_domain false               # true: drop "@..." from it (mail -> name)
//	    require_group "CN=Web Users,OU=Groups,DC=example,DC=com"
//	    lowercase true                   # (common to all methods)
//
// A login binds as the user: a bare name becomes name@domain, while
// name@domain, DOMAIN\name and a DN are used as given. An empty password is
// refused before anything is sent, as an LDAP server takes it as an anonymous
// bind that succeeds. After the bind, the user's entry is searched (with the
// user's own rights) for user_attr, which becomes the gserver user name, so
// every form of the name logs in as the same user. user_attr may list several
// attributes, separated by commas; the first one the entry has is used. With
// strip_domain, the part from the "@" on is dropped, so that
//
//	user_attr "mail, sAMAccountName"
//	strip_domain true
//
// makes john.doe@example.com the user john.doe, and a user without mail
// keeps the account name. In the filter, {user} is
// the bare name and {bind} the name used in the bind, both escaped.
// require_group adds a membership condition, nested groups included (Active
// Directory's LDAP_MATCHING_RULE_IN_CHAIN).
//
// Without the search (search false), the user name is the name given, without
// a domain (DOMAIN\name and name@domain become name); a DN is then refused.
package ldapauth

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/go-ldap/ldap/v3"
	"github.com/rveen/gserver/v3"
	"github.com/rveen/ogdl/v2"
)

func init() {
	gserver.RegisterAuthType("ldap", func(name string, cfg *ogdl.Node, _ *gserver.Server) (gserver.Authenticator, error) {
		c, err := ParseConfig(cfg)
		if err != nil {
			return nil, err
		}
		return New(name, c)
	})
}

// Config is the configuration of an LDAP login method.
type Config struct {
	URL          string // ldaps://host:port or ldap://host:port
	ServerName   string // TLS server name; default: host of URL
	CACert       string // PEM file of extra trusted CAs
	Insecure     bool   // skip certificate verification
	StartTLS     bool   // with ldap://
	TLSMin       uint16
	Timeout      time.Duration
	Domain       string // UPN suffix of bare user names; "" = from RootDSE
	Search       bool
	Base         string // "" = RootDSE defaultNamingContext
	Filter       string // "" = by sAMAccountName / userPrincipalName / DN
	UserAttr     string // attribute(s) of the user name, comma separated, first present wins
	StripDomain  bool   // drop "@..." from the user name
	RequireGroup string
}

var keys = []string{"url", "servername", "cacert", "insecure", "starttls", "tls_min", "timeout",
	"domain", "search", "base", "filter", "user_attr", "strip_domain", "require_group"}

// ParseConfig reads a method's node of the login section.
func ParseConfig(n *ogdl.Node) (Config, error) {

	c := Config{TLSMin: tls.VersionTLS12, Timeout: 10 * time.Second, Search: true, UserAttr: "sAMAccountName"}

	if err := gserver.CheckKeys(n, keys...); err != nil {
		return c, err
	}

	str := func(k string) string { return strings.TrimSpace(n.Lookup(k).String()) }

	c.URL = str("url")
	c.ServerName = str("servername")
	c.CACert = str("cacert")
	c.Domain = str("domain")
	c.Base = str("base")
	c.Filter = str("filter")
	c.RequireGroup = str("require_group")
	if v := str("user_attr"); v != "" {
		c.UserAttr = v
	}

	var err error
	if c.Insecure, err = gserver.ConfigBool(n.Lookup("insecure"), false); err != nil {
		return c, fmt.Errorf("insecure: %v", err)
	}
	if c.StartTLS, err = gserver.ConfigBool(n.Lookup("starttls"), false); err != nil {
		return c, fmt.Errorf("starttls: %v", err)
	}
	if c.StripDomain, err = gserver.ConfigBool(n.Lookup("strip_domain"), false); err != nil {
		return c, fmt.Errorf("strip_domain: %v", err)
	}
	if c.Search, err = gserver.ConfigBool(n.Lookup("search"), true); err != nil {
		return c, fmt.Errorf("search: %v", err)
	}
	if c.Timeout, err = gserver.ConfigDuration(n.Lookup("timeout"), c.Timeout); err != nil {
		return c, fmt.Errorf("timeout: %v", err)
	}
	if v := str("tls_min"); v != "" {
		if c.TLSMin, err = parseTLSVersion(v); err != nil {
			return c, err
		}
	}
	return c, nil
}

func parseTLSVersion(s string) (uint16, error) {
	switch s {
	case "1.0":
		return tls.VersionTLS10, nil
	case "1.1":
		return tls.VersionTLS11, nil
	case "1.2":
		return tls.VersionTLS12, nil
	case "1.3":
		return tls.VersionTLS13, nil
	}
	return 0, fmt.Errorf("tls_min: invalid %q (use 1.0, 1.1, 1.2 or 1.3)", s)
}

// conn is the part of *ldap.Conn that Auth uses.
type conn interface {
	Bind(username, password string) error
	Search(*ldap.SearchRequest) (*ldap.SearchResult, error)
	SetTimeout(time.Duration)
	Close() error
}

// Auth is an LDAP login method.
type Auth struct {
	name  string
	cfg   Config
	attrs []string // user_attr, split
	tls   *tls.Config
	dial  func() (conn, error)

	mu        sync.Mutex
	defaultNC string // RootDSE defaultNamingContext, once read
}

// New makes an LDAP login method named name (used in the log).
func New(name string, c Config) (*Auth, error) {

	u, err := url.Parse(c.URL)
	if err != nil || u.Host == "" || (u.Scheme != "ldaps" && u.Scheme != "ldap") {
		return nil, fmt.Errorf("url: want ldaps://host:port or ldap://host:port, got %q", c.URL)
	}
	if u.Scheme == "ldap" && !c.StartTLS {
		return nil, errors.New("url: ldap:// sends passwords in clear text; use ldaps:// or starttls true")
	}
	if u.Scheme == "ldaps" && c.StartTLS {
		return nil, errors.New("starttls: only with an ldap:// url")
	}
	var attrs []string
	for _, s := range strings.Split(c.UserAttr, ",") {
		if s = strings.TrimSpace(s); s != "" {
			attrs = append(attrs, s)
		}
	}
	if len(attrs) == 0 {
		return nil, errors.New("user_attr: must not be empty")
	}
	if c.Filter != "" && !strings.Contains(c.Filter, "{user}") && !strings.Contains(c.Filter, "{bind}") {
		return nil, errors.New("filter: must contain {user} or {bind}")
	}

	serverName := c.ServerName
	if serverName == "" {
		serverName = u.Hostname()
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		log.Printf("login method %s: cannot load the system CAs: %v", name, err)
		roots = x509.NewCertPool()
	}
	if c.CACert != "" {
		if err := addPEM(roots, c.CACert); err != nil {
			return nil, fmt.Errorf("cacert: %w", err)
		}
	}
	if c.Insecure {
		log.Printf("WARNING: login method %s: insecure: the certificate of %s is NOT verified; passwords can be intercepted", name, c.URL)
	}

	a := &Auth{
		name:  name,
		cfg:   c,
		attrs: attrs,
		tls: &tls.Config{
			ServerName:         serverName,
			RootCAs:            roots,
			MinVersion:         c.TLSMin,
			InsecureSkipVerify: c.Insecure,
		},
	}
	a.dial = a.dialLDAP
	return a, nil
}

func addPEM(pool *x509.CertPool, file string) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	n := 0
	for rest := b; ; {
		var blk *pem.Block
		blk, rest = pem.Decode(rest)
		if blk == nil {
			break
		}
		if c, err := x509.ParseCertificate(blk.Bytes); err == nil {
			pool.AddCert(c)
			n++
		}
	}
	if n == 0 {
		return fmt.Errorf("no PEM certificates in %s (a DER file? convert with: openssl x509 -inform der -in f.cer -out f.pem)", file)
	}
	return nil
}

func (a *Auth) dialLDAP() (conn, error) {
	c, err := ldap.DialURL(a.cfg.URL,
		ldap.DialWithTLSConfig(a.tls),
		ldap.DialWithDialer(&net.Dialer{Timeout: a.cfg.Timeout}))
	if err != nil {
		return nil, err
	}
	c.SetTimeout(a.cfg.Timeout)
	if a.cfg.StartTLS {
		if err := c.StartTLS(a.tls); err != nil {
			c.Close()
			return nil, fmt.Errorf("starttls: %w", err)
		}
	}
	return c, nil
}

// Authenticate binds as user with pass and returns the user's canonical name.
func (a *Auth) Authenticate(ctx context.Context, user, pass string) (string, error) {

	user = strings.TrimSpace(user)
	if user == "" || pass == "" {
		// An empty password would be an anonymous bind that succeeds.
		return "", gserver.ErrBadCredentials
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	c, err := a.dial()
	if err != nil {
		return "", fmt.Errorf("connect %s: %w", a.cfg.URL, err)
	}
	defer c.Close()

	// The RootDSE is needed for a bare name without a configured domain, and
	// for a search without a configured base.
	nc := ""
	if (bare(user) && a.cfg.Domain == "") || (a.cfg.Search && a.cfg.Base == "") {
		if nc, err = a.namingContext(c); err != nil {
			return "", err
		}
	}

	bindUser := user
	if bare(user) {
		domain := a.cfg.Domain
		if domain == "" {
			domain = dnToDomain(nc)
		}
		bindUser = user + "@" + domain
	}

	if err := c.Bind(bindUser, pass); err != nil {
		if ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
			return "", fmt.Errorf("%w: %s", gserver.ErrBadCredentials, describe(err))
		}
		return "", fmt.Errorf("bind as %s: %s", bindUser, describe(err))
	}

	if !a.cfg.Search {
		if strings.Contains(user, "=") {
			return "", fmt.Errorf("%w: a DN needs search true", gserver.ErrBadCredentials)
		}
		return shortName(user), nil
	}

	base := a.cfg.Base
	if base == "" {
		base = nc
	}
	filter := a.filter(user, bindUser)
	req := ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 2,
		int(a.cfg.Timeout/time.Second), false, filter, a.attrs, nil)
	res, err := c.Search(req)
	if err != nil && !ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded) {
		return "", fmt.Errorf("search %s: %s", filter, describe(err))
	}
	if res == nil || len(res.Entries) == 0 {
		why := "user not found by " + filter
		if a.cfg.RequireGroup != "" {
			why = "user not found or not in require_group, by " + filter
		}
		return "", fmt.Errorf("%w: %s", gserver.ErrBadCredentials, why)
	}
	if len(res.Entries) > 1 {
		return "", fmt.Errorf("%w: more than one entry for %s", gserver.ErrBadCredentials, filter)
	}
	name := ""
	for _, attr := range a.attrs {
		if name = strings.TrimSpace(res.Entries[0].GetAttributeValue(attr)); name != "" {
			break
		}
	}
	if a.cfg.StripDomain {
		if i := strings.IndexByte(name, '@'); i >= 0 {
			name = name[:i]
		}
	}
	if name == "" {
		return "", fmt.Errorf("%s has no %s", res.Entries[0].DN, strings.Join(a.attrs, " or "))
	}
	return name, nil
}

// bare tells whether user is a bare name, not name@domain, DOMAIN\name or a DN.
func bare(user string) bool {
	return !strings.ContainsAny(user, "@\\=")
}

// shortName strips a domain from DOMAIN\name and name@domain.
func shortName(user string) string {
	if i := strings.LastIndexByte(user, '\\'); i >= 0 {
		user = user[i+1:]
	}
	if i := strings.IndexByte(user, '@'); i >= 0 {
		user = user[:i]
	}
	return user
}

// filter returns the search filter of the user's entry.
func (a *Auth) filter(user, bindUser string) string {

	var f string
	switch {
	case a.cfg.Filter != "":
		f = strings.NewReplacer(
			"{user}", ldap.EscapeFilter(shortName(user)),
			"{bind}", ldap.EscapeFilter(bindUser),
		).Replace(a.cfg.Filter)
	case strings.Contains(user, "="):
		f = fmt.Sprintf("(&(objectClass=user)(distinguishedName=%s))", ldap.EscapeFilter(user))
	case strings.Contains(user, "\\"):
		f = fmt.Sprintf("(&(objectClass=user)(sAMAccountName=%s))", ldap.EscapeFilter(shortName(user)))
	default:
		f = fmt.Sprintf("(&(objectClass=user)(|(userPrincipalName=%s)(sAMAccountName=%s)))",
			ldap.EscapeFilter(bindUser), ldap.EscapeFilter(shortName(user)))
	}

	if a.cfg.RequireGroup != "" {
		// 1.2.840.113556.1.4.1941: LDAP_MATCHING_RULE_IN_CHAIN, nested groups.
		f = fmt.Sprintf("(&%s(memberOf:1.2.840.113556.1.4.1941:=%s))", f, ldap.EscapeFilter(a.cfg.RequireGroup))
	}
	return f
}

// namingContext returns the RootDSE defaultNamingContext, read anonymously on
// c the first time and then cached.
func (a *Auth) namingContext(c conn) (string, error) {

	a.mu.Lock()
	nc := a.defaultNC
	a.mu.Unlock()
	if nc != "" {
		return nc, nil
	}

	req := ldap.NewSearchRequest("", ldap.ScopeBaseObject, ldap.NeverDerefAliases, 0,
		int(a.cfg.Timeout/time.Second), false, "(objectClass=*)", []string{"defaultNamingContext"}, nil)
	res, err := c.Search(req)
	if err != nil {
		return "", fmt.Errorf("read RootDSE (set domain and base to avoid it): %s", describe(err))
	}
	if len(res.Entries) > 0 {
		nc = res.Entries[0].GetAttributeValue("defaultNamingContext")
	}
	if nc == "" {
		return "", errors.New("RootDSE has no defaultNamingContext: set domain and base")
	}

	a.mu.Lock()
	a.defaultNC = nc
	a.mu.Unlock()
	return nc, nil
}

// dnToDomain turns DC=itc,DC=example,DC=com into itc.example.com.
func dnToDomain(dn string) string {
	var parts []string
	for _, rdn := range strings.Split(dn, ",") {
		rdn = strings.TrimSpace(rdn)
		if len(rdn) > 3 && strings.EqualFold(rdn[:3], "DC=") {
			parts = append(parts, rdn[3:])
		}
	}
	return strings.Join(parts, ".")
}

var adDataRe = regexp.MustCompile(`data ([0-9a-fA-F]+)`)

// adBindCodes are the sub-codes of Active Directory's bind errors
// ("AcceptSecurityContext error, data 52e").
var adBindCodes = map[string]string{
	"525": "user not found",
	"52e": "invalid credentials",
	"530": "logon not permitted at this time",
	"531": "logon not permitted from this workstation",
	"532": "password expired",
	"533": "account disabled",
	"568": "too many security IDs",
	"701": "account expired",
	"773": "user must change password at next logon",
	"775": "account locked out",
}

// describe returns err with the meaning of an AD sub-code, if it has one.
// Control characters are dropped: AD ends its messages with a NUL byte, which
// would split the log line in the journal.
func describe(err error) string {
	s := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, err.Error()))
	if m := adDataRe.FindStringSubmatch(s); m != nil {
		if d, ok := adBindCodes[strings.ToLower(m[1])]; ok {
			return fmt.Sprintf("%s (AD: %s)", s, d)
		}
	}
	return s
}
