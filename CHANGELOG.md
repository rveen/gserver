# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [Unreleased]

### Added

- Login methods: the `login` section of `.conf/config.ogdl` names any number
  of ways of logging in (`htaccess` with a configurable file, `sql`, `ldap`),
  tried in order or chosen by the form field `LoginMethod`. Each has a label,
  and can be hidden, lowercase the user name or prefix it. The template
  context gets `loginMethods`, to build the login form from the
  configuration, and `esc`, an HTML escaper. A failed login redirects with a
  `message` (configurable). Repeated failures lock the user name and the
  client address out for a while (`max_failures`, `lockout`). New types
  register with `RegisterAuthType`; programs can pass
  `Options.LoginMethods`. Without a `login` section nothing changes:
  `-userdb` and `CheckPassword` work as before. See README, "Login methods".
- `auth/ldapauth`: the `ldap` login method type, a bind as the user over
  LDAPS (or StartTLS), Active Directory sub-codes in the log, the user name
  taken from `sAMAccountName` (or a list of attributes, the first present
  wins, such as `mail, sAMAccountName`; `strip_domain` drops the `@...`
  part), and an optional group requirement. Enabled in
  `gserver/main.go`.

- `hooks/pcbviewer`: KiCad and Altium boards and projects are served as PCB
  viewer pages (github.com/rveen/pcbviewer), made on the first request
  and kept in a page cache; the 3D models a page lacks are meshed in the
  background (Node.js), and what a page is missing shows in a notice on it.
  A schematic sheet opens its board's page at that sheet; a project or
  sheet without a board, a page of its schematic alone.
  Enabled in `gserver/main.go`. See README, "Request interceptors".

### Changed

- The htpasswd file is loaded once and re-read when it changes, instead of
  on every login; a missing file fails the login instead of panicking.
- `validateUser` is gone; `LoginAdapter`'s `userdb` argument is only used
  by a server that was not made by `Open`.

- **Breaking for templates that use `sql`.** The `sql` context object is now
  a `*gosql.Conns` (golib): named connection pools defined in the `sql`
  section of `.conf/config.ogdl`, opened on first use and shared by all
  requests. It used to be a single `gosql.Db` shared by all requests, whose
  `Open` closed and replaced the connection with no lock, so concurrent
  requests could query a closed connection or one opened by another page.

  ```
  sql
    timeout 5s
    mahle
      driver mysql
      dsn "user:password@tcp(localhost:3306)/mahle"
      write
        AltiumComponents
        PartNotes
  ```

  Templates drop `$sql.Open(...)`, name the connection in each call and pass
  values for `?` placeholders instead of pasting them into the SQL:
  `$(q=sql.Query2("mahle", "select * from T where Code = ?", R.code))`.
  `Query`, `Query1` and `Query2` keep their result shapes; each query is
  bounded by `timeout` (default 10s).

  `$sql.Exec("mahle", R)` passes all values as placeholders, accepts only
  tables in the connection's `write` list and plain column names, and
  replaces the form field `where` by `wk` (key column) and `wv` (its value).
  A form that still sends `where` is refused.

