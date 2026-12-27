package store

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"healthbeat-server/internal/model"
	"healthbeat-server/internal/secretbox"
)

// NotificationChannels, sistem düzeyindeki bildirim kanallarının (notification_channels) SQL katmanıdır. Kanalın şifresi ya
// da token'ı secretbox ile şifreli saklanır ve kanal adına bağlanır: başka bir satıra kopyalanan değer çözülemez.
// Çözülemeyen şifreyle okunan kanal SecretUnreadable işaretiyle döner.
type NotificationChannels struct {
	pool *pgxpool.Pool
	box  *secretbox.Box
}

func NewNotificationChannels(pool *pgxpool.Pool, box *secretbox.Box) *NotificationChannels {
	return &NotificationChannels{pool: pool, box: box}
}

const (
	channelColumns = `channel, name, provider, enabled, config, secret_enc, verified_at, updated_at, updated_by`
	channelSelect  = `SELECT ` + channelColumns + ` FROM notification_channels`
)

func channelSecretAAD(channel string) string { return "notification_channels:" + channel }

func (s *NotificationChannels) scan(row interface{ Scan(...any) error }) (model.NotificationChannel, error) {
	var (
		c      model.NotificationChannel
		config []byte
		sealed *string
	)
	if err := row.Scan(&c.Channel, &c.Name, &c.Provider, &c.Enabled, &config, &sealed, &c.VerifiedAt, &c.UpdatedAt, &c.UpdatedBy); err != nil {
		return c, err
	}
	c.Config = json.RawMessage(config)
	if sealed != nil {
		// Çözülemeyen şifre hata değildir: kanal işaretlenir ve panelden yeniden girilebilir. Hata olsaydı anahtarı
		// değişen bir server hiç açılamaz, şifre de panelden düzeltilemezdi.
		if secret, err := s.box.Open(*sealed, channelSecretAAD(c.Channel)); err != nil {
			c.SecretUnreadable = true
		} else {
			c.Secret, c.SecretSet = secret, true
		}
	}
	return c, nil
}

// List, bütün kanalları adına göre sıralı döndürür.
func (s *NotificationChannels) List(ctx context.Context) ([]model.NotificationChannel, error) {
	rows, err := s.pool.Query(ctx, channelSelect+` ORDER BY channel`)
	if err != nil {
		return nil, err
	}
	return collect(rows, s.scan)
}

// Get, bir kanalı okur; yoksa ErrNotFound.
func (s *NotificationChannels) Get(ctx context.Context, channel string) (model.NotificationChannel, error) {
	c, err := s.scan(s.pool.QueryRow(ctx, channelSelect+` WHERE channel = $1`, channel))
	if isNoRows(err) {
		return c, ErrNotFound
	}
	return c, err
}

// Create, yeni bir ortak hedef ekler (ör. provider "slack"). Anahtarı burada üretilir ve bir daha değişmez: kurallar ve
// şifreli sır ona bağlıdır. Aynı hizmette aynı ad ErrChannelNameTaken döndürür.
func (s *NotificationChannels) Create(ctx context.Context, actor *uuid.UUID, c model.NotificationChannel, secret string) (model.NotificationChannel, error) {
	id := uuid.New()
	c.Channel = c.Provider + "-" + hex.EncodeToString(id[:6])
	sealed, err := s.box.Seal(secret, channelSecretAAD(c.Channel))
	if err != nil {
		return model.NotificationChannel{}, err
	}
	created, err := s.scan(s.pool.QueryRow(ctx,
		`INSERT INTO notification_channels (channel, name, provider, enabled, config, secret_enc, updated_by)
		 VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7)
		 RETURNING `+channelColumns,
		c.Channel, c.Name, c.Provider, c.Enabled, string(c.Config), sealed, actor))
	return created, channelWriteError(err)
}

// Delete, bir ortak hedefi siler. Kuralı olan hedef silinmez (ErrChannelInUse): kurallar sessizce kaybolmamalı. E-posta
// kanalı kurulumun parçasıdır, silinemez (ErrNotFound).
func (s *NotificationChannels) Delete(ctx context.Context, channel string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM notification_channels WHERE channel = $1 AND channel <> $2`, channel, model.ChannelEmail)
	switch {
	case pgErrorCode(err) == pgForeignKeyViolation:
		return ErrChannelInUse
	case err != nil:
		return err
	case tag.RowsAffected() == 0:
		return ErrNotFound
	}
	return nil
}

func channelWriteError(err error) error {
	switch pgErrorCode(err) {
	case pgUniqueViolation:
		return ErrChannelNameTaken
	case pgCheckViolation:
		return fmt.Errorf("%w (%v)", ErrSettingsInvalid, err)
	}
	return err
}

// Save, kanalın adını, açık/kapalı durumunu ve ayarını yazar. secret nil ise şifreye dokunulmaz, "" ise
// silinir, başka bir değerse şifrelenip yazılır. Ayar ya da şifre değişirse önceki başarılı deneme (verified_at)
// geçersiz sayılır.
func (s *NotificationChannels) Save(ctx context.Context, actor *uuid.UUID, c model.NotificationChannel, secret *string) (model.NotificationChannel, error) {
	var sealed *string
	if secret != nil && *secret != "" {
		v, err := s.box.Seal(*secret, channelSecretAAD(c.Channel))
		if err != nil {
			return model.NotificationChannel{}, err
		}
		sealed = &v
	}
	updated, err := s.scan(s.pool.QueryRow(ctx,
		`UPDATE notification_channels SET
		   name = $7, enabled = $2, config = $3::jsonb,
		   secret_enc = CASE WHEN $4 THEN $5 ELSE secret_enc END,
		   verified_at = CASE WHEN $4 OR config IS DISTINCT FROM $3::jsonb THEN NULL ELSE verified_at END,
		   updated_at = now(), updated_by = $6
		 WHERE channel = $1
		 RETURNING `+channelColumns,
		c.Channel, c.Enabled, string(c.Config), secret != nil, sealed, actor, c.Name))
	if isNoRows(err) {
		return updated, ErrNotFound
	}
	return updated, channelWriteError(err)
}

// MarkVerified, kanalın o anki ayarıyla deneme gönderiminin başarılı olduğunu kaydeder.
func (s *NotificationChannels) MarkVerified(ctx context.Context, channel string) (model.NotificationChannel, error) {
	c, err := s.scan(s.pool.QueryRow(ctx,
		`UPDATE notification_channels SET verified_at = now() WHERE channel = $1
		 RETURNING `+channelColumns, channel))
	if isNoRows(err) {
		return c, ErrNotFound
	}
	return c, err
}

// RuleCounts, her kanala bağlı bildirim kuralı sayısıdır (kuralı olmayan kanal yer almaz).
func (s *NotificationChannels) RuleCounts(ctx context.Context) (map[string]int, error) {
	rows, err := s.pool.Query(ctx, `SELECT channel, count(*) FROM notification_routes GROUP BY channel`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var ch string
		var n int
		if err := rows.Scan(&ch, &n); err != nil {
			return nil, err
		}
		out[ch] = n
	}
	return out, rows.Err()
}
