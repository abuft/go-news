package main

import (
	"log"
	"net/http"

	"github.com/abuft/go-news/api/openapi"
	"github.com/abuft/go-news/api/web"
)

func main() {
	mux := http.NewServeMux()
	openapi.Register(mux)
	mux.Handle("/", http.FileServer(http.FS(web.FS())))

	log.Println("starting documentation preview on http://127.0.0.1:18099")
	if err := http.ListenAndServe("127.0.0.1:18099", mux); err != nil {
		log.Fatal(err)
	}
}
