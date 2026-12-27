// Package outbox, bildirim kuyruğunu (notification_outbox) teslim eden işçidir: teslim zamanı gelmiş satırları alır,
// kanalın Notifier'ıyla gönderir, başarısızlıkta geri çekilerek yeniden dener ve bitmiş eski satırları temizler.
// Kuyruğa yazanlar alert motoru (alert bildirimleri) ve şifre e-postalarıdır; her biri kendi türleri için bir işçi
// çalıştırır. Birden çok işçi ya da server kopyası güvenle birlikte çalışır (bkz. store.Outbox.Claim).
//
// Ortak hedeflerin (ör. Slack kanalları) satırlarını ayrı bir işçi teslim eder (NewSharedWorker): yanıt vermeyen bir
// webhook e-postaları bekletmez.
package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"healthbeat-server/internal/logging"
	"healthbeat-server/internal/notify"
	"healthbeat-server/internal/store"
)

const (
	// PollInterval, uyandırılmayan işçinin kuyruğa bakma sıklığıdır (başka bir kopyanın ya da yeniden denemenin satırları).
	PollInterval = 2 * time.Second
	// MaxAttempts, bir satırdan vazgeçmeden önceki en çok deneme sayısıdır (geri çekilmeyle yaklaşık 4 saat).
	MaxAttempts = 10
	// RetainFinished, gönderilmiş ya da vazgeçilmiş satırların teslim durumu sorgulanabilsin diye tutulduğu süredir.
	RetainFinished = 30 * 24 * time.Hour

	batchSize       = 20
	deliveryTimeout = 45 * time.Second
	// lease, alınan satırın başka işçiye görünmez kaldığı süredir; bir teslimden uzun olmalı.
	lease       = 2 * time.Minute
	baseBackoff = 30 * time.Second
	maxBackoff  = time.Hour
	purgeEvery  = time.Hour

	// SharedGap, aynı ortak hedefe giden iki ileti arasındaki en az süredir (Slack kanal başına saniyede yaklaşık bir
	// ileti kabul eder).
	SharedGap = time.Second
)

// Worker, belirli türlerdeki satırları teslim eder.
type Worker struct {
	store    *store.Outbox
	kinds    []string
	channels notify.Directory
	wake     chan struct{}

	// mu, bu süreçte aynı anda tek teslim turu çalışmasını sağlar; DeliverDue (Flush) böylece arka plandaki turun
	// bitmesini de bekler.
	mu        sync.Mutex
	lastPurge time.Time

	// shared, işçinin ortak hedefleri teslim ettiğini söyler; aşağıdakiler yalnızca onda kullanılır.
	shared    bool
	lastRound time.Time // son gönderim turunun bitişi (mu altında)
	// held, geçici bir hatadan sonra bekletilen hedeflerdir (kanal → ne zamana kadar): o sürede hiçbir satırı denenmez.
	heldMu sync.Mutex
	held   map[string]time.Time
}

// NewWorker, kinds türlerindeki, kişiye giden (e-posta) satırları channels'taki göndericilerle teslim eden bir işçi kurar.
func NewWorker(st *store.Outbox, kinds []string, channels notify.Directory) *Worker {
	return &Worker{store: st, kinds: kinds, channels: channels, wake: make(chan struct{}, 1)}
}

// NewSharedWorker, kinds türlerindeki, ortak hedeflere giden satırları teslim eden bir işçi kurar. Hedeflere aynı anda,
// tek bir hedefe ise sırayla ve en az SharedGap arayla gönderir.
func NewSharedWorker(st *store.Outbox, kinds []string, channels notify.Directory) *Worker {
	w := NewWorker(st, kinds, channels)
	w.shared, w.held = true, map[string]time.Time{}
	return w
}

// Wake, işçiye beklemeden kuyruğa bakmasını söyler (satır yazılıp commit edildikten sonra çağrılır). Bloklamaz.
func (w *Worker) Wake() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Run, ctx bitene kadar kuyruğu teslim eder.
func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(PollInterval)
	defer ticker.Stop()
	for {
		if _, err := w.DeliverDue(ctx); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "outbox: delivery pass failed", "kinds", w.kinds, "err", err)
		}
		w.purge(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-w.wake:
		}
	}
}

