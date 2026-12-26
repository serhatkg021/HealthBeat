package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"healthbeat-server/internal/config"
	"healthbeat-server/internal/httpapi"
)

// Hangi adres neyi sunar: panel API'si (giriş seçenekleri) ve agent raporu her düzende denenir.
func TestListenersServeAgentsAndPanelSeparately(t *testing.T) {
	deps := httpapi.NewDeps(nil, nil, nil, httpapi.RateLimits{}, nil)
	const panelOrigin = "https://panel.example.com"

	for name, tc := range map[string]struct {
		panelAddr string
		public    bool
		// adres → panel API'si açık mı
		want map[string]bool
	}{
		"single port":            {"", false, map[string]bool{":8443": true}},
		"single port, public":    {"", true, map[string]bool{":8443": true}},
		"separate ports":         {":8444", false, map[string]bool{":8443": false, ":8444": true}},
		"separate ports, public": {":8444", true, map[string]bool{":8443": true, ":8444": true}},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := &config.Config{HTTPAddr: ":8443", PanelHTTPAddr: tc.panelAddr, PublicPanelAPI: tc.public, CORSAllowedOrigins: []string{panelOrigin}}
			servers := newServers(cfg, deps, nil)
			if len(servers) != len(tc.want) {
				t.Fatalf("%d listeners, want %d", len(servers), len(tc.want))
			}
			for _, s := range servers {
				panel, known := tc.want[s.http.Addr]
				if !known {
					t.Fatalf("unexpected listener on %s", s.http.Addr)
				}
				get := func(method, path string) *httptest.ResponseRecorder {
					req := httptest.NewRequest(method, path, nil)
					req.Header.Set("Origin", panelOrigin)
					rec := httptest.NewRecorder()
					s.http.Handler.ServeHTTP(rec, req)
					return rec
				}
				want := http.StatusNotFound
				if panel {
					want = http.StatusOK
				}
				rec := get(http.MethodGet, "/api/v1/auth/options")
				if rec.Code != want {
					t.Errorf("%s: panel API = %d, want %d", s.http.Addr, rec.Code, want)
				}
				// Panel API'si sunmayan port, tarayıcıya CORS izni de vermez.
				if cors := rec.Header().Get("Access-Control-Allow-Origin") != ""; cors != panel {
					t.Errorf("%s: CORS header present = %v, want %v", s.http.Addr, cors, panel)
				}
				if rec := get(http.MethodPost, "/api/v1/metrics"); rec.Code != http.StatusUnauthorized {
					t.Errorf("%s: agent report without a token = %d, want 401", s.http.Addr, rec.Code)
				}
				if rec := get(http.MethodGet, "/healthz"); rec.Code != http.StatusOK {
					t.Errorf("%s: healthz = %d", s.http.Addr, rec.Code)
				}
			}
		})
	}
}
