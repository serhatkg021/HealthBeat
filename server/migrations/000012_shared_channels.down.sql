-- 000012'nin geri alınması. Ortak hedefler (ör. Slack), webhook adresleri ve onlara giden kurallar SİLİNİR: eski sürüm
-- bunları tanımaz. Kuyrukta bekleyen iletileri eski sürüm "kanal yok" diye kapatır.
ALTER TABLE notification_outbox DROP COLUMN payload;

DELETE FROM notification_routes WHERE user_id IS NULL AND contact_id IS NULL;
ALTER TABLE notification_routes DROP CONSTRAINT notification_routes_recipient_chk;
ALTER TABLE notification_routes ADD CONSTRAINT notification_routes_one_recipient_chk
    CHECK ((user_id IS NOT NULL) <> (contact_id IS NOT NULL));

DELETE FROM notification_channels WHERE channel NOT IN ('email', 'sms');
DROP INDEX notification_channels_name_uidx;
ALTER TABLE notification_channels DROP CONSTRAINT notification_channels_name_chk;
ALTER TABLE notification_channels DROP COLUMN name;
