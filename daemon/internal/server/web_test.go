package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOwnerCompanionServesOnlyBuiltFiles(t *testing.T) {
	dist := t.TempDir()
	assets := filepath.Join(dist, "assets")
	if err := os.Mkdir(assets, 0o700); err != nil {
		t.Fatal(err)
	}
	entry := `<link href="/assets/index-aa000123.css" rel="stylesheet"><link href="/gazedrop-512.png" rel="icon"><link href="/favicon.svg" rel="icon"><link href="/gazedrop-192.png" rel="apple-touch-icon"><link rel="manifest" href="/app.webmanifest"><script type="module" src="/assets/index-abc12345.js"></script>`
	for name, data := range map[string]string{"index.html": entry, "favicon.svg": "<svg/>", "gazedrop-192.png": "192", "gazedrop-512.png": "512", "app.webmanifest": "{}", "lucide-LICENSE.txt": "license", "assets/index-aa000123.css": "body{}", "assets/index-abc12345.js": "export {};", "assets/unused-abc12345.js": "private", ".env": "private"} {
		if err := os.WriteFile(filepath.Join(dist, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const notice = "Third-party license fixture"
	if err := os.WriteFile(filepath.Join(dist, "third-party-LICENSE.txt"), []byte(notice), 0o600); err != nil {
		t.Fatal(err)
	}
	ui, err := LoadWebUI(dist)
	if err != nil {
		t.Fatal(err)
	}
	s := New(Config{WebUI: ui, DisableMDNS: true, DisableNotify: true, DisableScan: true})
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	defer s.Stop()
	resp, err := ts.Client().Get(ts.URL + "/third-party-LICENSE.txt")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || string(data) != notice || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
		t.Fatal("companion did not serve the bundled third-party notices")
	}
	for route, want := range map[string]int{"/": 200, "/index.html": 200, "/favicon.svg": 200, "/gazedrop-192.png": 200, "/gazedrop-512.png": 200, "/gazedrop-999.png": 404, "/app.webmanifest": 200, "/lucide-LICENSE.txt": 200, "/assets/index-abc12345.js": 200, "/assets/index-aa000123.css": 200, "/assets/": 404, "/.env": 404, "/assets/unused-abc12345.js": 404, "/api/v1/unknown": 404, "/src/main.tsx": 404, "/assets/%2e%2e%2f.env": 404, "/api/v1/health": 200} {
		resp, err := ts.Client().Get(ts.URL + route)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != want || string(body) == "private" {
			t.Fatalf("%s status %d", route, resp.StatusCode)
		}
		if route == "/" && string(body) != entry {
			t.Fatal("wrong index response")
		}
		if route == "/app.webmanifest" && resp.Header.Get("Content-Type") != "application/manifest+json" {
			t.Fatal("unexpected web manifest content type")
		}
		if route == "/assets/index-abc12345.js" && !strings.Contains(resp.Header.Get("Content-Type"), "javascript") {
			t.Fatal("unexpected JavaScript content type")
		}
	}
	for _, route := range []string{"/", "/gazedrop-192.png", "/gazedrop-512.png", "/assets/index-abc12345.js", "/lucide-LICENSE.txt", "/third-party-LICENSE.txt"} {
		req := httptest.NewRequest("GET", route, nil)
		req.RemoteAddr = "192.0.2.5:50000"
		req.Host = "192.0.2.6:9499"
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatalf("remote %s status %d", route, w.Code)
		}
	}
	noWeb := New(Config{DisableMDNS: true, DisableNotify: true, DisableScan: true})
	defer noWeb.Stop()
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr, req.Host = "127.0.0.1:50000", "127.0.0.1:9499"
	w := httptest.NewRecorder()
	noWeb.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("web disabled status %d", w.Code)
	}
}

func TestWebBuildRejectsLinkedOrNonBuildAssets(t *testing.T) {
	dist := t.TempDir()
	if err := os.Mkdir(filepath.Join(dist, "assets"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeEntry := func(src string) {
		t.Helper()
		err := os.WriteFile(filepath.Join(dist, "index.html"), []byte(`<script src="`+src+`"></script>`), 0o600)
		if err != nil {
			t.Fatal(err)
		}
	}
	writeEntry("/src/main.tsx")
	if _, err := LoadWebUI(dist); err == nil {
		t.Fatal("accepted development source")
	}
	writeEntry("/assets/entry-abc12345.js")
	secret := filepath.Join(t.TempDir(), "private")
	if err := os.WriteFile(secret, []byte("test fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(dist, "assets", "entry-abc12345.js")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if _, err := LoadWebUI(dist); err == nil {
		t.Fatal("accepted symlinked asset")
	}
}
