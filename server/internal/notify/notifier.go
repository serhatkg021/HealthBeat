package notify

import (
	"context"
	"time"

	"healthbeat-server/internal/model"
)

// Message, bir bildirimin kanaldan bağımsız içeriğidir. Kanal onu kendi biçimine çevirir (e-postada konu ve düz metin
// gövde, sohbet kanallarında Card).
type Message struct {
	Subject string
	Body    string
	// Card, iletinin alanlara ayrılmış hâlidir; nil ise (ör. eski bir kuyruk satırı) kanal konu ve gövdeyi kullanır.
	Card *Card
}

// Card, bir alert bildiriminin kısa, alanlara ayrılmış hâlidir. Metinler hazırdır (birimli, kurulumun saat diliminde) ama
// kanala göre kaçışlanmamıştır: kaçışlamak göndericinin işidir. Kuyrukta JSON olarak saklanır (notification_outbox.payload).
type Card struct {
	Status   string      `json:"status,omitempty"` // seviye kelimesi ("KRİTİK", "ÇÖZÜLDÜ"); deneme iletisinde boş
	Title    string      `json:"title"`            // nerede ve ne: "Organizasyon / sunucu (IP) · olay"
	Level    string      `json:"level"`            // model.AlertLevel*
	Resolved bool        `json:"resolved,omitempty"`
	Fields   []CardField `json:"fields"`
	Note     string      `json:"note,omitempty"`
	URL      string      `json:"url,omitempty"` // panelde alert'in sayfası; panel adresi ayarlı değilse boş
}

type CardField struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Notifier, bir bildirim kanalıdır (docs/MIMARI.md bölüm 8). Her ileti tek alıcıya gider: kişiye giden kanallarda
// alıcılar birbirini görmez (her alıcı kuyrukta ayrı bir satırdır). Yeni bir kanal türü (sms, teams…) yeni bir Notifier'dır.
type Notifier interface {
	// Channel, kanalın anahtarıdır; notification_channels.channel ve notification_routes.channel ile aynıdır.
	Channel() string
	// Personal, kanalın kişiye (e-posta adresi, telefon) mi yoksa ortak bir hedefe (Slack kanalı gibi) mi gittiğidir.
	// Ortak hedefe giden kuralın alıcısı kanalın kendisidir.
	Personal() bool
	// Send, msg'yi recipient'a (kişiye giden kanalda e-posta adresi ya da telefon; ortak hedefte yalnızca hedefin adı)
	// iletir; ctx süreyi sınırlar. Yeniden denemenin yararı olmayan hata bir *SendError'dır.
	Send(ctx context.Context, recipient string, msg Message) error
}

// Directory, bir kanalın göndericisini anahtarıyla bulur. Her gönderimde sorulur: panelden eklenen, değişen ya da silinen
// kanal yeniden başlatmadan geçerli olur.
type Directory interface {
	Notifier(channel string) (Notifier, bool)
}

// Static, değişmeyen bir kanal kümesidir.
type Static []Notifier

func (s Static) Notifier(channel string) (Notifier, bool) {
	for _, n := range s {
		if n.Channel() == channel {
			return n, true
		}
	}
	return nil, false
}

// SendError, göndericinin nasıl davranılacağını bildiği bir gönderim hatasıdır.
type SendError struct {
	Err error
	// Permanent, aynı iletiyi yeniden denemenin yararı olmadığını söyler (ör. webhook kaldırılmış).
	Permanent bool
	// RetryAfter, karşı tarafın istediği bekleme süresidir; 0 = belirtmedi.
	RetryAfter time.Duration
}

func (e *SendError) Error() string { return e.Err.Error() }

func (e *SendError) Unwrap() error { return e.Err }

// EmailChannel, Mailer'ı Notifier olarak sunar.
type EmailChannel struct {
	Mailer *Mailer
}

func (EmailChannel) Channel() string { return model.ChannelEmail }

func (EmailChannel) Personal() bool { return true }

func (c EmailChannel) Send(ctx context.Context, recipient string, msg Message) error {
	return c.Mailer.Send(ctx, []string{recipient}, msg.Subject, msg.Body)
}
