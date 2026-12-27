package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"healthbeat-server/internal/alertengine"
	"healthbeat-server/internal/testdb"
	"healthbeat-server/internal/testwebhook"
)

type sharedChannelView struct {
	Channel    string  `json:"channel"`
	Name       string  `json:"name"`
	Provider   string  `json:"provider"`
	Enabled    bool    `json:"enabled"`
	SecretSet  bool    `json:"secret_set"`
	VerifiedAt *string `json:"verified_at"`
	Ready      bool    `json:"ready"`
	Personal   bool    `json:"personal"`
	RuleCount  int     `json:"rule_count"`
}

func (a *api) addSlack(token, name, url string) sharedChannelView {
	a.t.Helper()
	var ch sharedChannelView
	a.expect(201, "POST", "/api/v1/notification-channels", token, map[string]any{"provider": "slack", "name": name, "secret": url}, &ch)
	return ch
}

// Ortak hedefin yaşamı: ekleme, ad değiştirme, deneme, silme. Webhook adresi hiçbir yanıtta ve denetim kaydında yoktur.
func TestSharedChannelsAPI(t *testing.T) {
	a := newAPI(t)
	root, _ := a.login("root@x.test", "super_admin")
	hook := testwebhook.Start(t)
	const base = "/api/v1/notification-channels"

	ops := a.addSlack(root, "#ops", hook.URL)
	if ops.Name != "#ops" || ops.Provider != "slack" || !ops.Enabled || !ops.SecretSet || !ops.Ready || ops.Personal || ops.VerifiedAt != nil {
		t.Fatalf("created = %+v", ops)
	}
	for field, body := range map[string]map[string]any{
		"name":     {"provider": "slack", "name": "#OPS", "secret": hook.URL},
		"secret":   {"provider": "slack", "name": "#b", "secret": "ftp://x/" + testwebhook.Secret},
		"provider": {"provider": "smtp", "name": "#c", "secret": "x"},
	} {
		var e apiErrorBody
		a.expect(400, "POST", base, root, body, &e)
		if e.Fields[field] == "" || strings.Contains(fmt.Sprint(e), testwebhook.Secret) {
			t.Errorf("refused %s = %+v, want an error on that field without the address", field, e)
		}
	}

	path := base + "/" + ops.Channel
	a.expect(200, "PATCH", path, root, map[string]any{"name": "#operasyon"}, &ops)
	if ops.Name != "#operasyon" || !ops.SecretSet {
		t.Fatalf("renamed = %+v", ops)
	}
	a.expect(204, "POST", path+"/test", root, map[string]any{}, nil)
	if n := len(hook.Requests()); n != 1 {
		t.Fatalf("test send reached the webhook %d times, want 1", n)
	}
	hook.Queue(testwebhook.Reply{Status: 404, Body: "no_service"})
	var e apiErrorBody
	a.expect(502, "POST", path+"/test", root, map[string]any{}, &e)
	if e.Code != "channel_test_failed" || !strings.Contains(e.Error, "no_service") || strings.Contains(e.Error, testwebhook.Secret) {
		t.Fatalf("failed test = %+v", e)
	}

	// Kuralı olan hedef silinmez; kaç kuralın kullandığı söylenir.
	org := a.createOrg(root, "acme")
	var rules [2]routeView
	a.expect(201, "POST", "/api/v1/notification-routes", root, map[string]any{"channel": ops.Channel}, &rules[0])
	a.expect(201, "POST", "/api/v1/notification-routes", root, map[string]any{"channel": ops.Channel, "organization_id": org}, &rules[1])
	a.expect(409, "DELETE", path, root, nil, &e)
	if !strings.Contains(e.Error, "2 bildirim kuralı") {
		t.Fatalf("deleting a used channel = %+v", e)
	}
	var raw json.RawMessage
	a.expect(200, "GET", base, root, nil, &raw)
	var list []sharedChannelView
	if err := json.Unmarshal(raw, &list); err != nil || len(list) != 2 || list[1].RuleCount != 2 || strings.Contains(string(raw), testwebhook.Secret) {
		t.Fatalf("list = %s err=%v", raw, err)
	}
	for _, r := range rules {
		a.expect(204, "DELETE", "/api/v1/notification-routes/"+r.ID.String(), root, nil, nil)
	}
	a.expect(204, "DELETE", path, root, nil, nil)
	a.expect(404, "DELETE", path, root, nil, nil)
	a.expect(400, "DELETE", base+"/email", root, nil, nil)
	a.expect(400, "POST", "/api/v1/notification-routes", root, map[string]any{"channel": ops.Channel}, nil)

	var actions string
	var leaks int
	if err := a.pool.QueryRow(context.Background(), `SELECT string_agg(action, ',' ORDER BY created_at, id) FILTER (WHERE action LIKE 'notification_channel.%'),
		count(*) FILTER (WHERE a::text LIKE '%' || $1 || '%') FROM audit_logs a`, testwebhook.Secret).Scan(&actions, &leaks); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"create", "update", "test", "delete"} {
		if !strings.Contains(actions, "notification_channel."+want) {
			t.Errorf("audit actions = %s, missing %s", actions, want)
		}
	}
	if leaks != 0 {
		t.Errorf("%d audit rows contain the webhook address", leaks)
	}
}