- **Breaking for Markdown pages.** The Markdown renderer (golib `document`)
  now follows CommonMark for headers, thematic breaks, paragraphs, emphasis,
  lists and block quotes. Its extensions stay: header attributes (`{#anchor}`,
  `{!type}`), `#!` titles, definitions, `.` commands, data blocks and tables;
  header ids keep their underscores (`a_b_c`), so `Data()` and `Part()` paths
  do not change. What existing pages may need:
  - `+` starts a bullet list, like `-` and `*`. Numbered lists use `1.` or
    `1)`.
  - A nested list item must be indented to its parent's text: 2 spaces under
    `- `, 3 under `1. `. Less indentation makes it a sibling.
  - A line of `---` directly under a paragraph makes that paragraph an `<h2>`
    (setext header); `===` an `<h1>`. Put a blank line before a `---` meant as
    a rule. `---`, `***` and `___` now render `<hr>`; other lines starting
    with `--` are text, where they used to be dropped.
  - `.var`, `.csv`, `.bp` and `:` definitions start a block only after a
    blank line (or another block); directly under a paragraph line they are
    part of the paragraph.
  - Block quotes render as one `<blockquote>`, not one `<p class='quote'>` per
    line: style `blockquote` instead of `p.quote`.
  - Bold is `<strong>`, not `<b>`. `_x_` and `__x__` are emphasis too (not
    inside words, so `snake_case` is safe), and `~~x~~` is struck through.
  - Two trailing spaces or a trailing `\` make a line break, and `\` before
    punctuation makes it literal (`\*` is a `*`).

- **Math in Markdown pages** (golib `document`). Formulas are written in TeX
  between dollars, as in Pandoc: `$…$` inline, `$$…$$` display, and a
  formula between `$$` lines is a block of its own, whose lines are not
  Markdown (one may start with `+`, `-` or `>`). Emphasis, links and escapes
  are not looked for inside, so `$a_1$` and `$x*y$` keep their `_` and `*`.
  The page gets the TeX between `\(` `\)` or `\[` `\]`, in
  `<span class="math inline">`, `<span class="math display">` or
  `<div class="math display">`, for a script such as Temml or MathJax to
  typeset. Markdown pages are not OGDL templates, so `$` means nothing else
  there; in templates the delimiters stay `\( \)` and `\[ \]`.
  What existing pages may need: a `$` is still text when a space follows the
  opening one or comes before the closing one, or a digit follows the closing
  one (`$20 and $30`); other pairs of dollars in a paragraph now make a
  formula, so write the first as `\$`.
  In table cells a `|` inside a formula, and an escaped `\|`, no longer end
  the cell.
- `webapps/math`: the basic example site with math. `static/math.js` turns
  `\( \)`, `\[ \]` and the AMS environments into MathML with Temml 0.13.5,
  as Folio's TeX front end does (equations numbered beside the formula,
  `\label`, `\eqref`, page-wide `\newcommand`), with Noto Sans Math served
  from the site. `math.htm` and the Math section of `markdown.md` are the
  samples.
- `webapps/folio`: the math example site with Folio. Folio's math drop-in
  (`folio-math-tex.js`) shows the formulas on the screen, from the same
  `\( \)` and `\[ \]` and one `window.FolioTeX` (`static/folio-config.js`).
  A Markdown page has a print icon, which opens it in the `print` template
  (`?t=print`): Folio paginates it into A4 pages, with the title as running
  head and the page numbers at the foot, ready to print or to save as PDF
  (`static/print.css`). Folio's built files, with their provenance, are in
  `static/folio/`.
- Repository directories (Git, SVN) with an `index.*` or `readme.*` are
  served as on disk: an index is the page itself, and a readme gets the
  `document_dir` template with the listing. A repository directory with an
  `index.md` now renders with the `document` template, no longer
  `document_dir`; `index.html` and `index.ogdl` in a repository, served as raw
  bytes with no MIME type, now work. The page base (`R.urlbase`) stays on the
  directory. Needs golib `a817d46` or later.
- A link to a document section that does not exist is a 404, no longer an
  empty page; requests in large directories resolve much faster (golib
  `903454a`, see golib's `fn/CHANGELOG.md`).

- `$sql` (gosqlctx, golib `443d7fa`, `6a54688`): a connection is a member,
  `$sql.mahle.Rows(q, ...)`, `.Row`, `.Value`, `.Exec`; `Rows` gives
  `columns`, `n` and `rows`.
  `Exec` runs the template's statement with the request's values as
  arguments, on a connection with `write`, instead of building one from the
  request. The forms that named the connection as an argument
  (`$sql.Query2("mahle", ...)`, `Query1`, `Query`, `$sql.Exec("mahle",
  ...)`) are removed. See golib's `gosql/TODO.md`.
- A template's `$sql` queries end when the client goes away, not only at
  their timeout: each request's copy of the server context binds every
  value that has `WithContext(context.Context) any` (`ContextBinder`) to the
  request's context, and golib's gosql.Conns has it. `Exec` runs to its
  end.

### Security

- The static file handler never opens a repository path on the host. Inside
  a Git or SVN repository a file's path is its path in the repository, and
  the handler streamed it from disk: a file committed at `etc/passwd` served
  the host's `/etc/passwd`. Only a file on disk under the site root is
  streamed; repository files are read from the repository.
- Request interceptors (`httphook`) each get their own copy of the root. They
  got the server's shared root, and a `Get` on it from an interceptor changed
  it for every request at once.
- A template's assignments below a shared context entry stay in its request.
  The request context copied only the top level of the server context, so
  `$(brand.name=user)` (or an assignment through a loop variable over a
  shared list) changed the server context for every later request, of every
  user, until a reload, and concurrent requests raced on it. The request
  context now gets a deep copy of the server context (the data values are
  shared); about 1 µs a request for the intranet's context.
- Markdown documents (files in repositories among them) no longer evaluate
  template expressions with the request context, `$sql` among them:
  golib's `.var` is disabled (golib `a5ad578`).

### Fixed

- The static file handler answers 404 for a missing file instead of 500, and
  sends no error text to the client (it showed messages and, for some errors,
  absolute paths on the server); details go to the log. Repository files
  failed in it: the full read reused the node the first lookup had moved into
  the repository. Needs golib `76a1537` or later.

## [3.0.1] - 2026-11-18

### Fixed

- Remote functions of the `ogdlrf` section are callable again from templates
  as `$name.f(args)` (e.g. `$bleve.search(R.q)`). Since the move to ogdl v2
  such a call evaluated to nothing and no request was sent; the context now
  holds the `ogdlrf.Client` itself, reached through `Client.Member` (ogdl
  v2.3.0, now required).

- A request path that is not clean (`//`, `/./`, `/../`) is served as its
  cleaned form by `Serve` and `Run`, as in v1, instead of answered by
  ServeMux with a 301. Behind a proxy that adds a slash, such as Apache's
  `ProxyPass "/projects" "http://localhost:82/projects/"` (which forwards
  `/projects/rolf` as `/projects//rolf`), the 301 redirected the browser to
  the same URL forever ("redirected you too many times").

