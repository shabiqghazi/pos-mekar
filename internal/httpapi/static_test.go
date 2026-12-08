package httpapi

import (
	"mime"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

// Registry Windows yang salah (.js/.mjs = text/plain) tidak boleh memengaruhi tipe file web.
func TestStaticContentTypeIgnoresRegistry(t *testing.T) {
	_ = mime.AddExtensionType(".js", "text/plain")
	_ = mime.AddExtensionType(".mjs", "text/plain")
	_ = mime.AddExtensionType(".css", "text/plain")
	s := &Server{}
	h := s.Handler(fstest.MapFS{"kasir/app.js": {Data: []byte("x")}, "vendor/preact/preact.mjs": {Data: []byte("x")}, "shared/app.css": {Data: []byte("x")}})
	for path, want := range map[string]string{"/kasir/app.js": "text/javascript; charset=utf-8", "/vendor/preact/preact.mjs": "text/javascript; charset=utf-8", "/shared/app.css": "text/css; charset=utf-8", "/favicon.ico": "image/svg+xml"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if got := w.Header().Get("Content-Type"); got != want || w.Code != 200 {
			t.Errorf("%s: %d %q, want %q", path, w.Code, got, want)
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: nosniff hilang", path)
		}
	}
}