// Ortak hedefe giden kuralı her kapsamda yalnızca süper admin yazar, değiştirir ve siler; organizasyon admini görür.
func TestSharedChannelRulesBelongToSuperAdmins(t *testing.T) {
	a := newAPI(t)
	root, rootID := a.login("root@x.test", "super_admin")
	admin, adminID := a.login("oa@x.test", "org_admin")
	org := a.createOrg(root, "acme")
	testdb.AssignOrg(t, a.pool, adminID, org)
	host := a.createPushHost(root, org, "web-1")
	hook := testwebhook.Start(t)
	ops, dev := a.addSlack(root, "#ops", hook.URL), a.addSlack(root, "#dev", hook.URL)
	const rules = "/api/v1/notification-routes"

	type rule struct {
		ID              uuid.UUID  `json:"id"`
		UserID          *uuid.UUID `json:"user_id"`
		ContactID       *uuid.UUID `json:"contact_id"`
		Channel         string     `json:"channel"`
		RecipientName   string     `json:"recipient_name"`
		RecipientTarget string     `json:"recipient_target"`
	}
	var orgRule rule
	a.expect(201, "POST", rules, root, map[string]any{"organization_id": org, "channel": ops.Channel, "min_level": "critical"}, &orgRule)
	if orgRule.RecipientName != "#ops" || orgRule.RecipientTarget != "" || orgRule.UserID != nil || orgRule.ContactID != nil {
		t.Fatalf("rule = %+v", orgRule)
	}
	a.expect(409, "POST", rules, root, map[string]any{"organization_id": org, "channel": ops.Channel}, nil)
	a.expect(404, "POST", rules, root, map[string]any{"organization_id": uuid.New(), "channel": ops.Channel}, nil)
	a.expect(400, "POST", rules, root, map[string]any{"organization_id": org, "channel": ops.Channel, "user_id": rootID}, nil)
	a.expect(400, "POST", rules, root, map[string]any{"organization_id": org, "channel": "email"}, nil) // e-postada kişi zorunlu

	// Organizasyon admini kuralı görür ama yazamaz, değiştiremez, silemez; hedefler ona seçenek olarak da gelmez.
	var seen []rule
	a.expect(200, "GET", "/api/v1/organizations/"+org.String()+"/notification-routes", admin, nil, &seen)
	if len(seen) != 1 || seen[0].RecipientName != "#ops" {
		t.Fatalf("org admin sees %+v, want the Slack rule", seen)
	}
	a.expect(403, "POST", rules, admin, map[string]any{"organization_id": org, "channel": dev.Channel}, nil)
	a.expect(403, "POST", rules, admin, map[string]any{"host_id": host.ID, "channel": ops.Channel}, nil)
	a.expect(403, "PUT", rules+"/"+orgRule.ID.String(), admin, map[string]any{"min_level": "info"}, nil)
	a.expect(403, "DELETE", rules+"/"+orgRule.ID.String(), admin, nil, nil)
	for tok, want := range map[string]int{root: 3, admin: 1} {
		var options []sharedChannelView
		a.expect(200, "GET", "/api/v1/notification-channels/options", tok, nil, &options)
		if len(options) != want {
			t.Errorf("channel options = %+v, want %d", options, want)
		}
	}

	// Kişiye giden kural ortak hedefe çevrilemez; bir hedeften ötekine geçilebilir.
	var mail rule
	a.expect(201, "POST", rules, admin, map[string]any{"organization_id": org, "user_id": adminID}, &mail)
	var e apiErrorBody
	a.expect(400, "PUT", rules+"/"+mail.ID.String(), root, map[string]any{"channel": ops.Channel}, &e)
	if e.Fields["channel"] == "" {
		t.Fatalf("e-mail rule to Slack = %+v, want an error on the channel", e)
	}
	a.expect(400, "PUT", rules+"/"+orgRule.ID.String(), root, map[string]any{"channel": "email"}, nil)
	a.expect(200, "PUT", rules+"/"+orgRule.ID.String(), root, map[string]any{"channel": dev.Channel, "min_level": "warning"}, &orgRule)
	if orgRule.RecipientName != "#dev" {
		t.Fatalf("moved rule = %+v", orgRule)
	}
	a.expect(200, "PATCH", "/api/v1/notification-channels/"+ops.Channel, root, map[string]any{"enabled": false}, nil)
	a.expect(400, "POST", rules, root, map[string]any{"channel": ops.Channel}, nil) // kapalı hedef
	a.expect(204, "DELETE", rules+"/"+orgRule.ID.String(), root, nil, nil)
}

