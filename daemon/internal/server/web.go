package server

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"
)

var webBundle = regexp.MustCompile(`^assets/[a-zA-Z0-9_-]+-[a-zA-Z0-9_-]{6,}\.(js|css|woff2|woff|png|svg|webp|avif)$`)

// LoadWebUI snapshots the files referenced by the built entry page. Request
// paths are looked up in this map and are never used as filesystem paths.
func LoadWebUI(dir string) (http.Handler, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	assets := make(map[string][]byte)
	load := func(name string) error {
		if _, ok := assets["/"+name]; ok {
			return nil
		}
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("web asset must be a regular file")
		}
		file, err := root.Open(name)
		if err != nil {
			return err
		}
		defer file.Close()
		actual, err := file.Stat()
		if err != nil || !os.SameFile(info, actual) {
			return errors.New("web asset changed during startup")
		}
		const maxAsset = 64 << 20
		data, err := io.ReadAll(io.LimitReader(file, maxAsset+1))
		if err != nil || len(data) > maxAsset {
			return fmt.Errorf("could not load web asset %s", name)
		}
		assets["/"+name] = data
		return nil
	}
	if err := load("index.html"); err != nil {
		return nil, err
	}
	if info, err := root.Lstat("assets"); err != nil || !info.IsDir() {
		return nil, errors.New("missing web build assets directory")
	}

	page := html.NewTokenizer(bytes.NewReader(assets["/index.html"]))
	hasEntry := false
	for {
		kind := page.Next()
		if kind == html.ErrorToken {
			if !errors.Is(page.Err(), io.EOF) {
				return nil, page.Err()
			}
			break
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		tag := page.Token()
		if tag.Data != "script" && tag.Data != "link" {
			continue
		}
		for _, attr := range tag.Attr {
			if (tag.Data != "script" || attr.Key != "src") && (tag.Data != "link" || attr.Key != "href") {
				continue
			}
			name := strings.TrimPrefix(attr.Val, "/")
			switch name {
			case "favicon.svg", "app.webmanifest", "gazedrop-192.png", "gazedrop-512.png", "third-party-LICENSE.txt":
			default:
				if !webBundle.MatchString(name) {
					return nil, errors.New("web entry references an unsupported asset")
				}
			}
			if err := load(name); err != nil {
				return nil, err
			}
			if tag.Data == "script" && strings.HasSuffix(name, ".js") {
				hasEntry = true
			}
		}
	}
	if !hasEntry {
		return nil, errors.New("web entry does not reference built JavaScript")
	}
	for _, notice := range []string{"lucide-LICENSE.txt", "third-party-LICENSE.txt"} {
		if err := load(notice); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	assets["/"] = assets["/index.html"]
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := assets[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		name := r.URL.Path
		if name == "/" {
			name = "/index.html"
		}
		mediaType := mime.TypeByExtension(path.Ext(name))
		if name == "/app.webmanifest" {
			mediaType = "application/manifest+json"
		}
		w.Header().Set("Content-Type", mediaType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		if strings.HasPrefix(name, "/assets/") {
			w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		}
		http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(data))
	}), nil
}
