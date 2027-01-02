package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, `{"service":"go-example"}`)
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	srv := &http.Server{Addr: "0.0.0.0:" + port, Handler: mux}
	log.Printf("listening on :%s", port)
	// TLS terminates at the MiniCloud edge/ingress in front of this pod.
	log.Fatal(srv.ListenAndServe())
}
