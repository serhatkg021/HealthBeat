package notify

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"healthbeat-server/internal/testwebhook"
)

func slackTo(url string) SlackChannel { return SlackChannel{Key: "slack-1", URL: url} }

// Slack'e giden gövde: ikon, kalın seviye ve başlık text'te, bağlantı en altta, ayrıntılar renkli ekte; değişken her değer kaçışlanır.
func TestSlackMessageFormat(t *testing.T) {
	srv := testwebhook.Start(t)
	card := &Card{Status: "KRİTİK", Title: "Acme / <!channel> & co (10.0.0.5) · CPU kullanım uyarısı", Level: "critical", Note: "not <b>",
		URL:    "https://panel.example.com/hosts/1?sekme=alertler&x=<|>",
		Fields: []CardField{{Label: "Mount", Value: "A & B <@U1>"}, {Label: "Değer", Value: "%96,20 (eşik: %90,00)"}}}
	if err := slackTo(srv.URL).Send(context.Background(), "#ops", Message{Subject: "konu", Body: "gövde", Card: card}); err != nil {
		t.Fatal(err)
	}
	reqs := srv.Requests()
	if len(reqs) != 1 || reqs[0].Method != "POST" || !strings.HasPrefix(reqs[0].ContentType, "application/json") {
		t.Fatalf("requests = %+v, want one JSON POST", reqs)
	}
	want := `{"text":"🛑 *KRİTİK* · Acme / &lt;!channel&gt; &amp; co (10.0.0.5) · CPU kullanım uyarısı","attachments":[{` +
		`"fallback":"KRİTİK · Acme / &lt;!channel&gt; &amp; co (10.0.0.5) · CPU kullanım uyarısı","color":"danger",` +
		`"fields":[{"title":"Mount","value":"A &amp; B &lt;@U1&gt;","short":true},` +
		`{"title":"Değer","value":"%96,20 (eşik: %90,00)","short":true},` +
		`{"value":"<https://panel.example.com/hosts/1?sekme=alertler&amp;x=%3C%7C%3E|Panelde aç>","short":false}],"footer":"not &lt;b&gt;"}]}`
	var got, exp any
	if err := json.Unmarshal(reqs[0].Body, &got); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if err := json.Unmarshal([]byte(want), &exp); err != nil {
		t.Fatal(err)
	}
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(exp)
	if string(g) != string(w) {
		t.Fatalf("body = %s\nwant   %s", g, w)
	}
}

func TestSlackLevelsAndPlainTextFallback(t *testing.T) {
	for _, tc := range []struct {
		card  Card
		icon  string
		color string
	}{
		{Card{Level: "critical"}, "🛑", "danger"}, {Card{Level: "warning"}, "⚠️", "warning"}, {Card{Level: "info"}, "ℹ️", "#2563eb"},
		{Card{Level: "critical", Resolved: true}, "✅", "good"},
	} {
		tc.card.Status, tc.card.Title = "SEVİYE", "başlık"
		got := slackMessage(Message{Card: &tc.card})
		if got.Text != tc.icon+" *SEVİYE* · başlık" || got.Attachments[0].Color != tc.color {
			t.Errorf("%+v = %q with color %q, want icon %s and %q", tc.card, got.Text, got.Attachments[0].Color, tc.icon, tc.color)
		}
	}
	// Seviyesi olmayan ileti (deneme) ikonsuzdur.
	if got := slackMessage(Message{Card: &Card{Title: "deneme", Level: "info"}}); got.Text != "deneme" {
		t.Errorf("message without a status = %q", got.Text)
	}
	if got := slackMessage(Message{Subject: "<konu>", Body: "gövde\n"}); got.Text != "&lt;konu&gt;\ngövde" || got.Attachments != nil {
		t.Errorf("message without a card = %+v", got)
	}
}

