package httpapi

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

const uiMissing = `<!doctype html><title>SurfSpot</title>
<p>The UI has not been built. Run <code>make ui</code> (or <code>make run</code>), or use
<code>cd web &amp;&amp; npm start</code> for the dev server. The API is available under <code>/api</code>.</p>`

// SPA serves the built Angular app from assets. Unknown paths fall back to
// index.html so client-side routes work on reload. Hashed assets are cached;
// index.html is not.
func SPA(assets fs.FS) http.Handler {
	files := http.FileServerFS(assets)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if st, err := fs.Stat(assets, name); err == nil && !st.IsDir() {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				files.ServeHTTP(w, r)
				return
			}
		}
		index, err := fs.ReadFile(assets, "index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		if err != nil {
			w.Write([]byte(uiMissing))
			return
		}
		w.Write(index)
	})
}
