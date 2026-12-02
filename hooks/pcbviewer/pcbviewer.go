// Package pcbviewer shows KiCad and Altium boards and projects as viewer
// pages (github.com/rveen/edesign-viewer), made on the server when one is
// clicked and kept in a page cache. Blank import it to enable:
//
//	import _ "github.com/rveen/gserver/v3/hooks/pcbviewer"
//
// It registers a golib/fn/httphook interceptor. A request for a
// .kicad_pcb, .PcbDoc, .kicad_pro or .PrjPcb is answered with the page of
// its board (see edesign-viewer/web); one for a schematic sheet
// (.kicad_sch, .SchDoc) is redirected to its board's page, at the sheet;
// without a board, the schematic is shown alone, in the same viewer.
// ?m=raw still returns the file, as gserver serves it. Files in a bare SVN repository inside the site are
// read at its latest revision; a path with a revision (@) is left to
// gserver.
//
// Settings, all optional, in the `pcbviewer` section of the site's
// .conf/config.ogdl:
//
//	pcbviewer
//	  cache .pcbviewer-cache      the page cache, from the site's folder
//	  cache_size 2G               bytes kept at most (K, M, G)
//	  builds 2                    pages made at once at most
//	  mesh_cache /path            the 3D meshes (default: edesign-viewer's)
//	  mesh on                     mesh the 3D models pages lack, in the
//	                              background (Node.js and occt-import-js;
//	                              "off": they show as blocks until meshstep
//	                              has made their meshes)
//	  node_modules /path          where occt-import-js is (default: where
//	                              meshstep looks: NODE_PATH, npm's global)
//	  brand Name                  the header's logo ("none": no logo)
//	  brands .conf/brands         where the brands are
package pcbviewer

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/rveen/edesign-viewer/brands"
	"github.com/rveen/edesign-viewer/vfs"
	"github.com/rveen/edesign-viewer/web"
	"github.com/rveen/golib/fn"
	"github.com/rveen/golib/fn/httphook"
	"github.com/rveen/ogdl/v2"
)

func init() { httphook.Register(serve) }

// a server per site root (one in practice; tests have several)
var servers sync.Map // root folder -> *server

type server struct {
	once  sync.Once
	web   *web.Server
	err   error
	sites sync.Map // folder -> *vfs.Site
}

func serve(root *fn.FNode, w http.ResponseWriter, rh *http.Request, reqPath string) bool {
	if rh.Method != http.MethodGet && rh.Method != http.MethodHead {
		return false
	}
	switch strings.ToLower(path.Ext(rh.URL.Path)) {
	case ".kicad_pcb", ".pcbdoc", ".kicad_pro", ".prjpcb", ".kicad_sch", ".schdoc":
	default:
		return false
	}
	if root.RootFs != nil { // a site served from embedded files
		return false
	}
	v, _ := servers.LoadOrStore(root.Root, &server{})
	s := v.(*server)
	s.once.Do(func() {
		s.web, s.err = setup(root.Root)
		if s.err != nil {
			log.Println("pcbviewer: not enabled:", s.err)
		}
	})
	if s.err != nil {
		return false
	}

	// The site's folder and the name in it. In multi-host mode reqPath is
	// host/path, and the host's site is the folder of that name.
	name := path.Clean("/" + rh.URL.Path)
	dir := root.Root
	if host, ok := strings.CutSuffix(filepath.ToSlash(reqPath), name); ok && host != "" {
		dir = filepath.Join(dir, filepath.FromSlash(host))
	}
	// gserver serves no dot or underscore elements here; revisions are its own
	for _, el := range strings.Split(name, "/")[1:] {
		if strings.HasPrefix(el, ".") || strings.HasPrefix(el, "_") || strings.Contains(el, "@") {
			return false
		}
	}
	site, err := s.site(dir)
	if err != nil {
		return false
	}
	return s.web.Serve(w, rh, dir, site.Snapshot(), name)
}

func (s *server) site(dir string) (*vfs.Site, error) {
	if v, ok := s.sites.Load(dir); ok {
		return v.(*vfs.Site), nil
	}
	st, err := vfs.OpenSite(dir)
	if err != nil {
		return nil, err
	}
	if v, loaded := s.sites.LoadOrStore(dir, st); loaded {
		st.Close()
		return v.(*vfs.Site), nil
	}
	return st, nil
}

// setup reads the settings in root's .conf/config.ogdl.
func setup(root string) (*web.Server, error) {
	cfg := web.Config{Cache: filepath.Join(root, ".pcbviewer-cache")}
	brandsDir := filepath.Join(root, ".conf", "brands")
	brand := ""
	file := filepath.Join(root, ".conf", "config.ogdl")
	b, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		g, err := ogdl.ParseV1(bytes.NewReader(b))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		if sec := g.Lookup("pcbviewer"); sec != nil {
			for _, n := range sec.Out {
				key, val := n.ThisString(), strings.TrimSpace(n.String())
				var err error
				switch key {
				case "cache":
					cfg.Cache = inRoot(root, val)
				case "cache_size":
					cfg.CacheSize, err = size(val)
				case "builds":
					cfg.Builds, err = strconv.Atoi(val)
				case "mesh_cache":
					cfg.MeshCache = inRoot(root, val)
				case "mesh":
					switch strings.ToLower(val) {
					case "on":
						cfg.NoMesh = false
					case "off":
						cfg.NoMesh = true
					default:
						err = errors.New(`"on" or "off"`)
					}
				case "node_modules":
					cfg.NodeModules = inRoot(root, val)
				case "brand":
					brand = val
				case "brands":
					brandsDir = inRoot(root, val)
				default:
					err = errors.New("unknown key")
				}
				if err != nil {
					return nil, fmt.Errorf("%s: pcbviewer.%s: %v", file, key, err)
				}
			}
		}
	}
	br, err := brands.Find(brandsDir, brand)
	if err != nil {
		return nil, err
	}
	if cfg.Logo, err = br.HTML(); err != nil {
		return nil, err
	}
	return web.New(cfg)
}

// inRoot is p, from the site's folder when relative.
func inRoot(root, p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(root, p)
}

// size reads 2G, 500M, 100K or a number of bytes.
func size(s string) (int64, error) {
	mult := int64(1)
	switch strings.ToUpper(s[len(s)-min(len(s), 1):]) {
	case "K":
		mult = 1 << 10
	case "M":
		mult = 1 << 20
	case "G":
		mult = 1 << 30
	}
	if mult > 1 {
		s = s[:len(s)-1]
	}
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("not a size: %q", s)
	}
	return n * mult, nil
}