// Yanıtların sınıfları. Webhook adresi hiçbir hatada geçmez; yanıt gövdesinden yalnızca kısa hata kodu alınır.
func TestWebhookErrorsAreClassifiedAndHideTheURL(t *testing.T) {
	for name, tc := range map[string]struct {
		reply     testwebhook.Reply
		permanent bool
		retry     time.Duration
		want      string
	}{
		"removed webhook":   {testwebhook.Reply{Status: 404, Body: "no_service"}, true, 0, "slack: HTTP 404 (no_service)"},
		"archived channel":  {testwebhook.Reply{Status: 410, Body: "channel_is_archived"}, true, 0, "slack: HTTP 410 (channel_is_archived)"},
		"rate limit":        {testwebhook.Reply{Status: 429, Header: map[string]string{"Retry-After": "30"}}, false, 30 * time.Second, "slack: HTTP 429"},
		"rate limit, long":  {testwebhook.Reply{Status: 429, Header: map[string]string{"Retry-After": "999999"}}, false, time.Hour, "slack: HTTP 429"},
		"rate limit, blank": {testwebhook.Reply{Status: 429}, false, 0, "slack: HTTP 429"},
		"server error":      {testwebhook.Reply{Status: 503, Body: "<html>" + testwebhook.Secret + "</html>"}, false, 0, "slack: HTTP 503"},
		"request timeout":   {testwebhook.Reply{Status: 408}, false, 0, "slack: HTTP 408"},
	} {
		srv := testwebhook.Start(t, tc.reply)
		err := slackTo(srv.URL).Send(context.Background(), "", Message{Subject: "k"})
		var se *SendError
		if !errors.As(err, &se) || se.Permanent != tc.permanent || se.RetryAfter != tc.retry || err.Error() != tc.want {
			t.Errorf("%s: err=%v (%+v), want %q permanent=%v retry=%v", name, err, se, tc.want, tc.permanent, tc.retry)
		}
	}
}

func TestWebhookDoesNotFollowRedirects(t *testing.T) {
	other := testwebhook.Start(t)
	srv := testwebhook.Start(t, testwebhook.Reply{Status: 307, Header: map[string]string{"Location": other.URL}})
	var se *SendError
	if err := slackTo(srv.URL).Send(context.Background(), "", Message{Subject: "k"}); !errors.As(err, &se) || !se.Permanent {
		t.Fatalf("redirect: err=%v, want a permanent error", err)
	}
	if n := len(other.Requests()); n != 0 {
		t.Fatalf("the redirect target received %d requests", n)
	}
}

// Bağlantı hataları geçicidir (yeniden denenir) ve adresi içermez.
func TestWebhookConnectionErrorsHideTheURL(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "http://" + ln.Addr().String() + "/services/" + testwebhook.Secret
	ln.Close()
	slow := testwebhook.Start(t, testwebhook.Reply{Status: 200, Delay: 5 * time.Second})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	for name, err := range map[string]error{
		"refused":     slackTo(closed).Send(context.Background(), "", Message{Subject: "k"}),
		"timeout":     slackTo(slow.URL).Send(ctx, "", Message{Subject: "k"}),
		"bad address": slackTo("http://[::1/"+testwebhook.Secret).Send(context.Background(), "", Message{Subject: "k"}),
	} {
		if err == nil || strings.Contains(err.Error(), testwebhook.Secret) || strings.Contains(err.Error(), "/services") {
			t.Errorf("%s: err=%v, want an error without the webhook address", name, err)
		}
		var se *SendError
		if permanent := errors.As(err, &se) && se.Permanent; permanent != (name == "bad address") {
			t.Errorf("%s: permanent=%v err=%v", name, permanent, err)
		}
	}
}

func TestBlockedSlackChannelDoesNotConnect(t *testing.T) {
	srv := testwebhook.Start(t)
	ch, off := slackTo(srv.URL), errors.New("off")
	ch.Blocked = off
	if err := ch.Send(context.Background(), "", Message{Subject: "k"}); !errors.Is(err, off) || len(srv.Requests()) != 0 {
		t.Fatalf("blocked channel: err=%v requests=%d", err, len(srv.Requests()))
	}
}

func TestParseWebhookURL(t *testing.T) {
	for _, ok := range []string{"https://hooks.slack.com/services/T/B/x", " http://10.0.0.5:8065/hooks/abc \n"} {
		if got, err := ParseWebhookURL(ok); err != nil || got != strings.TrimSpace(ok) {
			t.Errorf("%q: got %q err=%v", ok, got, err)
		}
	}
	for _, bad := range []string{"", "hooks.slack.com/services/x", "ftp://x/" + testwebhook.Secret, "https://", "https:///x",
		"https://u:p@x.test/" + testwebhook.Secret, "https://x.test/a\nb" + testwebhook.Secret, "https://x.test/" + strings.Repeat("a", 3000)} {
		if _, err := ParseWebhookURL(bad); err == nil || strings.Contains(err.Error(), testwebhook.Secret) {
			t.Errorf("%q: err=%v, want a refusal that does not repeat the address", bad, err)
		}
	}
}
