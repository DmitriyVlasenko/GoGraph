// Command web forwards a demo request to a second local HTTP service.
package main

import (
	"log"
	"net/http"
	"time"
)

var client = &http.Client{Timeout: 3 * time.Second}

func main() {
	http.HandleFunc("POST /session", session)
	log.Fatal(http.ListenAndServe("127.0.0.1:8088", nil))
}

func session(w http.ResponseWriter, r *http.Request) {
	resp, err := client.Post("http://127.0.0.1:8089/login", "text/plain", nil)
	if err != nil {
		http.Error(w, "login unavailable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	w.WriteHeader(resp.StatusCode)
}
