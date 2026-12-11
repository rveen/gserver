package gserver

import (
	"errors"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/rveen/golib/fn"
)

// StaticFileHandler returns a handler that processes static files from srv.Root.
//
// if host is true, the hostname is prepended to the path
// if userspace is true, the first element of a path is taken as a user
func (srv *Server) StaticFileHandler(host, userspace, protect bool) http.HandlerFunc {
	return srv.staticHandler(host, protect, nil)
}

// StaticFileHandlerFn returns a handler that processes static files from fs.
//
// if host is true, the hostname is prepended to the path
//
// Deprecated: retained for github.com/trukeio/gserver.
func (srv *Server) StaticFileHandlerFn(host bool, fs *fn.FNode) http.HandlerFunc {
	return srv.staticHandler(host, false, fs)
}

func (srv *Server) staticHandler(host, protect bool, fs *fn.FNode) http.HandlerFunc {

	return func(w http.ResponseWriter, r *http.Request) {

		// Needed?
		// path := filepath.Clean(r.URL.Path) : Windows shit
		path := r.URL.Path

		if host {
			path = r.Host + "/" + path
		}

		// Check that a valid user has been set
		if protect {
			u := UserCookieValue(r)
			if (u == "" || u == "nobody") && srv.DefaultUser == "" {
				http.Error(w, "Need to log in to access this content", 401)
				return
			}
		}

		// Get the file. We make a copy of the struct!
		fd := *srv.Root
		if fs != nil {
			fd = *fs
		}
		base := fd // GetMeta changes the node: phase 2b starts again from this
		file := &fd
		root := fd.Root

		// Phase 1: resolve path without reading content
		err := file.GetMeta(path)
		if err != nil {
			staticError(w, path, err)
			return
		}

		// Phase 2a: native-FS plain file — stream directly via http.ServeContent.
		//
		// Only for a file on disk under the root. Inside a Git or SVN
		// repository fn sets Root to the repository and Path to the path in
		// it: a file committed at etc/passwd has Path /etc/passwd, and opening
		// that would serve the host's file. Those are read by Get, below.
		if file.Type == "file" && file.RootFs == nil && file.Root == root &&
			strings.HasPrefix(file.Path, root) {
			f, err := os.Open(file.Path)
			if err != nil {
				staticError(w, path, err)
				return
			}
			defer f.Close()
			stat, err := f.Stat()
			if err != nil {
				staticError(w, path, err)
				return
			}
			ext := filepath.Ext(file.Path)
			w.Header().Set("Content-Type", mime.TypeByExtension(ext))
			w.Header().Set("Cache-Control", "public, max-age=7200")
			http.ServeContent(w, r, filepath.Base(file.Path), stat.ModTime(), f)
			log.Printf("StaticHandler #0 %s %s %t\n", path, clientAddr(r), protect)
			return
		}

		// Phase 2b: embedded FS, repository, or document/data — full read,
		// from a fresh node: inside a repository GetMeta has moved Root there.
		fd = base
		if err := file.Get(path); err != nil {
			staticError(w, path, err)
			return
		}
		if len(file.Content) == 0 {
			http.Error(w, "Zero length file", 500)
			return
		}
		ext := filepath.Ext(file.Path)
		w.Header().Set("Content-Type", mime.TypeByExtension(ext))
		w.Header().Set("Cache-Control", "public, max-age=7200")
		w.Write(file.Content)
		log.Printf("StaticHandler #0 %s %s %t\n", path, clientAddr(r), protect)
	}
}

// staticError answers a failed lookup: 404 for a path that names nothing, 500
// for anything else. The error itself goes to the log only. It used to be the
// response body, and every failure was a 500: a missing file answered "500"
// and an OS error showed the absolute path on the server.
func staticError(w http.ResponseWriter, path string, err error) {
	code := http.StatusInternalServerError
	if errors.Is(err, fs.ErrNotExist) {
		code = http.StatusNotFound
	} else {
		log.Printf("StaticHandler %s: %v\n", path, err)
	}
	http.Error(w, http.StatusText(code), code)
}
