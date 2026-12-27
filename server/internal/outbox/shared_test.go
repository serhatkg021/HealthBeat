package outbox_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"healthbeat-server/internal/notify"
	"healthbeat-server/internal/outbox"
	"healthbeat-server/internal/store"
	"healthbeat-server/internal/testwebhook"
)

// sharedEnv, iki ortak hedefe (a ve b) gönderen bir işçidir.
func sharedEnv(t *testing.T) (e *env, a, b *testwebhook.Server) {
	t.Helper()
	e, a, b = newEnv(t), testwebhook.Start(t), testwebhook.Start(t)
	e.w = outbox.NewSharedWorker(e.store, []string{store.OutboxKindAlert}, notify.Static{
		notify.SlackChannel{Key: "slack-a", URL: a.URL}, notify.SlackChannel{Key: "slack-b", URL: b.URL}})
	return e, a, b
}

func (e *env) shared(channel, subject string) uuid.UUID {
	e.t.Helper()
	return e.enqueue(store.OutboxMessage{Channel: channel, Recipients: []string{"#" + channel}, Subject: subject})
}

// Bir hedefin iletileri yazılış sırasıyla ve en az SharedGap arayla gider; hedefler birbirini beklemez. E-posta satırına
// bu işçi dokunmaz.
func TestSharedWorkerSpacesMessagesPerTarget(t *testing.T) {
	e, a, b := sharedEnv(t)
	for _, s := range []string{"bir", "iki", "üç"} {
		e.shared("slack-a", s)
	}
	e.shared("slack-b", "dört")
	mail := e.enqueue(store.OutboxMessage{})

	if n := e.deliver(); n != 4 {
		t.Fatalf("delivered %d, want 4", n)
	}
	got := a.Requests()
	if len(got) != 3 || len(b.Requests()) != 1 {
		t.Fatalf("requests: a=%d b=%d, want 3 and 1", len(got), len(b.Requests()))
	}
	for i, want := range []string{"bir", "iki", "üç"} {
		if !strings.Contains(string(got[i].Body), want) {
			t.Errorf("message %d = %s, want %q", i, got[i].Body, want)
		}
		if i > 0 && got[i].At.Sub(got[i-1].At) < outbox.SharedGap {
			t.Errorf("messages %d and %d are %v apart, want at least %v", i-1, i, got[i].At.Sub(got[i-1].At), outbox.SharedGap)
		}
	}
	if b.Requests()[0].At.After(got[1].At) {
		t.Error("slack-b waited for slack-a")
	}
	if s := e.state(mail); s.attempts != 0 {
		t.Fatalf("e-mail row = %+v, want it untouched", s)
	}
}

// Kalıcı hatada tek denemeden sonra vazgeçilir; hedefin öteki satırları yine denenir.
func TestSharedWorkerGivesUpAtOnceOnPermanentErrors(t *testing.T) {
	e, a, _ := sharedEnv(t)
	lines := captureLog(t)
	a.Queue(testwebhook.Reply{Status: 404, Body: "no_service"})
	gone, next := e.shared("slack-a", "bir"), e.shared("slack-a", "iki")
	if n := e.deliver(); n != 1 {
		t.Fatalf("delivered %d, want 1", n)
	}
	if s := e.state(gone); !s.failed || s.attempts != 1 || s.lastError != "slack: HTTP 404 (no_service)" {
		t.Fatalf("rejected row = %+v, want given up after one attempt", s)
	}
	if s := e.state(next); !s.sent {
		t.Fatalf("next row = %+v, want sent", s)
	}
	got := lines("notification delivery failed; giving up")
	if len(got) != 1 || strings.Contains(got[0], testwebhook.Secret) {
		t.Fatalf("give-up lines = %v, want one without the webhook address", got)
	}
}

// Geçici hatada hedefin tamamı bekletilir: öteki satırları deneme hakkı harcamaz, başka hedefler etkilenmez. 429'da en az
// istenen süre beklenir.
func TestSharedWorkerHoldsTheTargetAfterATemporaryError(t *testing.T) {
	for name, tc := range map[string]struct {
		reply testwebhook.Reply
		wait  time.Duration
	}{
		"rate limit":       {testwebhook.Reply{Status: 429, Header: map[string]string{"Retry-After": "90"}}, 90 * time.Second},
		"short rate limit": {testwebhook.Reply{Status: 429, Header: map[string]string{"Retry-After": "1"}}, 30 * time.Second},
		"server error":     {testwebhook.Reply{Status: 500}, 30 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			e, a, b := sharedEnv(t)
			a.Queue(tc.reply)
			first, second, other := e.shared("slack-a", "bir"), e.shared("slack-a", "iki"), e.shared("slack-b", "üç")
			if n := e.deliver(); n != 1 || len(b.Requests()) != 1 || !e.state(other).sent {
				t.Fatalf("delivered %d, b got %d; want only the other target's message", n, len(b.Requests()))
			}
			if s := e.state(first); s.failed || s.sent || s.attempts != 1 || s.nextIn < tc.wait-5*time.Second || s.nextIn > tc.wait+time.Second {
				t.Fatalf("failed row = %+v, want a retry in ~%v", s, tc.wait)
			}
			later := e.shared("slack-a", "dört")
			e.deliver()
			for _, id := range []uuid.UUID{second, later} {
				if s := e.state(id); s.attempts != 0 {
					t.Fatalf("a row of the held target was attempted: %+v", s)
				}
			}
			if n := len(a.Requests()); n != 1 {
				t.Fatalf("the held target got %d requests, want 1", n)
			}
		})
	}
}

// Kapanışta süre biterse aradaki bekleme de biter; gönderilmeyen satır deneme hakkı harcamadan kuyrukta kalır.
func TestSharedWorkerStopsWaitingWhenTheContextEnds(t *testing.T) {
	e, _, _ := sharedEnv(t)
	e.shared("slack-a", "bir")
	left := e.shared("slack-a", "iki")
	ctx, cancel := context.WithTimeout(context.Background(), outbox.SharedGap/2)
	defer cancel()
	if n, err := e.w.DeliverDue(ctx); n != 1 || err == nil {
		t.Fatalf("delivered %d err=%v, want 1 and the context error", n, err)
	}
	if s := e.state(left); s.attempts != 0 || s.sent || s.failed {
		t.Fatalf("unsent row = %+v, want it untouched", s)
	}
}