// DeliverDue, şu an teslim zamanı gelmiş bütün satırları teslim etmeyi dener ve kaç tanesinin gönderildiğini döndürür.
// Başarısız satırlar ileri bir zamana ertelendiği için tur her zaman biter; bekletilen ortak hedeflerin satırları kuyrukta
// kalır. Testler ve kapanıştaki boşaltma içindir.
func (w *Worker) DeliverDue(ctx context.Context) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if n, err := w.store.Expire(ctx, w.kinds); err != nil {
		return 0, err
	} else if n > 0 {
		slog.WarnContext(ctx, "outbox: notifications expired before delivery", "kinds", w.kinds, "count", n)
	}
	if w.shared {
		return w.deliverShared(ctx)
	}
	sent := 0
	for {
		items, err := w.store.Claim(ctx, w.kinds, batchSize, lease)
		if err != nil {
			return sent, err
		}
		if len(items) == 0 {
			return sent, nil
		}
		for _, it := range items {
			if w.deliver(ctx, it) {
				sent++
			}
		}
	}
}

// deliverShared, her turda her hedefin en eski satırını aynı anda gönderir. Turlar arasında SharedGap beklenir; bir hedef
// yanıt vermezse tur onun zaman aşımı kadar sürer, sonra o hedef bekletilir ve ötekiler devam eder.
func (w *Worker) deliverShared(ctx context.Context) (int, error) {
	var sent atomic.Int64
	for {
		if err := sleepUntil(ctx, w.lastRound.Add(SharedGap)); err != nil {
			return int(sent.Load()), err
		}
		items, err := w.store.ClaimShared(ctx, w.kinds, w.heldChannels(), lease)
		if err != nil || len(items) == 0 {
			return int(sent.Load()), err
		}
		var round sync.WaitGroup
		for _, it := range items {
			round.Go(func() {
				if w.deliver(ctx, it) {
					sent.Add(1)
				}
			})
		}
		round.Wait()
		w.lastRound = time.Now()
	}
}

// heldChannels, şu an bekletilen hedeflerdir; süresi dolanlar unutulur.
func (w *Worker) heldChannels() []string {
	w.heldMu.Lock()
	defer w.heldMu.Unlock()
	now := time.Now()
	maps.DeleteFunc(w.held, func(_ string, until time.Time) bool { return !until.After(now) })
	return slices.Collect(maps.Keys(w.held))
}

func (w *Worker) hold(channel string, d time.Duration) {
	w.heldMu.Lock()
	defer w.heldMu.Unlock()
	w.held[channel] = time.Now().Add(d)
}

