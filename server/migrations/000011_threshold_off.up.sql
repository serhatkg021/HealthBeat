-- 000011: bir eşik, üst kapsamda tanımlı olsa da bir organizasyonda ya da sunucuda kapatılabilir (durum kurallarındaki
-- 'off' gibi). is_off satırı kapsamın kendi satırıdır ve devralmayı orada durdurur: o metrik alert üretmez. Seviyeleri
-- anlamsızdır (0 yazılır). Yalnızca sunucu geneli kapatılabilir; mount, container gibi konuya özel eşik silinerek
-- kaldırılır.
--
-- Yalnızca varsayılanlı sütun ve onun kısıtları eklenir, var olan eşikler açık kalır: güncelleme sırasında hâlâ çalışan
-- eski bir server süreci bu şemayla çalışır. Geri dönüş .down.sql ya da yedekle (docs/DISTRIBUTION.md §8.3).
ALTER TABLE threshold_defaults ADD COLUMN is_off BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE threshold_defaults ADD CONSTRAINT threshold_defaults_off_chk CHECK (NOT is_off OR duration_seconds IS NULL);

ALTER TABLE host_custom_thresholds ADD COLUMN is_off BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE host_custom_thresholds ADD CONSTRAINT host_custom_thresholds_off_chk CHECK (
    NOT is_off OR (duration_seconds IS NULL AND subject IS NULL));
