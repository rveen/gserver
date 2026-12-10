package gserver

import (
	"database/sql"
	"errors"
	"log"
	"net/http"
	uu "net/url"
	"strings"

	"github.com/rveen/gserver/v3/session"
)

// LoginAdapter handles "Login" and "Logout"
//
// Login: checks the form fields User and Password with the login method named
// by the field LoginMethod, or with each method in order when it is absent
// (see auth.go). On success it sets the userid cookie to the canonical user
// name and redirects; on failure it redirects to
// /login?redirect=<path>&message=<text>[&LoginMethod=<name>].
// Logout: removes the session
// Other: do nothing
//
// userdb selects the method of a server without login methods (one not made
// by Open): "htaccess" or "sql".
func (srv *Server) LoginAdapter(host bool, userdb string) func(http.Handler) http.Handler {

	methods := srv.loginMethods(userdb)
	var names []string
	for _, m := range methods {
		names = append(names, m.Name+"("+m.Type+")")
	}
	log.Printf("LoginAdapter, login methods: %s\n", strings.Join(names, " "))

	mw := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

			userCookie := UserCookie()

			if r.FormValue("Logout") != "" {
				sess := session.Get(r)
				if sess != nil {
					session.Remove(sess, w)
				}
				DeleteUserCookie(w)
				DeleteRedirectCookie(w)
				http.Redirect(w, r, "/login", 302)
				return

			} else if r.FormValue("Login") != "" {

				method := r.FormValue("LoginMethod")

				// acl is recomputed in getSession() on the next request via
				// the userid cookie, so it is not needed here.
				user, _, err := srv.authenticate(r.Context(), methods, method, r.FormValue("User"), r.FormValue("Password"), clientAddr(r))
				if err != nil {
					sess := session.Get(r)
					if sess != nil {
						session.Remove(sess, w)
					}
					DeleteUserCookie(w)

					ls := srv.loginSettings()
					q := uu.Values{}
					switch {
					case errors.Is(err, errLocked):
						q.Set("message", ls.lockedMessage)
					case errors.Is(err, errUnavailable):
						q.Set("message", ls.unavailMessage)
					default:
						q.Set("message", ls.failedMessage)
					}
					if method != "" && validMethodName(method) {
						q.Set("LoginMethod", method)
					}
					// redirect first and unescaped, as before.
					http.Redirect(w, r, "/login?redirect="+r.URL.Path+"&"+q.Encode(), 302)
					return
				}

				r.Form["user"] = []string{user}
				r.URL.User = uu.User(user)

				// Set user cookie.
				// This is the way to communicate the user to the request.
				// In request.Convert() the session's 'user' is set to
				// the value of this cookie.
				userCookie.SetValue(w, []byte(user))

				// Always redirect after a successful login. The userid cookie
				// was only set on the response, so it is not visible on the
				// current request; rendering in-place here would show the user
				// as logged out and force a second login click. Redirecting
				// makes the browser re-request with the cookie present.
				//
				// The redirect target may come straight from the submitted
				// form, or (if the login form did not echo it) from the value
				// stashed in the redirect cookie when the login page was served.
				rdir := r.FormValue("redirect")
				if rdir == "" {
					rdir = RedirectCookieValue(r)
				}
				DeleteRedirectCookie(w)

				http.Redirect(w, r, safeRedirect(rdir), http.StatusSeeOther)
				return
			}

			// Not a login/logout submit. If a redirect target is supplied
			// (e.g. the login page was requested as /login?redirect=/foo),
			// remember it in a signed cookie so it survives a login form that
			// does not carry the 'redirect' parameter through to the POST.
			if rdir := r.FormValue("redirect"); rdir != "" {
				SetRedirectCookie(w, rdir)
			}

			h.ServeHTTP(w, r)
		})
	}
	return mw
}

// GetACL returns the acl of user from the users table, and whether the user
// was found there. An empty acl from a found user is a user with every right;
// one that was not found (or no user db, or a failed query) is not, and the
// two must not be confused.
func GetACL(user string, srv *Server) (string, bool) {

	if srv.UserDb == nil {
		return "", false
	}

	var acl sql.NullString
	if err := srv.UserDb.QueryRow("select acl from users where user=?", user).Scan(&acl); err != nil {
		if err != sql.ErrNoRows {
			log.Printf("GetACL %s: %v\n", user, err)
		}
		return "", false
	}

	return acl.String, true
}