## [3.0.0] - 2026-11-13

**The module path is now `github.com/rveen/gserver/v3`, on ogdl v2**
(`github.com/rveen/ogdl/v2` v2.2.0). Imports change from `.../gserver/v2/...`
to `.../gserver/v3/...`. Config files written for v1 read as before, but
**templates that index a loop variable or an assigned node with `[0]` must be
updated** (see the template entry under *Changed*).

### Changed

- The API's ogdl types are v2's: `*ogdl.Graph` becomes `*ogdl.Node` in
  `Server.Config`, `Server.Context`, `Server.HostContexts`, `NewWithConfig`,
  `Request.Context`, `Request.Params`, `ctxreg.Factory` and `SessionContext`.
- `Server.Templates` holds `*ogdl.Template` (was `*ogdl.Graph`).
- Templates (pages, config, `templates.ogdl`, the `template()` built-in) are
  parsed with ogdl's `ParseTemplateV1`, so they mostly render as with ogdl
  v1: a failed expression renders nothing and the page goes on. The errors
  are now logged.
- **Breaking for templates:** a loop variable is now the element itself, not
  v1's wrapper node, so the `[0]` that v1 needed after it must go. Only a bare
  `$x` still prints as before; a longer path through `[0]` now selects the
  element's first child and renders empty (or, before a further index, the
  first character of a value). The same applies to a node assigned from a
  path, as in `$(item=q.rows[0])`. Update templates like this:
  - `$f[0].name`, `$if(f[0].type=="dir")` → `$f.name`, `$if(f.type=="dir")`
  - `$(item=q.rows[0])` … `$item[0].Code` → `$item.Code`
  - rows of `sql.Query` (values without column names): `$c[0][0]`,
    `$c[0][1]` → `$c[0]._name`, `$c[1]._name`, because a value with nothing
    below it, reached by a path, renders empty in v1 mode.
- Config and context files are read with `ogdl.ParseV1` (v1 text: `a b c` is
  a chain).

