package api

import (
	"net/http"
	"path"
	"strings"

	"anqiong/internal/scan"
	"anqiong/internal/web"
)

func (s *Server) serveSPA(w http.ResponseWriter, r *http.Request) {
	clean := path.Clean("/" + r.URL.Path)
	if strings.Contains(clean, "..") {
		fail(w, http.StatusBadRequest, "非法路径")
		return
	}
	name := strings.TrimPrefix(clean, "/")
	if name == "" {
		name = "index.html"
	}
	data, err := web.FS.ReadFile("dist/" + name)
	if err != nil {
		name = "index.html"
		data, err = web.FS.ReadFile("dist/index.html")
		if err != nil {
			fail(w, http.StatusNotFound, "前端资源缺失")
			return
		}
	}
	switch {
	case strings.HasSuffix(name, ".html"):
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Clear-Site-Data", "\"cache\"")
	case strings.HasSuffix(name, ".css"):
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
	case strings.HasSuffix(name, ".js"):
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
	case strings.HasSuffix(name, ".svg"):
		w.Header().Set("Content-Type", "image/svg+xml")
	case strings.HasSuffix(name, ".png"):
		w.Header().Set("Content-Type", "image/png")
	}
	_, _ = w.Write(data)
}

func allChecks() []scan.Check { return scan.AllChecks() }

func defaultChecks() []string { return scan.DefaultCheckIDs() }
