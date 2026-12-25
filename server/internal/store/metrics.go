package store

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"healthbeat-server/internal/model"
)

type Metrics struct {
	pool *pgxpool.Pool
}

func NewMetrics(pool *pgxpool.Pool) *Metrics {
	return &Metrics{pool: pool}
}

// Insert, bir metrik satırı yazar. series protokol 4'ün zaman serisidir (bkz. model.MetricsIngestRequest.Series);
// boş alanları NULL yazılır (eski agent ya da toplanamadı).
func (s *Metrics) Insert(ctx context.Context, hostID uuid.UUID, cpuPct, ramPct float64, disk []model.DiskUsage, series model.MetricSeries) error {
	if disk == nil {
		disk = []model.DiskUsage{}
	}
	diskJSON, err := json.Marshal(disk)
	if err != nil {
		return err
	}
	systemJSON, err := jsonOrNull(series.System, series.System == nil)
	if err != nil {
		return err
	}
	diskIOJSON, err := jsonOrNull(series.DiskIO, len(series.DiskIO) == 0)
	if err != nil {
		return err
	}
	netIOJSON, err := jsonOrNull(series.NetIO, len(series.NetIO) == 0)
	if err != nil {
		return err
	}

	_, err = s.pool.Exec(ctx,
		`INSERT INTO metrics (host_id, cpu_usage_pct, ram_usage_pct, disk_json, system_json, disk_io_json, net_io_json)
		 VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb, $7::jsonb)
		 ON CONFLICT (host_id, recorded_at) DO NOTHING`,
		hostID, cpuPct, ramPct, string(diskJSON), systemJSON, diskIOJSON, netIOJSON,
	)
	return err
}

