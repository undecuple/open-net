package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The status page and the stats feed are read-only, like /healthz, /metrics and /api/rooms: GET and HEAD are
// answered, anything else is 405 with Allow (RFC 9110 sections 9.3 and 15.5.6), and HEAD sends no body.
func TestStatusPageAndStatsMethods(t *testing.T) {
	s := NewServer(10, false)
	s.httpToken = "sesame"
	h := s.HTTP()
	for _, path := range []string{"/", "/api/stats"} {
		types := map[string]string{}
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(method, path+"?token=sesame", nil))
			if w.Code != http.StatusOK {
				t.Errorf("%s %s: got %d, want 200", method, path, w.Code)
			}
			if method == http.MethodHead && w.Body.Len() != 0 {
				t.Errorf("HEAD %s sent a body of %d bytes", path, w.Body.Len())
			}
			if method == http.MethodGet && w.Body.Len() == 0 {
				t.Errorf("GET %s sent no body", path)
			}
			types[method] = w.Header().Get("Content-Type")
		}
		// RFC 9110 section 9.3.2: HEAD sends the header fields GET would, except ones only the content decides
		if types[http.MethodHead] == "" || types[http.MethodHead] != types[http.MethodGet] {
			t.Errorf("%s: HEAD Content-Type %q, GET %q", path, types[http.MethodHead], types[http.MethodGet])
		}
		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(method, path+"?token=sesame", nil))
			if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET, HEAD" {
				t.Errorf("%s %s: got %d Allow %q, want 405 and Allow: GET, HEAD", method, path, w.Code, w.Header().Get("Allow"))
			}
		}
		// the token check still comes first, so a refused request learns nothing about the methods
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		if w.Code != http.StatusUnauthorized || w.Header().Get("Allow") != "" {
			t.Errorf("POST %s without the token: got %d Allow %q, want 401 and no Allow", path, w.Code, w.Header().Get("Allow"))
		}
	}
	// a path that is not on the page is still 404, whatever the method
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/nothing?token=sesame", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("POST /nothing: got %d, want 404", w.Code)
	}
}
