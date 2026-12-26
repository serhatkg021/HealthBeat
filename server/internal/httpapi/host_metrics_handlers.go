package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"healthbeat-server/internal/downsample"
	"healthbeat-server/internal/model"
	"healthbeat-server/internal/store"
)

// handleGetHostMetrics, panelin host detay sayfasını besler: "Genel" sekmesindeki anlık kartlar
// dizinin son elemanını kullanır, geçmiş grafiği tüm diziyi (bkz. docs/MIMARI.md bölüm 7:
// GET /hosts/:id/metrics?from=&to=&points=). points yoksa yanıt aralıktaki ham satırların tamamıdır. points verilirse en
// çok o kadar nokta döner: aralıktaki satırlar daha çoksa zaman dilimlerinin en düşük ve en yüksek değerleri (bkz.
// downsample), değilse yine ham satırlar. Değerler hiçbir durumda ortalanmaz.
func (d *Deps) handleGetHostMetrics(w http.ResponseWriter, r *http.Request) error {
	fail := failWith("metrikler alınamadı")
	host, err := d.viewableHost(r, "get host metrics", fail)
	if err != nil {
		return err
	}

	to := time.Now()
	from := to.Add(-24 * time.Hour)
	if v := r.URL.Query().Get("to"); v != "" {
		parsed, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return badRequest("to RFC3339 biçiminde olmalı")
		}
		to = parsed
	}
	if v := r.URL.Query().Get("from"); v != "" {
		parsed, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return badRequest("from RFC3339 biçiminde olmalı")
		}
		from = parsed
	}
	if from.After(to) {
		return badRequest("from, to'dan önce olmalı")
	}
	if v := r.URL.Query().Get("points"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 2 || n > maxMetricPoints {
			return badRequest(fmt.Sprintf("points 2 ile %d arasında bir tam sayı olmalı", maxMetricPoints))
		}
		points, err := d.reducedMetrics(r.Context(), host.ID, from, to, n)
		if err != nil {
			return fail("get host metrics", err)
		}
		writeJSON(w, http.StatusOK, points)
		return nil
	}

	// Yanıt grup grup yazılır: geniş bir aralık (yüz binlerce satır) belleğe bütünüyle alınmaz.
	var buf bytes.Buffer
	started := false
	err = d.metrics.EachBatchInRange(r.Context(), host.ID, from, to, func(points []model.MetricPoint) error {
		buf.Reset()
		for _, p := range points {
			b, err := json.Marshal(p)
			if err != nil {
				return err
			}
			if started {
				buf.WriteByte(',')
			} else {
				w.Header().Set("Content-Type", "application/json")
				buf.WriteByte('[')
				started = true
			}
			buf.Write(b)
		}
		_, err := w.Write(buf.Bytes())
		return err
	})
	switch {
	case err != nil && !started:
		return fail("get host metrics", err)
	case err != nil:
		// Yanıt başladı, durum kodu değişemez: bağlantı kesilir ki istemci yarım diziyi tam sanmasın.
		if r.Context().Err() == nil {
			slog.ErrorContext(r.Context(), "get host metrics: aborted mid-response", "host_id", host.ID.String(), "err", err)
		}
		panic(http.ErrAbortHandler)
	case !started:
		writeJSON(w, http.StatusOK, []model.MetricPoint{})
	default:
		_, _ = io.WriteString(w, "]\n")
	}
	return nil
}

// maxMetricPoints, points'in üst sınırıdır: seyreltilmiş yanıt bellekte kurulur.
const maxMetricPoints = 5000

// reducedMetrics, aralığı en çok n noktaya indirir. Satırlar grup grup okunur; bellekte yalnızca sonuç durur.
func (d *Deps) reducedMetrics(ctx context.Context, hostID uuid.UUID, from, to time.Time, n int) ([]model.MetricPoint, error) {
	end := to
	if now := time.Now(); end.After(now) {
		end = now // ileri bir "to" dilimleri boş geleceğe yaymasın
	}
	reducer := downsample.New(end, n)
	err := d.metrics.EachBatchInRange(ctx, hostID, from, to, func(points []model.MetricPoint) error {
		for _, p := range points {
			if err := reducer.Add(p); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	points, err := reducer.Points()
	if points == nil {
		points = []model.MetricPoint{}
	}
	return points, err
}

// handleGetHostLatestMetric, host'ın en son ham metrik örneğini döndürür; panelin "Genel" sekmesindeki anlık kartlar
// yalnızca bunu gösterir ve tüm aralığı (GET /hosts/:id/metrics, varsayılan son 24 saat) indirmek zorunda kalmaz.
// Biçim, /metrics dizisinin bir elemanıyla aynıdır. Host henüz hiç rapor vermediyse 204.
func (d *Deps) handleGetHostLatestMetric(w http.ResponseWriter, r *http.Request) error {
	fail := failWith("metrikler alınamadı")
	host, err := d.viewableHost(r, "get host latest metric", fail)
	if err != nil {
		return err
	}

	point, err := d.metrics.Latest(r.Context(), host.ID)
	if errors.Is(err, store.ErrNotFound) {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	if err != nil {
		return fail("get host latest metric", err)
	}
	writeJSON(w, http.StatusOK, point)
	return nil
}

// handleGetHostDocker, her container'ın son raporlanan durumunu döndürür (bkz.
// docs/MIMARI.md bölüm 7: GET /hosts/:id/docker).
func (d *Deps) handleGetHostDocker(w http.ResponseWriter, r *http.Request) error {
	fail := failWith("Docker container'ları alınamadı")
	host, err := d.viewableHost(r, "get host docker", fail)
	if err != nil {
		return err
	}

	containers, err := d.metrics.LatestDockerContainers(r.Context(), host.ID)
	if err != nil {
		return fail("get host docker", err)
	}
	writeJSON(w, http.StatusOK, containers)
	return nil
}
