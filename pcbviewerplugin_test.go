package gserver

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rveen/ogdl/v2"

	// The PCB viewer pages, registered as main.go registers them.
	_ "github.com/rveen/gserver/v3/hooks/pcbviewer"
)

// A KiCad demo board, from edesign-viewer's corpus (not in git): the tests
// skip without it.
const pcbDemo = "/files/go/src/github.com/rveen/edesign/corpus/demos/interf_u"

// pcbRoot is a site with the demo board in /kicad, /prot and, for
// multi-host mode, example.com/kicad.
func pcbRoot(t *testing.T) string {
	t.Helper()
	root := setupRoot(t)
	ents, err := os.ReadDir(pcbDemo)
	if err != nil {
		t.Skip("corpus not found: " + pcbDemo)
	}
	for _, dir := range []string{"kicad", "prot", "example.com/kicad"} {
		d := filepath.Join(root, dir)
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
		for _, e := range ents {
			if !e.Type().IsRegular() {
				continue
			}
			b, err := os.ReadFile(filepath.Join(pcbDemo, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(d, e.Name()), b, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	// no meshing (Node.js) in these tests, and a mesh cache of their own
	conf := filepath.Join(root, ".conf")
	if err := os.MkdirAll(conf, 0755); err != nil {
		t.Fatal(err)
	}
	cfg := "pcbviewer\n  mesh off\n  mesh_cache " + t.TempDir() + "\n  builds 1\n"
	if err := os.WriteFile(filepath.Join(conf, "config.ogdl"), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestPcbViewerPage(t *testing.T) {
	root := pcbRoot(t)
	h := newTestSrv(t, root).DynamicHandler(false)

	w := do(h, "/kicad/interf_u.kicad_pcb")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<title>interf_u</title>") {
		t.Fatalf("the page: got %d %.200q", w.Code, w.Body.String())
	}
	// the settings were read: meshing is off, and the page says so
	if !strings.Contains(w.Body.String(), "meshing is off on this server") {
		t.Error("the page has no note on its missing meshes")
	}
	if _, err := os.Stat(filepath.Join(root, ".pcbviewer-cache")); err != nil {
		t.Errorf("no page cache in the site: %v", err)
	}
	// the project: the same page, from the cache
	r := httptest.NewRequest("GET", "/kicad/interf_u.kicad_pro", nil)
	r.Header.Set("If-None-Match", w.Header().Get("ETag"))
	w2 := httptest.NewRecorder()
	h(w2, r)
	if w2.Code != 304 {
		t.Errorf("the project, revalidated: got %d, want 304", w2.Code)
	}
	// the schematic: the board's page, at its sheet
	if w := do(h, "/kicad/interf_u.kicad_sch"); w.Code != 302 || w.Header().Get("Location") != "/kicad/interf_u.kicad_pcb#sch=1" {
		t.Errorf("the schematic: got %d %q", w.Code, w.Header().Get("Location"))
	}
}

func TestPcbViewerRawIsTheFile(t *testing.T) {
	h := newTestSrv(t, pcbRoot(t)).DynamicHandler(false)
	if w := do(h, "/kicad/interf_u.kicad_pcb?m=raw"); w.Code != 200 || !strings.HasPrefix(w.Body.String(), "(kicad_pcb") {
		t.Errorf("raw: got %d %.40q", w.Code, w.Body.String())
	}
	// not a board: as before
	if w := do(h, "/kicad/interf_u.kicad_sym"); w.Code != 200 || strings.Contains(w.Body.String(), "<title>") {
		t.Errorf("another KiCad file: got %d %.40q", w.Code, w.Body.String())
	}
}

func TestPcbViewerRespectsProtectedPaths(t *testing.T) {
	h := newTestSrv(t, pcbRoot(t)).DynamicHandler(false)
	if w := do(h, "/prot/interf_u.kicad_pcb"); w.Code != 302 || !strings.HasPrefix(w.Header().Get("Location"), "/login") {
		t.Errorf("protected: got %d %q, want a redirect to /login", w.Code, w.Header().Get("Location"))
	}
}

func TestPcbViewerMultiHost(t *testing.T) {
	root := pcbRoot(t)
	os.Remove(filepath.Join(root, "kicad", "interf_u.kicad_pcb")) // only the host's
	srv := newTestSrv(t, root)
	srv.HostContexts = map[string]*ogdl.Node{"example.com": ogdl.New(nil)}
	h := srv.DynamicHandler(true)
	r := httptest.NewRequest("GET", "/kicad/interf_u.kicad_pcb", nil)
	r.Host = "example.com"
	w := httptest.NewRecorder()
	h(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<title>interf_u</title>") {
		t.Errorf("multi-host: got %d %.200q", w.Code, w.Body.String())
	}
}