### Fixed

- A template that doesn't parse fails at load (config, `templates.ogdl`) or
  answers an error (file templates), instead of rendering silently wrong.
- A malformed `.conf` file, or a host context that doesn't parse, is reported
  instead of ignored.
- webapp: a stray `$end` in the navbar template cut off `</div></nav>`.

## [2.0.0] - 2026-11-12

**The module path is now `github.com/rveen/gserver/v2`**: imports change from
`github.com/rveen/gserver/...` to `github.com/rveen/gserver/v2/...`. Version
1.0.0 stays available under the old path. Everything below, up to 1.0.0, is
part of 2.0.0.

### Added

- **A library API for setting up a server**, so that a program built on
  gserver no longer does it by hand:
  - `Options` and `Open(Options)`: changes to the site directory, sets up
    logging, reads `.conf/config.ogdl`, `.conf/context.ogdl` and (new,
    optional) `.conf/templates.ogdl`, sets up sessions, installs the template
    context and creates the upload directory.
  - `Options.BindFlags` and `Options.ApplyConfig`: the command line and the
    `server` section of the config file, shared by every build. New: `-l`
    (key `logfile`) writes the log to a file.
  - `Assets`: serve the site, and read its `.conf`, from embedded files.
  - `Options.CheckPassword`: a build's own password check for the login form.
  - `Options.DocFilter`: post-processes the HTML of `DOCV`, `DocLinksV` and
    `docPartV`.
  - `Server.Handlers()` for a build's own router, `Server.Mux()` for the
    default routing, and `Run(srv, h)` to serve until SIGTERM or SIGINT.
- The template built-ins now include `DOCV`, `DocLinksV`, `docPartV`,
  `docDataPath` and `docDataHtml` (from KF).

### Changed (breaking)

- `Server.Serve(timeout int, router)` is now `Server.Serve(h)`, with the
  timeout in `Server.Timeout`; `Server.Shutdown()` is now
  `Server.Shutdown(ctx) error`. A `Shutdown` that arrives before `Serve` has
  started now stops it, instead of being lost.
- `ctxreg.Register` takes `func(cfg *ogdl.Graph) any`: a plugin is built from
  the server config.
- The template built-ins moved from the `context` package into `gserver`
  (`Server.InstallContext`); `context.ContextService` is gone.
- `docPart` and `docPartNoHeader` no longer log; `docPartNoHeader` logged the
  whole document.

### Fixed

- A context reload (`WatchContext`) dropped the remote functions of the
  `ogdlrf` section; they are now installed again, and the new context is
  complete before requests see it.
- With multiple hosts the `ogdlrf` functions were set on a nil global context;
  they now go into each host's context.
- The upload directory `.tmp` was created with mode 0644 (not searchable), and
  the reference server never created it.
- `-userdb sqlite`, as the help text offered, matched no user database and
  every login failed; it is now another name for `sql`.

### Security

- **The login cookie key is no longer a fixed value in the source.** The
  `userid` and `redirect` cookies were signed with a key published in this
  repository unless the program called `SetUserCookieKey`, so anyone could
  forge a login cookie for any user. The key now comes from
  `SetUserCookieKey`, else the `GSERVER_COOKIE_KEY` environment variable, else
  it is random for each run (with a warning; logins then end on restart).
  **Programs built on gserver are affected until rebuilt**; set
  `GSERVER_COOKIE_KEY` to keep logins across restarts.
- **Passwords are no longer logged.** A login attempt logged the submitted
  password, and with the `sql` user database also the stored and computed
  password hashes. It now logs only the user name.

### Changed

- **Session management is now part of this module**: the `session` package
  (`github.com/rveen/gserver/session`) replaces the `github.com/rveen/session2`
  dependency. It is a new implementation under the MIT license (session2
  derives from icza/session and is Apache 2.0), with the same API apart from
  the package name.
  - `Get` no longer returns a session that has outlived its timeout. Before,
    an expired session stayed usable until the periodic clean-up removed it,
    which with the default interval could take up to 30 minutes.
  - Eviction when `MaxSessions` is reached keeps a recency list instead of
    sorting all sessions, so it costs O(1) per session.
  - Programs that called `session2` directly alongside gserver (e.g. to count
    sessions with `Len()`) must switch too: the session store is a
    package-level global, so the two packages would not share it.
