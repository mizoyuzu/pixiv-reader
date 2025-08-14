package main

import (
	"bytes"
	"embed"
	"html/template"
	"net/http"
)

//go:embed templates/layout.html templates/index.html templates/search.html templates/novel.html templates/error.html
var templateFS embed.FS

var pageTemplates = map[string]*template.Template{}

func initTemplates() {
	for _, page := range []string{"index.html", "search.html", "novel.html", "error.html"} {
		pageTemplates[page] = template.Must(template.ParseFS(templateFS, "templates/layout.html", "templates/"+page))
	}
}

func renderPage(w http.ResponseWriter, page string, data any) {
	var buf bytes.Buffer
	if err := pageTemplates[page].ExecuteTemplate(&buf, "layout", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(buf.Bytes())
}

type errorPageData struct {
	Message template.HTML
}

func renderError(w http.ResponseWriter, message string) {
	renderPage(w, "error.html", errorPageData{Message: template.HTML(message)})
}
