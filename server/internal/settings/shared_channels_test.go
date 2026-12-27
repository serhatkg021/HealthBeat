package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"healthbeat-server/internal/notify"
	"healthbeat-server/internal/store"
	"healthbeat-server/internal/testwebhook"
)

// Panelden eklenen hedef yeniden başlatmadan gönderir; adresi, açıklığı ve silinmesi bir sonraki gönderimde geçerlidir.
// Webhook adresi ne değişiklik listesinde ne logda görünür.
func TestSharedChannelIsLiveWithoutARestart(t *testing.T) {
	ctx := context.Background()
	c, st, _, admin := newChannels(t)
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	first, second := testwebhook.Start(t), testwebhook.Start(t)

	ops, err := c.Create(ctx, &admin, "slack", ChannelPatch{Name: ptr(" #ops "), Secret: ptr(first.URL)})
	if err != nil {
		t.Fatal(err)
	}
	if ops.Name != "#ops" || !ops.Enabled || !Ready(ops) || !Shared(ops) {
		t.Fatalf("created = %+v", ops)
	}
	send := func() error {
		n, ok := c.Notifier(ops.Channel)
		if !ok {
			return errors.New("no notifier")
		}
		if n.Personal() || n.Channel() != ops.Channel {
			t.Fatalf("notifier = %+v", n)
		}
		return n.Send(ctx, ops.Name, notify.Message{Subject: "k"})
	}
	if err := send(); err != nil || len(first.Requests()) != 1 {
		t.Fatalf("first send: err=%v requests=%d", err, len(first.Requests()))
	}

	changes, err := c.Update(ctx, &admin, ops.Channel, ChannelPatch{Name: ptr("#operasyon"), Secret: ptr(second.URL)})
	if err != nil {
		t.Fatal(err)
	}
	if want := (Changes{"name": {Old: "#ops", New: "#operasyon"}, "secret": {Old: true, New: true}}); fmt.Sprint(changes) != fmt.Sprint(want) {
		t.Fatalf("changes = %v, want %v", changes, want)
	}
	if err := send(); err != nil || len(first.Requests()) != 1 || len(second.Requests()) != 1 {
		t.Fatalf("after changing the address: err=%v first=%d second=%d", err, len(first.Requests()), len(second.Requests()))
	}

	// Kapalı hedef göndermez ama denenebilir; başarılı deneme doğrular.
	if _, err := c.Update(ctx, &admin, ops.Channel, ChannelPatch{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	var se *notify.SendError
	if err := send(); !errors.As(err, &se) || !se.Permanent || len(second.Requests()) != 1 {
		t.Fatalf("sending through a disabled channel: err=%v requests=%d", err, len(second.Requests()))
	}
	if err := c.Test(ctx, ops.Channel, ""); err != nil || len(second.Requests()) != 2 {
		t.Fatalf("test send: err=%v requests=%d", err, len(second.Requests()))
	}
	if got, _ := c.Get(ops.Channel); got.VerifiedAt == nil {
		t.Fatal("a successful test did not mark the channel verified")
	}
	second.Queue(testwebhook.Reply{Status: 404, Body: "no_service"})
	if err := c.Test(ctx, ops.Channel, ""); err == nil || err.Error() != "slack: HTTP 404 (no_service)" {
		t.Fatalf("failed test: err=%v", err)
	}

	if err := c.Delete(ctx, ops.Channel); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Notifier(ops.Channel); ok {
		t.Fatal("a deleted channel still has a notifier")
	}
	if _, err := st.Get(ctx, ops.Channel); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted channel in the database: err=%v", err)
	}
	if out := logs.String(); strings.Contains(out, testwebhook.Secret) || !strings.Contains(out, "#operasyon") {
		t.Fatalf("logs = %s\nwant the changes without the webhook address", out)
	}
}

func TestSharedChannelValidation(t *testing.T) {
	ctx := context.Background()
	c, _, _, admin := newChannels(t)
	const url = "https://hooks.example.test/services/x"
	ops, err := c.Create(ctx, &admin, "slack", ChannelPatch{Name: ptr("#ops"), Secret: ptr(url)})
	if err != nil {
		t.Fatal(err)
	}
	create := func(provider string, p ChannelPatch) error {
		_, err := c.Create(ctx, &admin, provider, p)
		return err
	}
	update := func(channel string, p ChannelPatch) error {
		_, err := c.Update(ctx, &admin, channel, p)
		return err
	}
	for name, tc := range map[string]struct {
		err   error
		field Field
	}{
		"second e-mail channel": {create("smtp", ChannelPatch{Name: ptr("x"), Secret: ptr("x")}), "provider"},
		"unknown provider":      {create("pigeon", ChannelPatch{Name: ptr("x"), Secret: ptr(url)}), "provider"},
		"no name":               {create("slack", ChannelPatch{Secret: ptr(url)}), "name"},
		"long name":             {create("slack", ChannelPatch{Name: ptr(strings.Repeat("ğ", 81)), Secret: ptr(url)}), "name"},
		"name with newline":     {create("slack", ChannelPatch{Name: ptr("a\nb"), Secret: ptr(url)}), "name"},
		"used name":             {create("slack", ChannelPatch{Name: ptr("#OPS"), Secret: ptr(url)}), "name"},
		"no address":            {create("slack", ChannelPatch{Name: ptr("x")}), "secret"},
		"bad address":           {create("slack", ChannelPatch{Name: ptr("x"), Secret: ptr("hooks.slack.com/x")}), "secret"},
		"extra config":          {create("slack", ChannelPatch{Name: ptr("x"), Secret: ptr(url), Config: json.RawMessage(`{"host": "x"}`)}), "config"},
		"clearing the address":  {update(ops.Channel, ChannelPatch{Secret: ptr("")}), "secret"},
		"clearing the name":     {update(ops.Channel, ChannelPatch{Name: ptr(" ")}), "name"},
		"renaming e-mail":       {update("email", ChannelPatch{Name: ptr("x")}), "name"},
	} {
		var fe *FieldError
		if !errors.As(tc.err, &fe) || fe.Field != tc.field {
			t.Errorf("%s: err=%v, want a FieldError on %s", name, tc.err, tc.field)
		}
	}
	if n := len(c.List()); n != 2 {
		t.Fatalf("%d channels after refused changes, want e-mail and #ops", n)
	}
	for _, ch := range []string{"email", "pigeon"} {
		if err := c.Delete(ctx, ch); !errors.Is(err, ErrUnknownChannel) {
			t.Errorf("deleting %s: err=%v", ch, err)
		}
	}
}
