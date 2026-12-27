package notify

import (
	"context"
	"encoding/json"
	"strings"

	"healthbeat-server/internal/model"
)

// SlackChannel, bir Slack kanalına incoming webhook ile gönderir. Her webhook adresi tek bir Slack kanalına bağlıdır;
// kanal, ad ve simge Slack'teki uygulamadan gelir, iletiyle değiştirilemez.
type SlackChannel struct {
	Key string // notification_channels.channel
	URL string
	// Blocked nil değilse gönderim yapılmadan bu hatayla başarısız olur (ör. hedef kapalı ya da adresi çözülemiyor).
	Blocked error
}

func (c SlackChannel) Channel() string { return c.Key }

func (SlackChannel) Personal() bool { return false }

func (c SlackChannel) Send(ctx context.Context, _ string, msg Message) error {
	if c.Blocked != nil {
		return c.Blocked
	}
	body, err := json.Marshal(slackMessage(msg))
	if err != nil {
		return err
	}
	return postWebhook(ctx, "slack", c.URL, body)
}

type slackPayload struct {
	Text        string            `json:"text"`
	Attachments []slackAttachment `json:"attachments,omitempty"`
}

type slackAttachment struct {
	Fallback string       `json:"fallback"`
	Color    string       `json:"color"`
	Fields   []slackField `json:"fields,omitempty"`
	Footer   string       `json:"footer,omitempty"`
}

type slackField struct {
	Title string `json:"title,omitempty"`
	Value string `json:"value"`
	Short bool   `json:"short"`
}

// slackMessage, iletiyi Slack'in biçimine çevirir: seviye ikonu, kalın seviye ve başlık text'te, ayrıntılar renkli kenarlı
// tek bir ekte. Seviye biçimlendirildiği için sunucu adındaki "*a*" da kalın görünür; yalnızca görünümü etkiler, araya görünmez
// karakter koymak "web_01" gibi adların kopyalanmasını bozardı. Uzun ek metnini
// Slack daralttığı için düz metin gövde yalnızca Card yokken kullanılır.
func slackMessage(msg Message) slackPayload {
	if msg.Card == nil {
		return slackPayload{Text: slackEscape(strings.TrimSpace(msg.Subject + "\n" + msg.Body))}
	}
	card := msg.Card
	title, fallback := slackEscape(card.Title), slackEscape(card.Title)
	if card.Status != "" {
		status := slackEscape(card.Status)
		title, fallback = slackIcon(card)+" *"+status+"* · "+title, status+" · "+fallback
	}
	att := slackAttachment{Fallback: fallback, Color: slackColor(card), Footer: slackEscape(card.Note)}
	for _, f := range card.Fields {
		att.Fields = append(att.Fields, slackField{Title: slackEscape(f.Label), Value: slackEscape(f.Value), Short: true})
	}
	if card.URL != "" {
		// Ekin kendi metni alanların üstünde görünür; başlıksız alan bağlantıyı en alta koyar.
		att.Fields = append(att.Fields, slackField{Value: "<" + slackURL.Replace(card.URL) + "|Panelde aç>"})
	}
	return slackPayload{Text: title, Attachments: []slackAttachment{att}}
}

// slackIcon, seviyenin ikonudur. Şekilleri de farklıdır (renk tek işaret değildir) ve paneldeki seviye ikonlarını izler:
// sekizgen, üçgen, "i".
func slackIcon(c *Card) string {
	switch {
	case c.Resolved:
		return "✅"
	case c.Level == model.AlertLevelCritical:
		return "🛑"
	case c.Level == model.AlertLevelWarning:
		return "⚠️"
	}
	return "ℹ️"
}

func slackColor(c *Card) string {
	switch {
	case c.Resolved:
		return "good"
	case c.Level == model.AlertLevelCritical:
		return "danger"
	case c.Level == model.AlertLevelWarning:
		return "warning"
	}
	return "#2563eb"
}

var (
	slackText = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	slackURL  = strings.NewReplacer("&", "&amp;", "<", "%3C", ">", "%3E", "|", "%7C")
)

// slackEscape, Slack'in denetim karakterlerini etkisizleştirir: aksi halde "<!channel>" adlı bir sunucu kanaldaki herkese
// bildirim atardı.
func slackEscape(s string) string { return slackText.Replace(s) }
