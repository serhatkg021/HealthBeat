package httpapi_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHostInputLimits(t *testing.T) {
	a := newAPI(t)
	root, _ := a.login("root@x.test", "super_admin")
	org := a.createOrg(root, "A")
	body := func(changes map[string]any) map[string]any {
		b := map[string]any{"organization_id": org, "title": "h", "ip": "10.0.0.5", "mode": "pull", "interval_seconds": 30,
			"pull_port": 9443, "pull_endpoint": "/api/v1/status"}
		for k, v := range changes {
			b[k] = v
		}
		return b
	}
	for name, changes := range map[string]map[string]any{
		"endpoint pointing elsewhere": {"pull_endpoint": "@other.example/s"},
		"endpoint without a slash":    {"pull_endpoint": "status"},
		"link-local address":          {"ip": "169.254.169.254"},
		"NUL in the title":            {"title": "a\x00b"},
		"title too long":              {"title": strings.Repeat("ş", 201)},
		"interval too long":           {"interval_seconds": 86401},
		"interval overflowing int32":  {"interval_seconds": 1 << 40},
	} {
		if code := a.call("POST", "/api/v1/hosts", root, body(changes), nil); code != http.StatusBadRequest {
			t.Errorf("create with %s = %d, want 400", name, code)
		}
	}

	var host createdHost
	a.expect(201, "POST", "/api/v1/hosts", root, body(map[string]any{"title": strings.Repeat("ş", 200)}), &host)
	path := "/api/v1/hosts/" + host.ID.String()
	a.expect(400, "PUT", path, root, map[string]any{"ip": "169.254.169.254"}, nil)
	a.expect(400, "PUT", path, root, map[string]any{"title": "a\x00b"}, nil)
	a.expect(400, "PUT", path, root, map[string]any{"interval_seconds": 86401}, nil)
	a.expect(200, "PUT", path, root, map[string]any{"ip": "10.0.0.6"}, nil)

	// Push sunucusunun IP'si yalnızca bilgidir; server ona bağlanmaz.
	push := a.createPushHost(root, org, "push")
	a.expect(200, "PUT", "/api/v1/hosts/"+push.ID.String(), root, map[string]any{"ip": "169.254.10.1"}, nil)
}

// Geniş aralık gruplar hâlinde yazılır; istemci yine tek ve eksiksiz bir JSON dizisi alır.
func TestMetricRangeIsOneCompleteArray(t *testing.T) {
	a := newAPI(t)
	root, _ := a.login("root@x.test", "super_admin")
	host := a.createPushHost(root, a.createOrg(root, "A"), "h")
	path := "/api/v1/hosts/" + host.ID.String() + "/metrics?from=2020-01-01T00:00:00Z"

	var points []struct {
		Timestamp time.Time `json:"timestamp"`
	}
	a.expect(200, "GET", path, root, nil, &points)
	if points == nil || len(points) != 0 {
		t.Fatalf("empty range = %v, want []", points)
	}

	for _, n := range []int{2000, 4500} { // tam bir grup ve birkaç grup
		if _, err := a.pool.Exec(context.Background(),
			`DELETE FROM metrics WHERE host_id = $1`, host.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := a.pool.Exec(context.Background(),
			`INSERT INTO metrics (host_id, recorded_at, cpu_usage_pct, ram_usage_pct, disk_json)
			 SELECT $1, now() - g * interval '1 second', 1, 2, '[]' FROM generate_series(1, $2::int) g`, host.ID, n); err != nil {
			t.Fatal(err)
		}
		points = nil
		a.expect(200, "GET", path, root, nil, &points)
		if len(points) != n {
			t.Fatalf("%d points, want %d", len(points), n)
		}
	}
}
