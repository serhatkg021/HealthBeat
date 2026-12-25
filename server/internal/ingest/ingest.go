// Package ingest, bir agent raporunun (push'ta istek gövdesi, pull'da poll yanıtı) server'a alınmasıdır: çözme ve
// doğrulama (Decode) ile kayıt ve değerlendirme (Service.Record). İki alım yolu da buradan geçer; böylece biri
// değişince öteki geride kalmaz (bkz. docs/MIMARI.md bölüm 6).
package ingest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"healthbeat-server/internal/alertengine"
	"healthbeat-server/internal/model"
	"healthbeat-server/internal/store"
)

// Alım yolları; log satırlarında source alanıdır.
const (
	SourcePush = "push"
	SourcePull = "pull"
)

// ErrMalformed, raporun JSON olarak çözülemediğini söyler; doğrulama hatalarından (değer aralığı vb.) ayrıdır.
var ErrMalformed = errors.New("malformed metrics report")

// Decode, raporu çözer ve doğrular. unknown, server'ın tanımadığı alan adlarıdır: hata değildir, agent'ın
// server'dan yeni olduğunu gösterir (bkz. docs/COMPATIBILITY.md). Çözme hatası ErrMalformed'ı sarar; doğrulama
// hatasının metni istemciye gösterilebilir.
func Decode(body []byte) (model.MetricsIngestRequest, []string, error) {
	payload, unknown, err := model.ParseMetricsIngest(body)
	if err != nil {
		return model.MetricsIngestRequest{}, nil, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	if err := payload.Validate(); err != nil {
		return model.MetricsIngestRequest{}, nil, err
	}
	return payload, unknown, nil
}

// Report, doğrulanmış bir agent raporudur.
type Report struct {
	HostID  uuid.UUID
	OrgID   uuid.UUID // alert motoru organizasyon/genel eşikleri bununla çözer
	Payload model.MetricsIngestRequest
	Agent   model.AgentInfo // sürüm bilgisi: push'ta istek, pull'da yanıt başlıklarından
	Source  string          // SourcePush ya da SourcePull
}

// Service, raporu kaydeder ve alert motorunu çalıştırır.
type Service struct {
	metrics *store.Metrics
	hosts   *store.Hosts
	engine  *alertengine.Engine
}

func New(metrics *store.Metrics, hosts *store.Hosts, engine *alertengine.Engine) *Service {
	return &Service{metrics: metrics, hosts: hosts, engine: engine}
}

// Record, raporu şu sırayla işler: metrik satırı (protokol 4 zaman serisiyle), container durumları, sunucunun çevrimiçi
// işaretlenmesi (donanım, agent sürümü ve anlık durumlarla), servis listesi, sonra alert motoru (offline alert'i
// kapatma, docker ve metrik değerlendirmesi).
//
// Yalnızca metrik satırı yazılamazsa hata döner ve başka bir şey yapılmaz; çağıran onu kendi biçiminde loglar/yanıtlar.
// Sonraki adımların hataları burada loglanır ve alımı durdurmaz: hatalı bir container raporu ya da çevrimiçi işareti
// CPU/RAM/disk'i kaybettirmemeli.
func (s *Service) Record(ctx context.Context, r Report) error {
	p := r.Payload
	if containers, disks := p.LimitLists(func() []string { return s.engine.WatchedMounts(ctx, r.HostID, r.OrgID) }); containers > 0 || disks > 0 {
		slog.WarnContext(ctx, "ingest: report lists are too long; the rest is ignored", "host_id", r.HostID.String(), "source", r.Source,
			"dropped_containers", containers, "dropped_disks", disks)
	}
	if err := s.metrics.Insert(ctx, r.HostID, p.CPUUsagePct, p.RAMUsagePct, p.Disk, p.Series()); err != nil {
		return err
	}
	logErr := func(msg string, err error) {
		slog.ErrorContext(ctx, msg, "host_id", r.HostID.String(), "source", r.Source, "err", err)
	}
	if err := s.metrics.ReplaceDockerContainers(ctx, r.HostID, p.DockerContainers); err != nil {
		logErr("ingest: store docker containers", err)
	}
	// Önceki anlık durum okunamazsa yeni durum yalnızca bu rapordan kurulur (OOM sayacının artışı bir rapor kaçar).
	prev, err := s.hosts.SystemState(ctx, r.HostID)
	if err != nil {
		logErr("ingest: read system state", err)
	}
	hw := p.Hardware()
	state := model.NextSystemState(prev, p, time.Now())
	if err := s.hosts.MarkOnline(ctx, r.HostID, hw, r.Agent, state); err != nil {
		logErr("ingest: mark host online", err)
	}
	if err := s.hosts.SaveServices(ctx, r.HostID, p.Services); err != nil {
		logErr("ingest: store services", err)
	}

	s.engine.EvaluateReport(ctx, r.HostID, r.OrgID, alertengine.Report{
		CPUPct: p.CPUUsagePct, RAMPct: p.RAMUsagePct, Disks: p.Disk, Containers: p.DockerContainers,
		State: state, OOMIncreased: oomIncreased(prev, state), HostInfo: hw.HostInfo, DiskIO: p.DiskIO,
	})
	return nil
}

// oomIncreased, OOM sayacının bu raporda arttığıdır: NextSystemState artışı gördüyse artış anını yeniler.
func oomIncreased(prev, next *model.SystemState) bool {
	if next == nil || next.OOMLastIncreaseAt == nil {
		return false
	}
	return prev == nil || prev.OOMLastIncreaseAt == nil || !next.OOMLastIncreaseAt.Equal(*prev.OOMLastIncreaseAt)
}
