package ui

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestCompressedAssets(t *testing.T) {
	var packed bytes.Buffer
	writer := gzip.NewWriter(&packed)
	writer.Write([]byte("script"))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{
		"assets/app.js.gz":  {Data: packed.Bytes()},
		"assets/app.css.gz": {Data: packed.Bytes()},
		"assets/icon.svg":   {Data: []byte("svg")},
	}
	handler := CompressedAssets(files, http.FileServerFS(files))
	for _, tc := range []struct{ method, file, accept, encoding, body string }{
		{"GET", "app.js", "br, gzip, deflate", "gzip", packed.String()},
		{"GET", "app.js", "gzip;q=0", "", "script"},
		{"GET", "app.css", "", "", "script"},
		{"HEAD", "app.js", "gzip", "gzip", ""},
		{"GET", "icon.svg", "gzip", "", "svg"},
	} {
		req := httptest.NewRequest(tc.method, "/assets/"+tc.file, nil)
		req.Header.Set("Accept-Encoding", tc.accept)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != 200 || w.Header().Get("Content-Encoding") != tc.encoding || w.Body.String() != tc.body {
			t.Fatalf("%s %s: %d %v", tc.file, tc.accept, w.Code, w.Header())
		}
	}
}
