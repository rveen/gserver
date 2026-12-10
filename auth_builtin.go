package gserver

import (
	"context"
	"crypto/md5"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
	"sync"

	auth "github.com/abbot/go-http-auth"
	"github.com/rveen/ogdl/v2"
)

// The login method types built into gserver: htaccess and sql.

// DefaultHtpasswdFile is the htpasswd file of an htaccess method that does not
// name one, relative to the site directory.
const DefaultHtpasswdFile = "../htpasswd"

func init() {
	RegisterAuthType("htaccess", newHtaccessFromConfig)
	RegisterAuthType("sql", newSQLFromConfig)
	RegisterAuthType("sqlite", newSQLFromConfig)
}

// htaccessAuth checks passwords against an htpasswd file (bcrypt, SHA, MD5
// apr1 or crypt entries, as Apache's htpasswd writes them). The file is
// re-read when it changes.
type htaccessAuth struct {
	file    string
	once    sync.Once
	secrets auth.SecretProvider
}

func newHtaccessAuth(file string) *htaccessAuth {
	return &htaccessAuth{file: file}
}

// newHtaccessFromConfig makes an htaccess method:
//
//	galileo
//	  type htaccess
//	  file ../htpasswd      # relative to the site directory
func newHtaccessFromConfig(name string, cfg *ogdl.Node, _ *Server) (Authenticator, error) {
	if err := CheckKeys(cfg, "file"); err != nil {
		return nil, err
	}
	file := strings.TrimSpace(cfg.Lookup("file").String())
	if file == "" {
		file = DefaultHtpasswdFile
	}
	if _, err := os.Stat(file); err != nil {
		// Not fatal: the file may appear later. Logins with this method fail
		// until it does.
		log.Printf("login method %s: htpasswd file: %v", name, err)
	}
	return newHtaccessAuth(file), nil
}

func (a *htaccessAuth) Authenticate(_ context.Context, user, pass string) (string, error) {

	// The provider panics on a file it cannot stat, so check it first.
	if _, err := os.Stat(a.file); err != nil {
		return "", fmt.Errorf("htpasswd file: %w", err)
	}
	a.once.Do(func() { a.secrets = auth.HtpasswdFileProvider(a.file) })

	secret := a.secrets(user, "")
	if secret == "" || !auth.CheckSecret(pass, secret) {
		return "", ErrBadCredentials
	}
	return user, nil
}

// sqlAuth checks passwords against a table of Server.UserDb, which the build
// opens after Open. Passwords are stored as hex MD5, as gserver always did.
type sqlAuth struct {
	srv                     *Server
	table, userCol, passCol string
}

var sqlIdent = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// newSQLFromConfig makes an sql method:
//
//	local
//	  type sql
//	  table users           # default users
//	  user_column user      # default user
//	  pass_column passwd    # default passwd
func newSQLFromConfig(_ string, cfg *ogdl.Node, srv *Server) (Authenticator, error) {
	if err := CheckKeys(cfg, "table", "user_column", "pass_column"); err != nil {
		return nil, err
	}
	a := &sqlAuth{srv: srv, table: "users", userCol: "user", passCol: "passwd"}
	for key, p := range map[string]*string{"table": &a.table, "user_column": &a.userCol, "pass_column": &a.passCol} {
		if v := strings.TrimSpace(cfg.Lookup(key).String()); v != "" {
			if !sqlIdent.MatchString(v) {
				return nil, fmt.Errorf("%s: invalid SQL identifier %q", key, v)
			}
			*p = v
		}
	}
	return a, nil
}

func (a *sqlAuth) Authenticate(ctx context.Context, user, pass string) (string, error) {

	db := a.srv.UserDb
	if db == nil {
		return "", errors.New("no user database (Server.UserDb is nil)")
	}

	var passwd string
	q := fmt.Sprintf("select %s from %s where %s=?", a.passCol, a.table, a.userCol)
	if err := db.QueryRowContext(ctx, q, user).Scan(&passwd); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrBadCredentials
		}
		return "", err
	}

	hash := md5.Sum([]byte(pass))
	got := hex.EncodeToString(hash[:])
	if passwd == "" || subtle.ConstantTimeCompare([]byte(strings.ToLower(passwd)), []byte(got)) != 1 {
		return "", ErrBadCredentials
	}
	return user, nil
}