// sleepUntil, t'ye kadar bekler; ctx biterse onun hatasını döndürür.
func sleepUntil(ctx context.Context, t time.Time) error {
	d := time.Until(t)
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// deliver bir satırı gönderir ve sonucunu kaydeder; gönderildiyse true.
func (w *Worker) deliver(parent context.Context, it store.OutboxItem) (sent bool) {
	ctx := parent
	if it.RequestID != "" {
		// Teslim satırları bildirimi doğuran isteğin kimliğini taşır: "gitmedi" satırı onu açan agent raporuna bağlanır.
		ctx = logging.WithRequestInfo(ctx, &logging.RequestInfo{ID: it.RequestID})
	}
	attrs := []any{"outbox_id", it.ID.String(), "kind", it.Kind, "channel", it.Channel, "attempt", it.Attempts}
	if it.AlertID != nil {
		attrs = append(attrs, "alert_id", it.AlertID.String())
	}
	defer logging.Recover(ctx, "notification delivery")

	giveUp := func(msg string, err error) {
		slog.ErrorContext(ctx, msg, append(attrs, "err", err)...)
		if err := w.store.MarkFailed(parent, it.ID, err.Error()); err != nil {
			slog.ErrorContext(ctx, "outbox: mark failed", append(attrs, "err", err)...)
		}
	}
	if it.OpenErr != nil {
		giveUp("notification cannot be decrypted; giving up", it.OpenErr)
		return false
	}
	n, ok := w.channels.Notifier(it.Channel)
	if !ok {
		giveUp("notification channel is not available; giving up", errUnknownChannel(it.Channel))
		return false
	}

	sendCtx, cancel := context.WithTimeout(ctx, deliveryTimeout)
	err := sendEach(sendCtx, n, it.Recipients, message(it))
	cancel()
	if err == nil {
		if err := w.store.MarkSent(parent, it.ID); err != nil {
			// Gönderildi ama işaretlenemedi: kira bitince yeniden gönderilebilir (en az bir kez teslim).
			slog.ErrorContext(ctx, "outbox: mark sent", append(attrs, "err", err)...)
		}
		return true
	}
	var se *notify.SendError
	if !errors.As(err, &se) {
		se = &notify.SendError{Err: err}
	}
	if w.shared && !se.Permanent {
		// Sorun iletide değil hedeftedir: öteki satırları da hemen denemek onların deneme haklarını boşa harcardı.
		w.hold(it.Channel, max(baseBackoff, se.RetryAfter))
	}
	if se.Permanent || it.Attempts >= MaxAttempts {
		giveUp("notification delivery failed; giving up", err)
		return false
	}
	next := time.Now().Add(max(Backoff(it.Attempts), se.RetryAfter))
	slog.WarnContext(ctx, "notification delivery failed; will retry", append(attrs, "retry_at", next.UTC().Format(time.RFC3339), "err", err)...)
	if err := w.store.MarkRetry(parent, it.ID, next, err.Error()); err != nil {
		slog.ErrorContext(ctx, "outbox: mark retry", append(attrs, "err", err)...)
	}
	return false
}

// Backoff, attempt'inci başarısız denemeden sonraki bekleme süresidir: 30 sn, 1 dk, 2 dk… en çok 1 saat.
func Backoff(attempt int) time.Duration {
	d := baseBackoff
	for i := 1; i < attempt && d < maxBackoff; i++ {
		d *= 2
	}
	return min(d, maxBackoff)
}

func (w *Worker) purge(ctx context.Context) {
	if time.Since(w.lastPurge) < purgeEvery {
		return
	}
	w.lastPurge = time.Now()
	n, err := w.store.PurgeFinished(ctx, w.kinds, time.Now().Add(-RetainFinished))
	switch {
	case err != nil && ctx.Err() == nil:
		slog.ErrorContext(ctx, "outbox: purge finished notifications", "kinds", w.kinds, "err", err)
	case n > 0:
		slog.InfoContext(ctx, "outbox: purged finished notifications", "kinds", w.kinds, "count", n)
	}
}

// message, kuyruk satırının iletisidir. Okunamayan alanlar (ör. daha yeni bir sürümün yazdığı satır) bildirimi düşürmez:
// kanal konu ve gövdeyi kullanır.
func message(it store.OutboxItem) notify.Message {
	msg := notify.Message{Subject: it.Subject, Body: it.Body}
	if it.Payload != nil {
		var card notify.Card
		if json.Unmarshal(it.Payload, &card) == nil && card.Title != "" {
			msg.Card = &card
		}
	}
	return msg
}

type errUnknownChannel string

func (e errUnknownChannel) Error() string { return "no notifier for channel " + string(e) }

// sendEach, iletiyi her alıcıya ayrı gönderir. Yeni satırların tek alıcısı vardır; birden çok alıcılı satırı yalnızca
// güncelleme sırasında hâlâ çalışan eski bir server yazmış olabilir (alıcılar yine birbirini görmez). Bir alıcıda hata
// olursa satır yeniden denenir: o satırın önceki alıcıları iletiyi ikinci kez alabilir (en az bir kez teslim).
func sendEach(ctx context.Context, n notify.Notifier, recipients []string, msg notify.Message) error {
	for _, r := range recipients {
		if err := n.Send(ctx, r, msg); err != nil {
			return err
		}
	}
	return nil
}
