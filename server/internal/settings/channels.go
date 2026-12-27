package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"healthbeat-server/internal/model"
	"healthbeat-server/internal/notify"
	"healthbeat-server/internal/store"
)

// ErrUnknownChannel, tanımlı olmayan bir kanal adı verildiğinde döner.
var ErrUnknownChannel = errors.New("unknown notification channel")

// Kanal türleri (notification_channels.provider).
const (
	providerSMTP  = "smtp"
	providerSlack = "slack"
)

// sharedProviders, panelden eklenebilen ortak hedef türleridir; e-posta kurulumla gelir ve tektir.
var sharedProviders = []string{providerSlack}

const maxChannelName = 80

// SMTPConfig, e-posta kanalının (provider "smtp") sır olmayan ayarıdır; şifre kanalın secret'ıdır.
type SMTPConfig struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	From     string `json:"from"`
}

// ChannelPatch, bir kanal değişikliğidir: nil alan "dokunma" demektir. Config'te verilen anahtarlar mevcut ayarın üstüne
// yazılır (verilmeyenler korunur). Secret şifre ya da webhook adresidir; "" ise şifre silinir (webhook adresi silinemez).
// Name yalnızca ortak hedeflerde değişir.
type ChannelPatch struct {
	Name    *string         `json:"name"`
	Enabled *bool           `json:"enabled"`
	Config  json.RawMessage `json:"config"`
	Secret  *string         `json:"secret"`
}

// Channels, bildirim kanallarının bellekteki kopyasını tutar ve değişiklikleri doğrulayıp yazar (bkz. Service). Kanal
// değişince abonelere (ör. e-posta göndericisi) haber verilir; yeniden başlatma gerekmez.
type Channels struct {
	store  *store.NotificationChannels
	mailer *notify.Mailer // deneme gönderimleri için

	cur atomic.Pointer[map[string]model.NotificationChannel]

	mu   sync.Mutex // yazmaları sıraya koyar (bkz. Service.mu)
	subs []func(old, updated model.NotificationChannel)
}

// NewChannels, kanalları veritabanından okur. mailer, e-posta kanalının deneme gönderimlerinde kullanılır.
func NewChannels(ctx context.Context, st *store.NotificationChannels, mailer *notify.Mailer) (*Channels, error) {
	list, err := st.List(ctx)
	if err != nil {
		return nil, err
	}
	c := &Channels{store: st, mailer: mailer}
	all := make(map[string]model.NotificationChannel, len(list))
	for _, ch := range list {
		if ch.SecretUnreadable {
			slog.ErrorContext(ctx, "notification channel: the stored secret cannot be decrypted (has SECRETS_ENCRYPTION_KEY changed?); the channel cannot send until the secret is entered again in Settings",
				"channel", ch.Channel)
		}
		all[ch.Channel] = ch
	}
	c.cur.Store(&all)
	return c, nil
}

// Get, bir kanalın güncel hâlidir (kilitsiz).
func (c *Channels) Get(channel string) (model.NotificationChannel, bool) {
	ch, ok := (*c.cur.Load())[channel]
	return ch, ok
}

// List, bütün kanallardır (ada göre sıralı).
func (c *Channels) List() []model.NotificationChannel {
	all := *c.cur.Load()
	out := make([]model.NotificationChannel, 0, len(all))
	for _, name := range slices.Sorted(maps.Keys(all)) {
		out = append(out, all[name])
	}
	return out
}

// RuleCounts, her kanala bağlı bildirim kuralı sayısıdır.
func (c *Channels) RuleCounts(ctx context.Context) (map[string]int, error) {
	return c.store.RuleCounts(ctx)
}

// OnChange, her başarılı kanal değişikliğinden sonra çağrılacak bir abone ekler (bkz. Service.OnChange).
func (c *Channels) OnChange(fn func(old, updated model.NotificationChannel)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.subs = append(c.subs, fn)
}

