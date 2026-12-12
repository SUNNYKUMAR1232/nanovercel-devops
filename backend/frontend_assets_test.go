package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestCompactAssets(t *testing.T) {
	const source = "console.log('NanoVercel')"
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	if _, err := io.WriteString(gz, source); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{
		"assets/app.js.gz":  {Data: archive.Bytes()},
		"assets/app.css.gz": {Data: archive.Bytes()},
		"assets/plain.js":   {Data: []byte(source)},
	}
	handler := withGzip(frontendAssets(http.FS(files)))
	for _, tc := range []struct {
		file, encoding, method, byteRange string
		status                            int
		compressed                        bool
	}{
		{"app.js", "br, gzip", "GET", "", 200, true},
		{"app.css", "GZip;q=0.8", "GET", "", 200, true},
		{"app.js", "gzip;q=0, *;q=1", "GET", "", 200, false},
		{"app.js", "", "GET", "bytes=0-2", 206, false},
		{"app.js", "gzip", "HEAD", "", 200, true},
		{"app.js", "", "HEAD", "", 200, false},
		{"plain.js", "", "GET", "", 200, false},
		{"missing.js", "gzip", "GET", "", 404, false},
	} {
		r := httptest.NewRequest(tc.method, "/assets/"+tc.file, nil)
		r.Header.Set("Accept-Encoding", tc.encoding)
		r.Header.Set("Range", tc.byteRange)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status || (w.Header().Get("Content-Encoding") == "gzip") != tc.compressed {
			t.Fatalf("%+v: %d %v", tc, w.Code, w.Header())
		}
		if tc.status == 404 {
			continue
		}
		if strings.HasPrefix(tc.file, "app.") && w.Header().Get("Vary") != "Accept-Encoding" {
			t.Fatal("missing Vary header")
		}
		if tc.method == "HEAD" {
			if w.Body.Len() != 0 {
				t.Fatal("HEAD body")
			}
			continue
		}
		expected := []byte(source)
		if tc.compressed {
			expected = archive.Bytes()
		}
		if tc.byteRange != "" {
			expected = expected[:3]
		}
		if !bytes.Equal(expected, w.Body.Bytes()) {
			t.Fatalf("incorrect content: %+v", tc)
		}
	}
}
