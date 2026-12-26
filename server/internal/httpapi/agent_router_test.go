package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"healthbeat-server/internal/httpapi"
)

// Dışarıya açık portun rotaları burada tek tek sayılır: agentRoutes'a yeni bir rota eklemek bilinçli bir karar olmalı.
var publicRoutes = map[string]bool{
	"GET /healthz":         true,
	"GET /readyz":          true,
	"POST /api/v1/metrics": true,
	"GET /agent/download/{version}/{filename}": true,
}

// router.go'da kayıtlı her rota AgentRouter'da denenir: yukarıdakiler dışında hepsi, geçerli bir süper admin token'ıyla
// bile 404'tür ve yanıt bilinmeyen bir adresinkiyle aynıdır.
func TestAgentRouterHidesEveryPanelRoute(t *testing.T) {
	src, err := os.ReadFile("router.go")
	if err != nil {
		t.Fatal(err)
	}
	code := strings.ReplaceAll(string(src), `"GET "+AgentDownloadPath+"`, `"GET `+httpapi.AgentDownloadPath)
	routes := regexp.MustCompile(`HandleFunc\("([A-Z]+ [^"]+)"`).FindAllStringSubmatch(code, -1)
	if len(routes) < 80 {
		t.Fatalf("found %d routes in router.go; the pattern no longer matches", len(routes))
	}

	a := newAPI(t)
	root, _ := a.login("root@x.test", "super_admin")
	agent := a.deps.AgentRouter()
	call := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+root)
		rec := httptest.NewRecorder()
		agent.ServeHTTP(rec, req)
		return rec
	}
	unknown := call("GET", "/no/such/path").Body.String()

	seen := map[string]bool{}
	fill := regexp.MustCompile(`\{[^}]+\}`)
	for _, m := range routes {
		route := m[1]
		method, path, _ := strings.Cut(route, " ")
		if publicRoutes[route] {
			seen[route] = true
			continue
		}
		// "GET /api/v1/metrics" gibi, yolu agent rotasıyla aynı olan bir panel rotası 405 olurdu; bugün yok.
		rec := call(method, fill.ReplaceAllString(path, "00000000-0000-0000-0000-000000000001"))
		if rec.Code != http.StatusNotFound || rec.Body.String() != unknown {
			t.Errorf("%s = %d %q on the agent port, want the plain 404", route, rec.Code, rec.Body.String())
		}
	}
	if len(seen) != len(publicRoutes) {
		t.Fatalf("public routes in router.go = %v, want all of %v", seen, publicRoutes)
	}
}

// Agent'lar için iki port aynı davranır: rapor kabul edilir, sağlık adresleri yanıt verir.
func TestAgentRouterAcceptsReports(t *testing.T) {
	a := newAPI(t)
	root, _ := a.login("root@x.test", "super_admin")
	host := a.createPushHost(root, a.createOrg(root, "o"), "h")

	full := a.handler
	a.handler = a.deps.AgentRouter()
	a.expect(204, "POST", "/api/v1/metrics", host.APIToken, map[string]any{"cpu_usage_pct": 42, "ram_usage_pct": 1, "disk": []any{}}, nil, "X-Host-ID", host.ID.String())
	a.expect(401, "POST", "/api/v1/metrics", "wrong", map[string]any{"cpu_usage_pct": 1, "ram_usage_pct": 1, "disk": []any{}}, nil, "X-Host-ID", host.ID.String())
	a.expect(200, "GET", "/healthz", "", nil, nil)
	a.expect(200, "GET", "/readyz", "", nil, nil)

	a.handler = full
	var latest struct {
		CPU float64 `json:"cpu_usage_pct"`
	}
	a.expect(200, "GET", "/api/v1/hosts/"+host.ID.String()+"/metrics/latest", root, nil, &latest)
	if latest.CPU != 42 {
		t.Fatalf("latest cpu = %v, want the report sent to the agent port (42)", latest.CPU)
	}
}
