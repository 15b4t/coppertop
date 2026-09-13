package main

import "net/http"

// withCORS lets a browser-hosted frontend on one of origins call the plain
// HTTP API (upload/save/download) cross-origin. It reuses the same
// allowlist as the WS Origin check (docs/architecture/session-and-protocol.md's
// "Authorization and tenancy": "explicit allowlist" applies
// here too) -- there is no default-permissive fallback.
func withCORS(origins []string, next http.Handler) http.Handler {
	allowed := make(map[string]bool, len(origins))
	for _, o := range origins {
		allowed[o] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if allowed[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			// Every method the route table in main.go's newMux actually
			// registers (PATCH: rename project/edit net class; DELETE:
			// delete project/net class/net-class pattern; PUT: design
			// rule presets) -- not just the two the API started with. A
			// method missing here fails client-side on the preflight's own
			// method check even though the OPTIONS response itself still
			// returns 204, which is why this was easy to miss.
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