// Uçtan uca: panelden eklenen hedef ve kuralları önizlemede görünür, alert tek ileti olarak Slack'e gider. Hedefin adresi
// kuyruğa yazılmaz.
func TestSharedChannelGetsTheAlert(t *testing.T) {
	a := newAPI(t)
	root, _ := a.login("root@x.test", "super_admin")
	admin, adminID := a.login("oa@x.test", "org_admin")
	org := a.createOrg(root, "acme")
	testdb.AssignOrg(t, a.pool, adminID, org)
	host := a.createPushHost(root, org, "web-1")
	testdb.Threshold(t, a.pool, nil, nil, "cpu", 80, 95)
	hook := testwebhook.Start(t)
	ops, dev := a.addSlack(root, "#ops", hook.URL), a.addSlack(root, "#dev", hook.URL)
	for _, body := range []map[string]any{{"channel": ops.Channel}, {"channel": ops.Channel, "organization_id": org}, {"channel": dev.Channel}} {
		a.expect(201, "POST", "/api/v1/notification-routes", root, body, nil)
	}
	a.expect(200, "PATCH", "/api/v1/notification-channels/"+dev.Channel, root, map[string]any{"enabled": false}, nil)

	type preview struct {
		Recipients []struct {
			Name, Channel, Address string
			Source                 struct{ Kind string }
			Also                   []struct{ Kind string }
		}
		Skipped       []struct{ Name, Reason string }
		SystemSummary []struct {
			Channel, Reason string
			Count           int
		} `json:"system_summary"`
	}
	url := "/api/v1/hosts/" + host.ID.String() + "/notification-preview"
	var p preview
	a.expect(200, "GET", url, root, nil, &p)
	if len(p.Recipients) != 1 || p.Recipients[0].Name != "#ops" || p.Recipients[0].Address != "" || p.Recipients[0].Source.Kind != "system" ||
		len(p.Recipients[0].Also) != 1 || len(p.Skipped) != 1 || p.Skipped[0].Name != "#dev" || p.Skipped[0].Reason != "channel_off" {
		t.Fatalf("preview = %+v", p)
	}
	// Sistem kuralını göremeyen, organizasyon kuralındaki hedefi görür; yalnızca sistem kuralında olanın adını görmez.
	p = preview{}
	a.expect(200, "GET", url, admin, nil, &p)
	if len(p.Recipients) != 1 || p.Recipients[0].Source.Kind != "organization" || len(p.Skipped) != 0 || len(p.SystemSummary) != 2 {
		t.Fatalf("org admin's preview = %+v", p)
	}

	if code := a.push(host, host.APIToken, metrics(97, 10)); code != 204 {
		t.Fatalf("push = %d", code)
	}
	alertengine.New(a.pool, a.channels, "").Flush()
	got := hook.Requests()
	if len(got) != 1 || !strings.Contains(string(got[0].Body), "web-1") || !strings.Contains(string(got[0].Body), `"danger"`) {
		t.Fatalf("slack got %d messages: %+v", len(got), got)
	}
	var row string
	if err := a.pool.QueryRow(context.Background(), `SELECT o::text FROM notification_outbox o WHERE sent_at IS NOT NULL AND recipients = '{#ops}'`).Scan(&row); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row, testwebhook.Secret) {
		t.Fatalf("the queue row contains the webhook address: %s", row)
	}
}
