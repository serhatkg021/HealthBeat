-- Geri alma: kapatılmış eşik satırları silinir (o kapsamlar yeniden üst kapsamdan devralır), sonra sütun kaldırılır.
-- Satırlar kalsaydı eski server onları 0 seviyeli, açık eşikler sanırdı. Sütunla birlikte kısıtları da gider.
DELETE FROM threshold_defaults WHERE is_off;
DELETE FROM host_custom_thresholds WHERE is_off;

ALTER TABLE threshold_defaults DROP COLUMN is_off;
ALTER TABLE host_custom_thresholds DROP COLUMN is_off;