// jsonOrNull, v'yi JSONB parametresi olarak kodlar; empty ise nil (NULL) döner.
func jsonOrNull(v any, empty bool) (*string, error) {
	if empty {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	str := string(b)
	return &str, nil
}

// Makul bir raporun asla aşamayacağı sınırlar; bunların dışındaki değerler hatalı ya da
// düşmanca bir agent'tan gelir ve tek bir container'ın veritabanının tüm raporu reddetmesine
// (ve böylece kaybetmesine) yol açmaması için kırpılır.
const (
	maxContainerCPUPct = 1_000_000.0 // NUMERIC(9,2) 9.999.999,99'a kadar tutar
	maxContainerRAMMB  = 1_000_000_000.0
)

func clamp(v, lo, hi float64) float64 {
	if v != v { // NaN
		return lo
	}
	return math.Min(math.Max(v, lo), hi)
}

// sanitizeContainer sayısal alanları şemanın kabul ettiği aralığa kırpar ve durumu şemanın
// reddedeceği bir container için false bildirir.
func sanitizeContainer(c model.DockerContainerReport) (model.DockerContainerReport, bool) {
	if !model.ValidDockerStatus(c.Status) {
		return c, false
	}
	c.CPUPct = clamp(c.CPUPct, 0, maxContainerCPUPct)
	c.RAMMB = clamp(c.RAMMB, 0, maxContainerRAMMB)
	if c.RestartCount < 0 {
		c.RestartCount = 0
	}
	if c.UptimeSeconds < 0 {
		c.UptimeSeconds = 0
	}
	// Protokol 4 alanları bilgi içindir: bilinmeyen sağlık durumu ya da negatif sayaç container'ı reddettirmez, yalnızca
	// o alan "bilinmiyor" olur.
	if !model.ValidDockerHealth(c.Health) {
		c.Health = ""
	}
	if c.HealthFailingStreak != nil && *c.HealthFailingStreak < 0 {
		c.HealthFailingStreak = nil
	}
	return c, true
}

// ReplaceDockerContainers, bir host için saklanan container listesini son rapora eşitler:
// raporlanan container'lar upsert edilir (host+ad başına bir satır; böylece agent'lar ne
// kadar sık rapor verirse versin tablo filo kadar küçük kalır) ve artık raporlanmayanlar
// kaldırılır. Boş bir rapor bu yüzden listeyi temizler — tüm container'ları durdurmuş ya da
// hiç Docker'ı olmayan bir sunucu hiç göstermez.
func (s *Metrics) ReplaceDockerContainers(ctx context.Context, hostID uuid.UUID, containers []model.DockerContainerReport) error {
	// Kararlı bir sıra, aynı host için eşzamanlı raporlar arasında kilit sırası kilitlenmelerini
	// önler; yinelenen adlardan sonuncusunu tutmak "en yeni kazanır"ı yansıtır.
	byName := make(map[string]model.DockerContainerReport, len(containers))
	for _, c := range containers {
		c, ok := sanitizeContainer(c)
		if !ok {
			slog.WarnContext(ctx, "docker report: skipping container with unknown status", "host_id", hostID.String(), "container", c.Name, "status", c.Status)
			continue
		}
		byName[c.Name] = c
	}
	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	for _, name := range names {
		c := byName[name]
		if _, err := tx.Exec(ctx,
			`INSERT INTO docker_containers (host_id, name, image, status, cpu_pct, ram_mb, restart_count, uptime_seconds,
			                                health, health_failing_streak, exit_code, oom_killed, reported_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, ''), $10, $11, $12, now())
			 ON CONFLICT (host_id, name) DO UPDATE SET
			     image = EXCLUDED.image, status = EXCLUDED.status, cpu_pct = EXCLUDED.cpu_pct,
			     ram_mb = EXCLUDED.ram_mb, restart_count = EXCLUDED.restart_count,
			     uptime_seconds = EXCLUDED.uptime_seconds, health = EXCLUDED.health,
			     health_failing_streak = EXCLUDED.health_failing_streak, exit_code = EXCLUDED.exit_code,
			     oom_killed = EXCLUDED.oom_killed, reported_at = EXCLUDED.reported_at`,
			hostID, c.Name, c.Image, c.Status, c.CPUPct, c.RAMMB, c.RestartCount, c.UptimeSeconds,
			c.Health, c.HealthFailingStreak, c.ExitCode, c.OOMKilled,
		); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx,
		`DELETE FROM docker_containers WHERE host_id = $1 AND name <> ALL($2::text[])`,
		hostID, names,
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// metricBatchSize, EachBatchInRange'in bir seferde okuduğu satır sayısıdır.
const metricBatchSize = 2000

// EachBatchInRange, aralıktaki HAM satırları (kovalama/ortalama yok) zaman sırasıyla, gruplar hâlinde fn'e verir; geçmiş
// grafiklerini besler (bkz. docs/MIMARI.md bölüm 7: GET /hosts/:id/metrics?from=&to=). Aralık ne kadar geniş olursa olsun
// bellekte tek bir grup durur ve gruplar arasında veritabanı bağlantısı tutulmaz (yavaş bir istemci havuzu tüketmesin).
// points yalnızca çağrı boyunca geçerlidir; fn'in hatası okumayı durdurur ve olduğu gibi döner.
func (s *Metrics) EachBatchInRange(ctx context.Context, hostID uuid.UUID, from, to time.Time, fn func(points []model.MetricPoint) error) error {
	points := make([]model.MetricPoint, 0, metricBatchSize)
	op := ">="
	for {
		rows, err := s.pool.Query(ctx,
			`SELECT `+metricPointColumns+`
			 FROM metrics
			 WHERE host_id = $1 AND recorded_at `+op+` $2 AND recorded_at <= $3
			 ORDER BY recorded_at LIMIT $4`,
			hostID, from, to, metricBatchSize,
		)
		if err != nil {
			return err
		}
		points = points[:0]
		for rows.Next() {
			p, err := scanMetricPoint(rows)
			if err != nil {
				rows.Close()
				return err
			}
			points = append(points, p)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(points) > 0 {
			if err := fn(points); err != nil {
				return err
			}
		}
		if len(points) < metricBatchSize {
			return nil
		}
		from, op = points[len(points)-1].Timestamp, ">" // (host_id, recorded_at) birincil anahtardır: satır atlanmaz
	}
}

const metricPointColumns = `recorded_at, cpu_usage_pct, ram_usage_pct, disk_json, system_json, disk_io_json, net_io_json`

// scanMetricPoint, metricPointColumns sırasıyla bir satırı okur. Protokol 4 sütunları çözülmeden (saklandığı gibi)
// alınır; NULL ise alan boş kalır.
func scanMetricPoint(row interface{ Scan(...any) error }) (model.MetricPoint, error) {
	var p model.MetricPoint
	var diskJSON []byte
	if err := row.Scan(&p.Timestamp, &p.CPUUsagePct, &p.RAMUsagePct, &diskJSON, &p.System, &p.DiskIO, &p.NetIO); err != nil {
		return model.MetricPoint{}, err
	}
	if len(diskJSON) > 0 {
		if err := json.Unmarshal(diskJSON, &p.Disk); err != nil {
			return model.MetricPoint{}, err
		}
	}
	return p, nil
}

// PurgeOlderThan, cutoff'tan eski metrik örneklerini en eskiden başlayarak, tek bir ifade
// kilitleri uzun süre tutmasın ya da WAL'ı şişirmesin diye gruplar halinde siler. Kaç satır
// sildiğini döndürür ve ctx biterse erken durur.
func (s *Metrics) PurgeOlderThan(ctx context.Context, cutoff time.Time, batchSize int) (int64, error) {
	return purgeInBatches(ctx, s.pool,
		`DELETE FROM metrics WHERE (host_id, recorded_at) IN (
		     SELECT host_id, recorded_at FROM metrics WHERE recorded_at < $1 ORDER BY recorded_at LIMIT $2)`,
		cutoff, batchSize)
}

// LatestDockerContainers, her container'ın en son raporlanan durumunu döndürür (bkz.
// docs/MIMARI.md bölüm 7: GET /hosts/:id/docker).
func (s *Metrics) LatestDockerContainers(ctx context.Context, hostID uuid.UUID) ([]model.DockerContainerReport, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT name, image, status, cpu_pct, ram_mb, restart_count, uptime_seconds,
		        COALESCE(health, ''), health_failing_streak, exit_code, oom_killed
		 FROM docker_containers
		 WHERE host_id = $1
		 ORDER BY name`,
		hostID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	containers := []model.DockerContainerReport{}
	for rows.Next() {
		var c model.DockerContainerReport
		if err := rows.Scan(&c.Name, &c.Image, &c.Status, &c.CPUPct, &c.RAMMB, &c.RestartCount, &c.UptimeSeconds,
			&c.Health, &c.HealthFailingStreak, &c.ExitCode, &c.OOMKilled); err != nil {
			return nil, err
		}
		containers = append(containers, c)
	}
	return containers, rows.Err()
}

// Latest, host'ın en son ham metrik örneğini döndürür; hiç örnek yoksa ErrNotFound. Panelin "Genel" sekmesindeki anlık
// kartları besler (GET /hosts/:id/metrics/latest): tek satırdır, (host_id, recorded_at) birincil anahtarından okunur.
func (s *Metrics) Latest(ctx context.Context, hostID uuid.UUID) (model.MetricPoint, error) {
	p, err := scanMetricPoint(s.pool.QueryRow(ctx,
		`SELECT `+metricPointColumns+` FROM metrics WHERE host_id = $1 ORDER BY recorded_at DESC LIMIT 1`, hostID))
	if isNoRows(err) {
		return model.MetricPoint{}, ErrNotFound
	}
	return p, err
}

// LatestDisks, host'ın en son raporundaki mount'ları döndürür — panelin hangi mount'ların
// alert üretebileceğini seçerken sunduğu şey. Hiç rapor yoksa boş liste.
func (s *Metrics) LatestDisks(ctx context.Context, hostID uuid.UUID) ([]model.DiskUsage, error) {
	p, err := s.Latest(ctx, hostID)
	if errors.Is(err, ErrNotFound) {
		return []model.DiskUsage{}, nil
	}
	if err != nil {
		return nil, err
	}
	if p.Disk == nil {
		return []model.DiskUsage{}, nil
	}
	return p.Disk, nil
}

// RecentReportedMounts, host'ın herhangi bir disk listeleyen son n raporunun mount
// yollarını, en yeniden başlayarak döndürür. Boş disk listeli raporlar atlanır: agent disk
// toplaması başarısız olduğunda bir tane gönderir ve bu, belirli bir mount hakkında hiçbir şey söylemez.
func (s *Metrics) RecentReportedMounts(ctx context.Context, hostID uuid.UUID, n int) ([]map[string]struct{}, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT disk_json FROM metrics
		 WHERE host_id = $1 AND jsonb_array_length(disk_json) > 0
		 ORDER BY recorded_at DESC LIMIT $2`, hostID, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]struct{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var disks []model.DiskUsage
		if err := json.Unmarshal(raw, &disks); err != nil {
			return nil, err
		}
		set := make(map[string]struct{}, len(disks))
		for _, d := range disks {
			set[d.Mount] = struct{}{}
		}
		out = append(out, set)
	}
	return out, rows.Err()
}

// PreviousDisks, sunucunun bir önceki raporunun disk listesidir (son satırdan bir önceki; alert motoru son satır
// yazıldıktan sonra çağırır). Önceki rapor yoksa boş.
func (s *Metrics) PreviousDisks(ctx context.Context, hostID uuid.UUID) ([]model.DiskUsage, error) {
	var raw []byte
	err := s.pool.QueryRow(ctx,
		`SELECT disk_json FROM metrics WHERE host_id = $1 ORDER BY recorded_at DESC LIMIT 1 OFFSET 1`, hostID).Scan(&raw)
	if isNoRows(err) {
		return []model.DiskUsage{}, nil
	}
	if err != nil {
		return nil, err
	}
	var disks []model.DiskUsage
	if err := json.Unmarshal(raw, &disks); err != nil {
		return nil, err
	}
	return disks, nil
}