- **The reference server routes with the standard library's
  `net/http.ServeMux`** instead of fastroute + alice, which are no longer
  dependencies. Dispatch is unchanged, with two exceptions, both standard
  `ServeMux` behaviour:
  - a path that is not clean (`//x`, `/a/./b`, `/a/../b`) is answered with a
    301 to its cleaned form instead of being passed on as is;
  - `/files` (no trailing slash) is redirected to `/files/` instead of going
    to the dynamic handler.

### Removed

- **Built-in HTTPS (Let's Encrypt via certmagic) is gone; gserver serves plain
  HTTP only.** Put it behind a proxy that terminates TLS (Caddy, Apache httpd,
  nginx); the README's "Behind a proxy" section shows how. This removes the
  `rveen/certmagic` dependency and 13 indirect ones.
  - **Breaking API change:** `Server.Serve(secure bool, timeout int, router
    http.Handler, email string)` is now `Server.Serve(timeout int, router
    http.Handler)`. The `SecureHost` and `CertDir` fields are removed.
  - The `-S`, `-email` and `-certs` flags are removed. The matching
    `.conf/config.ogdl` keys `secure_host`, `email` and `certs` now stop the
    server at startup with a message saying to remove them, instead of
    silently serving HTTP to a site that expects HTTPS.
  - The systemd unit no longer passes `-certs` or creates
    `/var/lib/gserver/certs`.

### Fixed

- **A missing file is no longer answered with the directory's `index.*` under a
  200.** `GET /app/missing.js` returned `app/index.html` with `Content-Type:
  text/html` whenever the containing directory had an `index.*` or `readme.*`.
  Browsers only noticed for module scripts, where strict MIME checking rejects
  it; a stylesheet, image or source map at a stale path was silently accepted as
  a 200 carrying HTML, and every 404 in the application was invisible to logs and
  monitoring. The index fallback in `golib/fn/get.go` now applies only to path
  elements that are not naming a file — `docs/cap1`, `docs/1.2` and `docs/v0.98`
  continue into the index document as before. **Expect error rates to rise on
  first deploy: that is the fault becoming visible.**

- **A URL naming a directory now redirects to the same URL with a trailing
  slash** (301, GET and HEAD only, query preserved). Without it a browser given
  `/app` resolves every relative reference in the page against `/`, so
  `<script src="bundle.js">` requested `/bundle.js`. The probe uses the new
  literal `fn.FNode.IsDir`, so paths that merely resemble directories — `/doc`
  resolving to `doc.md`, `/doc/cap1`, a `_user` wildcard — are left alone. It
  runs after the auth check, so a 301 never reveals that a protected directory
  exists, and skips POST, which a client may reissue as a GET.

- **A directory with no `index.*` is served as a directory listing instead of
  `500 "Empty content"`.** Rendering a directory required a `dir` template in
  `.conf/config.ogdl`; without one the response was a 500 that blamed the
  request for a configuration gap. `gserver` now falls back to a built-in HTML
  listing — **a configured `dir` template still wins, so sites that have one are
  unaffected**. Entries beginning with `_` (path variables) are omitted and all
  names are HTML-escaped.

- **A zero-byte file is served as a 200 with an empty body.** The `len(content)
  == 0` test in `dynhandler.go` treated an empty `.txt` or placeholder `.js` as a
  server error. `Request.Process` now reports a genuine failure as an error, and
  a missing `document`/`data` template logs which template is missing rather than
  the misleading `Empty content`.

- **A directory holding several `index.*` files serves the right one.**
  `fn.index()` took the first match in readdir order, so a directory with both
  `index.css` and `index.html` answered the directory URL with the stylesheet.
  Candidates are now ranked: `index.*` before `readme.*`, then `.html`, `.htm`,
  `.md`, `.ogdl`, `.txt`, then anything else. A directory with a single candidate
  resolves exactly as before.

### Changed

- **The `-Fn` handler variants are now wrappers around a single implementation.**
  `statichandler-fn.go` and `dynhandler-fn.go` were copies of their base handlers
  that differed only in serving from a caller-supplied `*fn.FNode` rather than
  `srv.Root`, and the copies had drifted — `DynamicHandler` logged itself as
  `DynHandlerFn`. Both files are gone; `statichandler.go` and `dynhandler.go` each
  hold one unexported core taking an `fs *fn.FNode`, where `nil` selects
  `srv.Root`. `StaticFileHandler`, `StaticFileHandlerFn`, `DynamicHandler` and
  `DynamicHandlerFn` keep their signatures and behaviour, so callers such as
  `github.com/trukeio/gserver` are unaffected.

  A supplied `fs` continues to mean *trusted tree*: neither the `checkPath`
  login redirect nor the `httphook` interceptors run for it, and a miss falls
  back to `srv.Root`. That asymmetry predates this change and is now stated in
  the doc comments rather than left implicit in a duplicated file.

- **Static files are served with a uniform `Cache-Control: public, max-age=7200`.**
  `StaticFileHandlerFn` previously sent `max-age=36000` for embedded assets. The
  only effect is more frequent revalidation of embedded content.

- `StaticFileHandlerFn` and `DynamicHandlerFn` are deprecated. They remain for
  compatibility; new code should call the base handlers.

- **Startup and listener errors exit with status 1.** A missing
  `.conf/config.ogdl`, HTTPS without `-email`, or a port already in use used to
  log a line and exit 0, so a supervisor saw a clean stop and
  `Restart=on-failure` never fired. Errors are now written to stderr (even with
  `-log=false`) and the process exits 1. `Server.Serve` returns its error, `nil`
  after a regular `Shutdown()`; callers that ignore the result still compile.

- **Request log lines show the real client behind a local reverse proxy.** For
  requests from a loopback address carrying `X-Forwarded-For`, the address the
  proxy appended (the header's last entry) is logged instead of `127.0.0.1`. The
  header is ignored from any other peer, so remote clients cannot fake it. Only
  logging is affected; no access decision uses the client address.

### Added

- **`-root <dir>`**: change to the site directory at startup. All server paths
  (`.conf/*`, uploads, documents) are relative, so this replaces depending on
  the working directory.

- **Server options in `.conf/config.ogdl`.** Every flag except `-root` can be
  set in a `server` section (`host`, `secure_host`, `email`, `certs`,
  `timeout`, `session_timeout`, `max_sessions`, `userdb`, `multi`, `log`,
  `verbose`). Flags given on the command line win. An unknown key or invalid
  value stops startup; **an existing `server` section with other keys will now
  be rejected.**

- **Graceful shutdown on SIGTERM and SIGINT.** `srv.Shutdown()`, which existed
  but was never called, now runs on `systemctl stop` or Ctrl-C, so running
  requests finish; the process then exits 0.

- **`-certs <dir>`**: where Let's Encrypt certificates are stored (new
  `Server.CertDir`). The default, under `$HOME`, is fragile for a service user.

- Log lines carry no timestamp when running under journald (`JOURNAL_STREAM`
  set), which adds its own.

- `gserver/systemd/gserver@.service`: a template unit, one instance per site
  under `/srv/gserver/`, running as user `gserver` in Apache's group `www`
  (SUSE) with `CAP_NET_BIND_SERVICE`. The README documents installation, the config
  options and running behind Apache.

- Tests for the client address taken from `X-Forwarded-For`.

- Tests covering both handler branches: serving from an embedded `fs`, fallback
  to `srv.Root` on a miss, `404` when neither resolves, `checkPath` redirecting an
  anonymous request to `/login` when `fs` is `nil` and *not* redirecting when it
  is set, and `protect` returning `401`.

## [1.0.0] - 2026-07-10

The first tagged release. This file starts here: the project's earlier history
is untagged and is not documented below.

Session handling was reworked so that a server-side session exists only for
authenticated users. Some of the changes below are in the companion
`github.com/rveen/session2` package, released alongside this one as v1.1.0.

### Security

- **Closed an open redirect in the login handler.** `loginhandler.go` passed
  `r.FormValue("redirect")` straight to `http.Redirect`, so a link to
  `/login?redirect=https://evil.example` sent the user off-site immediately
  after a successful login. Redirect targets are now confined to a local path
  by `safeRedirect()`; anything else resolves to `/`.

- **Anonymous clients can no longer fill the session table.** Every request
  without a `sessid` cookie used to create and store a session. A client that
  ignores `Set-Cookie` — a crawler, or an attacker — created one session per
  request and could reach the 100 000 cap in about 100 seconds, after which
  every *new* visitor received `429 Number of open sessions exceeded` until the
  entries expired 30 minutes later. Existing cookie holders were unaffected, so
  the failure was easy to miss. Sessions are now created lazily, on the first
  request carrying an authenticated identity, and no unauthenticated code path
  writes to the table.

### Fixed

- **`WatchContext` no longer reinitialises the session manager.** Every write to
  `.conf/context.ogdl` called `srv.InitSessions()`, which discarded all stored
  sessions and reset `SessionTimeout` to its 30-minute default, silently
  undoing the `-ts` flag. Users were not logged out — identity lives in the
  signed `userid` cookie — but the `userACL` cache and any pending redirect
  were dropped, and the configured timeout was lost. A context reload now swaps
  only the context.

- **The session cap is enforced atomically.** `session2.Len() > srv.MaxSessions`
  followed by a separate `session2.Add()` was a check-then-act race, and the
  `>` comparison admitted `MaxSessions + 1` entries. The capacity check and the
  insert now happen under a single write lock inside `session2`.

- **`session2`'s global manager is swapped safely.** `Init()` reassigned a plain
  package variable that `Get`/`Add`/`Remove` read without synchronisation. It is
  now an `atomic.Pointer[manager]`.

- **The session map releases memory after a traffic spike.** Go maps never
  shrink their bucket array on delete, so a burst that filled the table raised
  the process floor permanently (~3.5 MB at 100 000 sessions, ~56 MB at one
  million). The cleaner now rebuilds the map once occupancy falls well below its
  high-water mark.

- **An unknown `Host` in multihost mode returns 500 instead of panicking.**
  `srv.HostContexts[r.Host]` could miss, leaving a nil parent context that
  `SessionContext` would dereference.

### Changed

- **At the session cap, the least recently used session is evicted** rather than
  new sessions being refused. A full table no longer locks out new logins; the
  displaced user re-authenticates transparently from their `userid` cookie.
  Eviction removes a small batch per scan so the cost is amortised across
  inserts. `Add` cannot fail, so the `429` response is gone — the surviving
  `nil` guard in `DynamicHandler`/`DynamicHandlerFn` now reports an unresolvable
  host context as `500`.

- **`MaxSessions` now bounds concurrent logins**, not anonymous traffic. The
  default of 100 000 is unchanged; measured cost is roughly 550 bytes per
  authenticated session, so the cap corresponds to about 55 MB.

- **The post-login redirect is stashed in a signed cookie** (`redirect`,
  `HttpOnly`, 600 s) instead of a session attribute. `/login` is reached
  anonymously, so a server-side stash would have reopened the path that lets an
  unauthenticated client allocate storage.

- `Request.Session` may now be `nil`, which is the normal case for an anonymous
  request.

### Added

- `-ms` flag on `gserver` and `gserver0` sets the maximum number of concurrently
  stored sessions. `0` leaves the default in place.
- `Server.SetMaxSessions(n)` adjusts the cap after `New()`, so flags applied
  after server construction take effect.
- `session2.Options.MaxSessions` and `session2.SetMaxSessions(n)`.
- Tests covering anonymous requests allocating no session, a 1000-request
  cookie-less flood leaving the table empty, lazy creation on authentication,
  redirect-stash round-tripping, open-redirect rejection, LRU eviction at the
  cap, map compaction, and the `Init` swap under `-race`.
