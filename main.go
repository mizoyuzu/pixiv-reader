package main

import (
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
)

const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/108.0.0.0 Safari/537.36"

func handleIndex(w http.ResponseWriter, r *http.Request) {
	renderPage(w, "index.html", struct{}{})
}

func main() {
	initTemplates()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", handleIndex)
	mux.HandleFunc("GET /search", handleSearch)
	mux.HandleFunc("GET /novel/{novelID}", handleNovel)

	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		<-sig
		scraper.close()
		os.Exit(0)
	}()

	log.Println("Running on http://0.0.0.0:5005")
	if err := http.ListenAndServe("0.0.0.0:5005", mux); err != nil {
		scraper.close()
		log.Fatal(err)
	}
}
