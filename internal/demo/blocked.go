package demo

import (
	"encoding/json"
	"log"
	"net/http"
)

// Unavailable is what the demo says for anything a browser tab cannot do.
const Unavailable = "This isn't available in the browser demo. Install taxfold to use it."

// blockedPosts are the routes that cannot work in a browser: model features,
// live prices, reading scanned PDFs and backup. Entering a price by hand
// (/api/prices/manual) works, so it is not here.
var blockedPosts = map[string]bool{
	"/api/ask":                  true,
	"/api/ask/stream":           true,
	"/api/review/suggest":       true,
	"/api/settings/model":       true,
	"/api/import/scan":          true,
	"/api/backup":               true,
	"/api/prices":               true,
	"/api/prices/update":        true,
	"/api/prices/shares":        true,
	"/api/prices/shares/update": true,
}

// Block answers the routes that cannot work in a browser with the app's usual
// error shape, and turns a panic into a 500. In WebAssembly a panic nobody
// recovers ends the whole demo.
func Block(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				log.Printf("demo: %s %s panicked: %v", r.Method, r.URL.Path, v)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				json.NewEncoder(w).Encode(map[string]string{"error": "Something went wrong in the demo. Choose Start again."})
			}
		}()
		if r.Method == http.MethodPost && blockedPosts[r.URL.Path] {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": Unavailable})
			return
		}
		next.ServeHTTP(w, r)
	})
}
