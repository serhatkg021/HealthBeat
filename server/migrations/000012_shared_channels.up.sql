-- 000012: ortak hedefe giden bildirim kanalları (ör. bir Slack kanalı). Her hedef bir notification_channels satırıdır;
-- webhook adresi secret_enc'tedir. Kuralın alıcısı bir kişi değil, kanalın kendisidir.
--   * notification_channels.name: panelde görünen ad. Anahtar (channel) değişmez, çünkü kurallar ve şifreli sır ona
--     bağlıdır; ad serbestçe değiştirilebilir.
--   * notification_routes: kişiye giden kanalda (e-posta, SMS) tam bir kişi, ortak hedefte hiç kişi olmaz.
--   * notification_outbox.payload: iletinin alanlara ayrılmış hâli (sunucu, seviye, değer…); düz metin gövdeden
--     çıkarılamaz. Boşsa kanal konu ve gövdeyi kullanır.
--
-- Yalnızca sütun eklenir ve bir kısıt genişletilir: güncelleme sırasında hâlâ çalışan eski bir server süreci bu şemayla
-- çalışır (yalnızca e-posta kuralı yazar; alıcısı boş kuralı adresi olmadığı için atlar). Geri dönüş .down.sql ya da
-- yedekle (docs/DISTRIBUTION.md §8.3).
ALTER TABLE notification_channels ADD COLUMN name TEXT NOT NULL DEFAULT '';
UPDATE notification_channels SET name = 'E-posta' WHERE channel = 'email';
ALTER TABLE notification_channels ADD CONSTRAINT notification_channels_name_chk
    CHECK (name = btrim(name) AND char_length(name) <= 80);
-- Aynı hizmette iki hedef aynı adı taşıyamaz: kurallarda ve bildirim geçmişinde ayırt edilemezlerdi.
CREATE UNIQUE INDEX notification_channels_name_uidx ON notification_channels (provider, lower(name)) WHERE name <> '';

ALTER TABLE notification_routes DROP CONSTRAINT notification_routes_one_recipient_chk;
ALTER TABLE notification_routes ADD CONSTRAINT notification_routes_recipient_chk CHECK (
    CASE WHEN channel IN ('email', 'sms') THEN (user_id IS NOT NULL) <> (contact_id IS NOT NULL)
         ELSE user_id IS NULL AND contact_id IS NULL END);

ALTER TABLE notification_outbox ADD COLUMN payload JSONB;
