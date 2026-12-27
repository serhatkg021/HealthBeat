package httpapi_test

import (
	"testing"

	"github.com/google/uuid"

	"healthbeat-server/internal/store"
)

type defaultThreshold struct {
	ID       uuid.UUID `json:"id"`
	Warning  float64   `json:"warning_level"`
	Critical float64   `json:"critical_level"`
	Duration *int      `json:"duration_seconds"`
	Off      bool      `json:"off"`
}

// Organizasyonun eşiği sunucuda kapatılınca açık alert sonraki raporda kapanır, değer yüksek kaldıkça yeniden açılmaz;
// diske özel eşik çalışmaya devam eder. Kapatma kaldırılınca sunucu yeniden devralır.
func TestSwitchingOffAThresholdOnOneHost(t *testing.T) {
	a := newAPI(t)
	root, _ := a.login("root@x.test", "super_admin")
	org := a.createOrg(root, "A")
	x, y := a.createPushHost(root, org, "x"), a.createPushHost(root, org, "y")
	for _, metric := range []string{"cpu", "disk"} {
		a.expect(201, "POST", "/api/v1/thresholds", root,
			map[string]any{"organization_id": org, "metric_type": metric, "warning_level": 50, "critical_level": 90}, nil)
	}
	set := func(body map[string]any) {
		t.Helper()
		a.expect(200, "PUT", "/api/v1/hosts/"+x.ID.String()+"/thresholds", root, body, nil)
	}
	report := func(c createdHost) {
		t.Helper()
		body := metrics(95, 10)
		body["disk"] = []any{
			map[string]any{"mount": "/", "used_pct": 95, "total": 1000, "free": 50},
			map[string]any{"mount": "/yedek", "used_pct": 95, "total": 1000, "free": 50},
		}
		a.expect(204, "POST", "/api/v1/metrics", c.APIToken, body, nil, "X-Host-ID", c.ID.String())
	}
	open := func(c createdHost) map[string]bool { // "tür konu"
		t.Helper()
		var list []struct {
			HostID  uuid.UUID `json:"host_id"`
			Type    string    `json:"alert_type"`
			Subject string    `json:"subject"`
		}
		a.expect(200, "GET", "/api/v1/alerts?status=open", root, nil, &list)
		out := map[string]bool{}
		for _, al := range list {
			if al.HostID == c.ID {
				out[al.Type+" "+al.Subject] = true
			}
		}
		return out
	}

	report(x)
	report(y)
	if got := open(x); len(got) != 3 {
		t.Fatalf("before switching off: %v, want cpu and both mounts", got)
	}

	off := map[string]any{"off": true}
	set(map[string]any{"thresholds": map[string]any{"cpu": off, "disk": off},
		"mount_thresholds": map[string]any{"/yedek": map[string]any{"warning_level": 80, "critical_level": 90}}})
	for i := 0; i < 2; i++ { // ikinci rapor: yeniden açılmaz
		report(x)
		if got := open(x); len(got) != 1 || !got["disk /yedek"] {
			t.Fatalf("report %d after switching off: %v, want only the mount with its own threshold", i+1, got)
		}
	}
	report(y)
	if got := open(y); len(got) != 3 {
		t.Fatalf("the other host: %v, want it unaffected", got)
	}
	view := a.hostThresholds(root, x.ID)["cpu"]
	if view.Custom == nil || !view.Custom.Off || view.Default == nil || *view.Default != (thresholdLevels{Warning: 50, Critical: 90}) {
		t.Fatalf("cpu = custom %+v default %+v, want off over 50/90", view.Custom, view.Default)
	}

	set(map[string]any{"thresholds": map[string]any{"cpu": nil}})
	report(x)
	if got := open(x); !got["cpu "] || a.hostThresholds(root, x.ID)["cpu"].Custom != nil {
		t.Fatalf("after inheriting again: %v, want the cpu alert back", got)
	}
}

