package ui

import (
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"strings"
)

// CompressedAssets serves the immutable scripts and styles packed by compress.mjs.
func CompressedAssets(files fs.FS, fallback http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if !strings.HasPrefix(name, "assets/") || !fs.ValidPath(name) ||
			(!strings.HasSuffix(name, ".js") && !strings.HasSuffix(name, ".css")) {
			fallback.ServeHTTP(w, r)
			return
		}
		file, err := files.Open(name + ".gz")
		if err != nil {
			fallback.ServeHTTP(w, r)
			return
		}
		defer file.Close()
		var body io.Reader = file
		w.Header().Add("Vary", "Accept-Encoding")
		// Only use an explicit gzip token. Fall back to identity for clients with quality parameters.
		compressed := false
		for coding := range strings.SplitSeq(r.Header.Get("Accept-Encoding"), ",") {
			if strings.EqualFold(strings.TrimSpace(coding), "gzip") {
				compressed = true
				break
			}
		}
		if compressed {
			w.Header().Set("Content-Encoding", "gzip")
		} else {
			reader, err := gzip.NewReader(file)
			if err != nil {
				http.Error(w, "invalid asset", http.StatusInternalServerError)
				return
			}
			defer reader.Close()
			body = reader
		}
		if strings.HasSuffix(name, ".js") {
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		} else {
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		}
		if r.Method != http.MethodHead {
			_, _ = io.Copy(w, body)
		}
	})
}