// Update, kanalı doğrular ve yazar. Geçersiz bir değer *FieldError döndürür ve hiçbir şey yazılmaz. Dönen değişiklik
// listesinde şifrenin kendisi yer almaz (yalnızca ayarlı olup olmadığı).
func (c *Channels) Update(ctx context.Context, actor *uuid.UUID, channel string, p ChannelPatch) (Changes, error) {
	if p.Name == nil && p.Enabled == nil && p.Config == nil && p.Secret == nil {
		return nil, ErrNothingToChange
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	old, ok := c.Get(channel)
	if !ok {
		return nil, ErrUnknownChannel
	}
	next := old
	if p.Name != nil {
		if !Shared(old) {
			return nil, &FieldError{"name", "bu kanalın adı değiştirilemez"}
		}
		name, err := channelName(*p.Name)
		if err != nil {
			return nil, err
		}
		next.Name = name
	}
	if p.Enabled != nil {
		next.Enabled = *p.Enabled
	}
	if p.Secret != nil {
		secret, err := normalizeSecret(old.Provider, *p.Secret)
		if err != nil {
			return nil, err
		}
		p.Secret = &secret
		next.Secret, next.SecretSet, next.SecretUnreadable = secret, secret != "", false
	}
	config, err := mergeConfig(old.Config, p.Config)
	if err != nil {
		return nil, err
	}
	if next.Config, err = normalizeConfig(next.Provider, config); err != nil {
		return nil, err
	}
	if next.Enabled {
		if err := readyToSend(next); err != nil {
			return nil, err
		}
	}

	// Karşılaştırma olağan biçimler arasında yapılır: migration'ın yazdığı eksik ayar ({"port": 587}) ilk kayıtta
	// tamamlanır, bu bir değişiklik sayılmaz.
	before := old
	if m, err := mergeConfig(old.Config, nil); err == nil {
		if n, err := normalizeConfig(old.Provider, m); err == nil {
			before.Config = n
		}
	}
	changes := channelChanges(before, next, p.Secret != nil)
	if len(changes) == 0 {
		return changes, nil
	}
	updated, err := c.store.Save(ctx, actor, next, p.Secret)
	if err != nil {
		return nil, nameTaken(err)
	}
	c.remember(updated)
	for _, fn := range c.subs {
		fn(old, updated)
	}
	for _, f := range slices.Sorted(maps.Keys(changes)) {
		slog.InfoContext(ctx, "notification channel: changed", "channel", channel, "setting", string(f),
			"old", changes[f].Old, "new", changes[f].New)
	}
	return changes, nil
}

// Create, yeni bir ortak hedef ekler (ör. provider "slack"); adı ve webhook adresi zorunludur, Enabled verilmezse açıktır.
// Hedef hemen kullanılabilir. Geçersiz bir değer *FieldError döndürür.
func (c *Channels) Create(ctx context.Context, actor *uuid.UUID, provider string, p ChannelPatch) (model.NotificationChannel, error) {
	var none model.NotificationChannel
	if !slices.Contains(sharedProviders, provider) {
		return none, &FieldError{"provider", "bu türde hedef eklenemez"}
	}
	ch := model.NotificationChannel{Provider: provider, Enabled: p.Enabled == nil || *p.Enabled}
	var name, secret string
	if p.Name != nil {
		name = *p.Name
	}
	if p.Secret != nil {
		secret = *p.Secret
	}
	var err error
	if ch.Name, err = channelName(name); err != nil {
		return none, err
	}
	if secret, err = normalizeSecret(provider, secret); err != nil {
		return none, err
	}
	config, err := mergeConfig(json.RawMessage(`{}`), p.Config)
	if err != nil {
		return none, err
	}
	if ch.Config, err = normalizeConfig(provider, config); err != nil {
		return none, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	created, err := c.store.Create(ctx, actor, ch, secret)
	if err != nil {
		return none, nameTaken(err)
	}
	c.remember(created)
	slog.InfoContext(ctx, "notification channel: added", "channel", created.Channel, "name", created.Name, "enabled", created.Enabled)
	return created, nil
}

// Delete, bir ortak hedefi siler; kuyrukta bekleyen iletileri gönderilmeden kapanır. Kuralı olan hedef silinmez (store.ErrChannelInUse); e-posta silinemez.
func (c *Channels) Delete(ctx context.Context, channel string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch, ok := c.Get(channel)
	if !ok || !Shared(ch) {
		return ErrUnknownChannel
	}
	if err := c.store.Delete(ctx, channel); err != nil {
		return err
	}
	all := maps.Clone(*c.cur.Load())
	delete(all, channel)
	c.cur.Store(&all)
	slog.InfoContext(ctx, "notification channel: deleted", "channel", channel, "name", ch.Name)
	return nil
}

// Shared, kanalın ortak bir hedef olup olmadığıdır (kişiye giden e-posta değil).
func Shared(ch model.NotificationChannel) bool { return slices.Contains(sharedProviders, ch.Provider) }

// errChannelOff, kuyruktaki bildirim gönderilmeden kapatılan hedefin hatasıdır.
var errChannelOff = &notify.SendError{Err: errors.New("the channel is turned off"), Permanent: true}

// Notifier, kanalın göndericisini o anki ayarıyla döndürür (notify.Directory): panelde yapılan değişiklik bir sonraki
// gönderimde geçerlidir. Kapalı ya da adresi çözülemeyen ortak hedefin göndericisi bağlanmadan hata verir.
func (c *Channels) Notifier(channel string) (notify.Notifier, bool) {
	ch, ok := c.Get(channel)
	if !ok {
		return nil, false
	}
	switch ch.Provider {
	case providerSMTP:
		return notify.EmailChannel{Mailer: c.mailer}, true
	case providerSlack:
		n := notify.SlackChannel{Key: ch.Channel, URL: ch.Secret}
		switch {
		case !ch.Enabled:
			n.Blocked = errChannelOff
		case !ch.SecretSet:
			n.Blocked = ErrSecretUnreadable
		}
		return n, true
	}
	return nil, false
}

// testCard, ortak hedefe giden deneme iletisidir.
var testCard = notify.Card{Title: "HealthBeat deneme iletisi", Level: model.AlertLevelInfo,
	Fields: []notify.CardField{{Label: "Durum", Value: "Bu iletiyi görüyorsanız hedef çalışıyor."}}}

// Test, kanalın kayıtlı ayarıyla hemen (kuyruğa girmeden) bir deneme iletisi gönderir; kanal kapalıyken de çalışır,
// böylece açmadan önce denenebilir. to yalnızca e-postada kullanılır; ortak hedefin alıcısı kendisidir. Başarılıysa
// kanal doğrulanmış (verified_at) sayılır. Gönderim hatası olduğu gibi döner (karşı tarafın yanıtı yöneticiye sorunu
// söyler).
func (c *Channels) Test(ctx context.Context, channel, to string) error {
	ch, ok := c.Get(channel)
	if !ok {
		return ErrUnknownChannel
	}
	var send func() error
	switch ch.Provider {
	case providerSMTP:
		addr, err := model.NormalizeEmail(to)
		if err != nil {
			return &FieldError{"to", err.Error()}
		}
		send = func() error {
			return c.mailer.SendWith(ctx, smtpNotifyConfig(ch), []string{addr}, "[HealthBeat] Deneme e-postası",
				"Bu ileti HealthBeat panelindeki e-posta kanalı ayarını denemek için gönderildi. Aldıysanız ayar çalışıyor.\n")
		}
	case providerSlack:
		send = func() error {
			return notify.SlackChannel{Key: ch.Channel, URL: ch.Secret}.Send(ctx, ch.Name, notify.Message{Card: &testCard})
		}
	default:
		return fmt.Errorf("%w: %s cannot be tested", ErrUnknownChannel, channel)
	}
	if err := readyToSend(ch); err != nil {
		return err
	}
	if err := send(); err != nil {
		return err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	updated, err := c.store.MarkVerified(ctx, channel)
	if err != nil {
		return err
	}
	c.remember(updated)
	return nil
}

// ErrSecretUnreadable, kayıtlı şifresi çözülemeyen bir kanalla gönderim denendiğinde döner.
var ErrSecretUnreadable = errors.New("the channel's stored secret cannot be decrypted; enter it again in Settings")

// MailerConfig, e-posta kanalının göndericiye verilecek ayarıdır: kanal kapalıysa boş (gönderim yalnızca loglanır).
// Şifresi çözülemeyen açık kanal gönderimi engeller (SMTP sunucusuna şifresiz bağlanılmaz); kuyruktaki bildirimler
// şifre yeniden girilene kadar yeniden denenir.
func MailerConfig(ch model.NotificationChannel) notify.Config {
	if !ch.Enabled {
		return notify.Config{}
	}
	cfg := smtpNotifyConfig(ch)
	if ch.SecretUnreadable {
		cfg.Blocked = ErrSecretUnreadable
	}
	return cfg
}

func smtpNotifyConfig(ch model.NotificationChannel) notify.Config {
	var cfg SMTPConfig
	_ = json.Unmarshal(ch.Config, &cfg) // normalizeConfig'ten geçmiş ayar
	return notify.Config{Host: cfg.Host, Port: strconv.Itoa(cfg.Port), Username: cfg.Username, Password: ch.Secret, From: cfg.From}
}

// remember, yazılmış bir kanalı bellekteki kopyaya koyar (c.mu altında).
func (c *Channels) remember(ch model.NotificationChannel) {
	all := maps.Clone(*c.cur.Load())
	all[ch.Channel] = ch
	c.cur.Store(&all)
}

// mergeConfig, patch'teki anahtarları mevcut ayarın üstüne yazar.
func mergeConfig(current, patch json.RawMessage) (map[string]any, error) {
	out := map[string]any{}
	if err := json.Unmarshal(current, &out); err != nil {
		return nil, err
	}
	if patch == nil {
		return out, nil
	}
	var p map[string]any
	if err := json.Unmarshal(patch, &p); err != nil || p == nil {
		return nil, &FieldError{"config", "bir nesne olmalı"}
	}
	maps.Copy(out, p)
	return out, nil
}

// normalizeSecret, şifreyi ya da webhook adresini doğrular.
func normalizeSecret(provider, secret string) (string, error) {
	if provider == providerSlack {
		u, err := notify.ParseWebhookURL(secret)
		if err != nil {
			return "", &FieldError{"secret", err.Error()}
		}
		return u, nil
	}
	if strings.ContainsAny(secret, "\r\n") {
		return "", &FieldError{"secret", "satır sonu içeremez"}
	}
	return secret, nil
}

// channelName, bir ortak hedefin adını doğrular.
func channelName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", &FieldError{"name", "ad girilmeli"}
	case utf8.RuneCountInString(name) > maxChannelName:
		return "", &FieldError{"name", fmt.Sprintf("en çok %d karakter olabilir", maxChannelName)}
	case strings.ContainsFunc(name, unicode.IsControl):
		return "", &FieldError{"name", "satır sonu gibi denetim karakterleri içeremez"}
	}
	return name, nil
}

func nameTaken(err error) error {
	if errors.Is(err, store.ErrChannelNameTaken) {
		return &FieldError{"name", "bu adda bir hedef zaten var"}
	}
	return err
}

// normalizeConfig, bir kanalın ayarını provider'ının kurallarıyla doğrular ve olağan biçimde döndürür.
func normalizeConfig(provider string, config map[string]any) (json.RawMessage, error) {
	switch provider {
	case providerSlack: // adres dışında ayarı yok; adres sırdır (normalizeSecret)
		if len(config) != 0 {
			return nil, &FieldError{"config", "bu kanalın ek ayarı yok"}
		}
		return json.RawMessage(`{}`), nil
	case providerSMTP:
		raw, _ := json.Marshal(config)
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		var cfg SMTPConfig
		if err := dec.Decode(&cfg); err != nil {
			return nil, &FieldError{"config", "tanınmayan ya da yanlış türde bir alan var (host, port, username, from)"}
		}
		cfg.Host = strings.TrimSpace(cfg.Host)
		cfg.Username = strings.TrimSpace(cfg.Username)
		cfg.From = strings.TrimSpace(cfg.From)
		if cfg.Host != "" && strings.ContainsAny(cfg.Host, " /:\t\r\n@") {
			return nil, &FieldError{"config.host", "yalnızca sunucu adı ya da IP olmalı (ör. smtp.example.com)"}
		}
		if cfg.Port < 1 || cfg.Port > 65535 {
			return nil, &FieldError{"config.port", "1 ile 65535 arasında olmalı"}
		}
		if strings.ContainsAny(cfg.Username, "\r\n") {
			return nil, &FieldError{"config.username", "satır sonu içeremez"}
		}
		if cfg.From != "" {
			from, err := model.NormalizeEmail(cfg.From)
			if err != nil {
				return nil, &FieldError{"config.from", err.Error()}
			}
			cfg.From = from
		}
		out, err := json.Marshal(cfg)
		return out, err
	}
	return nil, fmt.Errorf("unknown notification provider %q", provider)
}

// Ready, kanalın ayarının gönderim için yeterli olup olmadığıdır (değilse panel "Ayar gerekli" gösterir).
func Ready(ch model.NotificationChannel) bool { return readyToSend(ch) == nil }

// DisplayConfig, kanalın ayarını bütün alanlarıyla (olağan biçimde) döndürür; migration'ın yazdığı eksik ayar
// ({"port": 587}) boş alanlarla tamamlanır.
func DisplayConfig(ch model.NotificationChannel) json.RawMessage {
	if m, err := mergeConfig(ch.Config, nil); err == nil {
		if n, err := normalizeConfig(ch.Provider, m); err == nil {
			return n
		}
	}
	return ch.Config
}

// readyToSend, açık bir kanalın gönderim için gereken ayarlarının dolu olup olmadığını denetler.
func readyToSend(ch model.NotificationChannel) error {
	if ch.SecretUnreadable {
		if Shared(ch) {
			return &FieldError{"secret", "kayıtlı webhook adresi çözülemiyor (SECRETS_ENCRYPTION_KEY değişmiş): adres yeniden girilmeli"}
		}
		return &FieldError{"secret", "kayıtlı şifre çözülemiyor (SECRETS_ENCRYPTION_KEY değişmiş): şifre yeniden girilmeli"}
	}
	if Shared(ch) && !ch.SecretSet {
		return &FieldError{"secret", "webhook adresi girilmeli"}
	}
	if ch.Provider == providerSMTP {
		var cfg SMTPConfig
		_ = json.Unmarshal(ch.Config, &cfg)
		if cfg.Host == "" || cfg.From == "" {
			return &FieldError{"enabled", "ayar gerekli: SMTP sunucusu ve gönderen adresi girilmeli"}
		}
	}
	return nil
}

// channelChanges, bir kanal değişikliğinde değişen alanlardır ("config.<anahtar>" biçiminde). Şifrenin kendisi yazılmaz:
// verildiyse eski ve yeni hâli yalnızca "ayarlı mı" olarak görünür.
func channelChanges(old, next model.NotificationChannel, secretGiven bool) Changes {
	changes := Changes{}
	if old.Name != next.Name {
		changes["name"] = Change{Old: old.Name, New: next.Name}
	}
	if old.Enabled != next.Enabled {
		changes["enabled"] = Change{Old: old.Enabled, New: next.Enabled}
	}
	var before, after map[string]any
	_ = json.Unmarshal(old.Config, &before)
	_ = json.Unmarshal(next.Config, &after)
	for k, v := range after {
		if fmt.Sprint(before[k]) != fmt.Sprint(v) {
			changes[Field("config."+k)] = Change{Old: before[k], New: v}
		}
	}
	// Çözülemeyen şifre de kayıtlı bir şifredir: silinmesi ya da yenisinin girilmesi bir değişikliktir.
	if secretGiven && (old.Secret != next.Secret || old.SecretSet != next.SecretSet || old.SecretUnreadable) {
		changes["secret"] = Change{Old: old.SecretSet || old.SecretUnreadable, New: next.SecretSet}
	}
	return changes
}