// Organizasyonda kapatma PUT ve POST ile yapılır, süreyi de temizler; yeniden açmak iki seviye ister. Sunucu, üstteki
// kapalı eşiği devralınan değer olarak görür.
func TestSwitchingOffAnOrganizationThreshold(t *testing.T) {
	a := newAPI(t)
	root, _ := a.login("root@x.test", "super_admin")
	org := a.createOrg(root, "A")
	host := a.createPushHost(root, org, "web-1")
	a.setThreshold(root, "time_offset", 100, 200) // genel

	var th defaultThreshold
	a.expect(201, "POST", "/api/v1/thresholds", root, map[string]any{"organization_id": org, "metric_type": "time_offset",
		"warning_level": 500, "critical_level": 900, "duration_seconds": 600}, &th)
	path := "/api/v1/thresholds/" + th.ID.String()
	off := map[string]any{"off": true}

	a.expect(200, "PUT", path, root, off, &th)
	if !th.Off || th.Warning != 0 || th.Critical != 0 {
		t.Fatalf("switched off = %+v", th)
	}
	th = defaultThreshold{}
	a.expect(200, "GET", path, root, nil, &th)
	if !th.Off || th.Duration != nil {
		t.Fatalf("read back = %+v, want off without a duration", th)
	}
	if v := a.hostThresholds(root, host.ID)["time_offset"]; v.Custom != nil || v.Default == nil || !v.Default.Off {
		t.Fatalf("host sees default %+v custom %+v, want an inherited off", v.Default, v.Custom)
	}
	if _, found, err := store.NewThresholds(a.pool).Resolve(t.Context(), host.ID, org, "time_offset"); err != nil || found {
		t.Fatalf("resolved: found=%v err=%v, want none (not the system threshold)", found, err)
	}

	// Kapalıyken yalnızca bir seviye ya da süre vermek onu açmaz ve bozmaz.
	for name, body := range map[string]map[string]any{
		"only one level": {"warning_level": 10}, "only a duration": {"duration_seconds": 60},
		"off with a level": {"off": true, "warning_level": 1}, "off with a duration": {"off": true, "duration_seconds": 60},
	} {
		if got := a.call("PUT", path, root, body, nil); got != 400 {
			t.Errorf("%s: %d, want 400", name, got)
		}
	}
	th = defaultThreshold{}
	a.expect(200, "PUT", path, root, map[string]any{"warning_level": 300, "critical_level": 400}, &th)
	if th.Off || th.Warning != 300 || th.Critical != 400 {
		t.Fatalf("switched on again = %+v", th)
	}

	// Doğrudan kapalı oluşturulabilir.
	th = defaultThreshold{}
	a.expect(201, "POST", "/api/v1/thresholds", root, map[string]any{"organization_id": org, "metric_type": "cpu", "off": true}, &th)
	if !th.Off {
		t.Fatalf("created off = %+v", th)
	}
}

func TestSwitchingOffIsRejectedWhereItMakesNoSense(t *testing.T) {
	a := newAPI(t)
	root, _ := a.login("root@x.test", "super_admin")
	org := a.createOrg(root, "A")
	host := a.createPushHost(root, org, "web-1")
	var system defaultThreshold
	a.expect(201, "POST", "/api/v1/thresholds", root, map[string]any{"metric_type": "cpu", "warning_level": 80, "critical_level": 90}, &system)

	hostPath := "/api/v1/hosts/" + host.ID.String() + "/thresholds"
	off := map[string]any{"off": true}
	withLevels := map[string]any{"off": true, "warning_level": 1, "critical_level": 2}
	none := map[string]any{}
	for name, c := range map[string]struct {
		method, path string
		body         map[string]any
	}{
		"system, create":      {"POST", "/api/v1/thresholds", map[string]any{"metric_type": "ram", "off": true}},
		"system, update":      {"PUT", "/api/v1/thresholds/" + system.ID.String(), off},
		"organization levels": {"POST", "/api/v1/thresholds", map[string]any{"organization_id": org, "metric_type": "ram", "off": true, "critical_level": 5}},
		"host levels":         {"PUT", hostPath, map[string]any{"thresholds": map[string]any{"cpu": withLevels}}},
		"mount":               {"PUT", hostPath, map[string]any{"thresholds": none, "mount_thresholds": map[string]any{"/": off}}},
		"container":           {"PUT", hostPath, map[string]any{"thresholds": none, "container_thresholds": map[string]any{"web": off}}},
		"sensor":              {"PUT", hostPath, map[string]any{"thresholds": none, "subject_thresholds": map[string]any{"temperature": map[string]any{"cpu": off}}}},
	} {
		if got := a.call(c.method, c.path, root, c.body, nil); got != 400 {
			t.Errorf("%s: %d, want 400", name, got)
		}
	}
}
