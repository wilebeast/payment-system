package main

import (
	"log"
	"net/http"
	"os"

	"payment-system/internal/httpapi"
	"payment-system/internal/service"
)

func main() {
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}

	app := service.NewApp()
	server := httpapi.NewServer(app)

	log.Printf("payment server listening on http://%s", addr)
	if err := http.ListenAndServe(addr, server); err != nil {
		log.Fatal(err)
	}
}
