package downsample

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"healthbeat-server/internal/model"
)

var base = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func reduce(t *testing.T, end time.Time, max int, in []model.MetricPoint) []model.MetricPoint {
	t.Helper()
	r := New(end, max)
	for _, p := range in {
		if err := r.Add(p); err != nil {
			t.Fatal(err)
		}
	}
	out, err := r.Points()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func rows(n int, step time.Duration, fill func(i int, p *model.MetricPoint)) []model.MetricPoint {
	out := make([]model.MetricPoint, n)
	for i := range out {
		out[i] = model.MetricPoint{Timestamp: base.Add(time.Duration(i) * step), CPUUsagePct: 10, RAMUsagePct: 40, Disk: []model.DiskUsage{}}
		if fill != nil {
			fill(i, &out[i])
		}
	}
	return out
}

func raw(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func ptr[T any](v T) *T { return &v }

func TestRowsWithinTheLimitAreUntouched(t *testing.T) {
	in := rows(100, time.Minute, func(i int, p *model.MetricPoint) { p.NetIO = json.RawMessage(`[{"future_field": 1}]`) })
	if out := reduce(t, base.Add(100*time.Minute), 100, in); !reflect.DeepEqual(out, in) {
		t.Fatalf("%d points changed, want the 100 raw rows as they are", len(out))
	}
	if out := reduce(t, base, 100, nil); len(out) != 0 {
		t.Fatalf("empty input = %d points", len(out))
	}
}

// Tek bir raporluk tepe ve dip, 30 günlük aralıkta da görünür; nokta sayısı sınırı aşmaz, zaman hep artar.
func TestSpikesSurviveAMonth(t *testing.T) {
	const n = 86400
	in := rows(n, 30*time.Second, func(i int, p *model.MetricPoint) {
		switch i {
		case 50_001:
			p.CPUUsagePct = 97.5
		case 70_003:
			p.RAMUsagePct = 3
		}
	})
	out := reduce(t, base.Add(n*30*time.Second), 1200, in)
	if len(out) > 1200 || len(out) < 1100 {
		t.Fatalf("%d points, want close to and at most 1200", len(out))
	}
	maxCPU, minRAM := 0.0, 100.0
	for i, p := range out {
		maxCPU, minRAM = max(maxCPU, p.CPUUsagePct), min(minRAM, p.RAMUsagePct)
		if i > 0 && !p.Timestamp.After(out[i-1].Timestamp) {
			t.Fatalf("point %d is not after the previous one", i)
		}
	}
	if maxCPU != 97.5 || minRAM != 3 {
		t.Fatalf("max cpu = %v, min ram = %v; want 97.5 and 3", maxCPU, minRAM)
	}
	if !out[0].Timestamp.Equal(in[0].Timestamp) || !out[len(out)-1].Timestamp.Equal(in[n-1].Timestamp) {
		t.Fatal("the first and last rows' times are not kept")
	}
}

// Dilimin ilk noktası önce görülen uç değerdir: yükselen alan yükselir, düşen alan düşer.
func TestDirectionIsKeptPerField(t *testing.T) {
	in := rows(10, time.Minute, func(i int, p *model.MetricPoint) {
		p.CPUUsagePct, p.RAMUsagePct = float64(i), float64(90-i)
		p.Disk = []model.DiskUsage{{Mount: "/", UsedPct: float64(50 - i), Free: int64(i)}}
	})
	out := reduce(t, base.Add(9*time.Minute), 2, in)
	if len(out) != 2 {
		t.Fatalf("%d points, want 2", len(out))
	}
	a, b := out[0], out[1]
	if a.CPUUsagePct != 0 || b.CPUUsagePct != 9 || a.RAMUsagePct != 90 || b.RAMUsagePct != 81 {
		t.Fatalf("cpu %v→%v, ram %v→%v; want 0→9 and 90→81", a.CPUUsagePct, b.CPUUsagePct, a.RAMUsagePct, b.RAMUsagePct)
	}
	// Mount'un diğer alanları aynı kayıttan gelir.
	if a.Disk[0].UsedPct != 50 || a.Disk[0].Free != 0 || b.Disk[0].UsedPct != 41 || b.Disk[0].Free != 9 {
		t.Fatalf("disk = %+v → %+v", a.Disk[0], b.Disk[0])
	}
}

func TestProtocol4SeriesAreReducedPerField(t *testing.T) {
	in := rows(6, time.Minute, func(i int, p *model.MetricPoint) {
		if i == 0 {
			return // eski agent'ın satırı: seri yok
		}
		v := float64(i)
		p.System = raw(t, model.SystemSample{
			CPUDetail:    &model.CPUDetail{IOWaitPct: ptr(v)},
			MemoryDetail: &model.MemoryDetail{AvailableMB: ptr(int64(1000 - i)), SwapOutPerS: ptr(v)},
			Pressure:     &model.Pressure{IO: &model.PressureStall{Some60: v, Full60: ptr(v / 2)}},
			TCP:          &model.TCP{Established: ptr(i)},
		})
		disks := []model.DiskIO{{Name: "sda", AwaitMs: v, ReadBps: 100 - v}}
		if i == 3 {
			disks = append(disks, model.DiskIO{Name: "sdb", AwaitMs: 7})
		}
		p.DiskIO = raw(t, disks)
		p.NetIO = raw(t, []model.NetIO{{Interface: "eth0", RxBps: v, TxBps: 10 - v, RxErrors: 2, TxDrops: 1}})
	})
	out := reduce(t, base.Add(5*time.Minute), 2, in)
	if len(out) != 2 {
		t.Fatalf("%d points, want 2", len(out))
	}

	var sys [2]model.SystemSample
	var disks [2][]model.DiskIO
	var nets [2][]model.NetIO
	for i := range out {
		for _, d := range []struct {
			raw  json.RawMessage
			into any
		}{{out[i].System, &sys[i]}, {out[i].DiskIO, &disks[i]}, {out[i].NetIO, &nets[i]}} {
			if err := json.Unmarshal(d.raw, d.into); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := [2]model.SystemSample{}
	for i, v := range []int{1, 5} {
		f := float64(v)
		want[i] = model.SystemSample{
			CPUDetail:    &model.CPUDetail{IOWaitPct: ptr(f)}, // steal bildirilmedi: 0 değil, yok
			MemoryDetail: &model.MemoryDetail{AvailableMB: ptr(int64(1000 - v)), SwapOutPerS: ptr(f)},
			Pressure:     &model.Pressure{IO: &model.PressureStall{Some60: f, Full60: ptr(f / 2)}},
			TCP:          &model.TCP{Established: ptr(v)},
		}
	}
	if !reflect.DeepEqual(sys, want) {
		t.Fatalf("system = %s / %s", out[0].System, out[1].System)
	}
	if len(disks[0]) != 2 || disks[0][0].AwaitMs != 1 || disks[1][0].AwaitMs != 5 || disks[0][0].ReadBps != 99 || disks[1][1].AwaitMs != 7 {
		t.Fatalf("disk_io = %s / %s", out[0].DiskIO, out[1].DiskIO)
	}
	if nets[0][0].RxBps != 1 || nets[1][0].RxBps != 5 || nets[0][0].TxBps != 9 || nets[1][0].TxBps != 5 {
		t.Fatalf("net_io = %s / %s", out[0].NetIO, out[1].NetIO)
	}
	// Sayaçlar toplanır ve iki noktaya bir kez yazılır.
	if nets[0][0].RxErrors != 10 || nets[0][0].TxDrops != 5 || nets[1][0].RxErrors != 0 || nets[1][0].TxDrops != 0 {
		t.Fatalf("net counters = %s / %s, want the sums once", out[0].NetIO, out[1].NetIO)
	}
}

// Kesinti: verisi olmayan dilimler nokta üretmez. Aralığın sonundan yeni satır da sınırı aşırtmaz.
func TestGapsAndLateRows(t *testing.T) {
	in := rows(200, time.Minute, func(i int, p *model.MetricPoint) {
		if i >= 100 {
			p.Timestamp = p.Timestamp.Add(10 * time.Hour)
		}
	})
	out := reduce(t, base.Add(5*time.Hour), 20, in)
	if len(out) > 20 {
		t.Fatalf("%d points, want at most 20", len(out))
	}
	for _, p := range out {
		if p.Timestamp.After(base.Add(100*time.Minute)) && p.Timestamp.Before(base.Add(10*time.Hour)) {
			t.Fatalf("a point at %v, inside the gap", p.Timestamp)
		}
	}
}

func TestBrokenSeriesIsAnError(t *testing.T) {
	r := New(base.Add(time.Hour), 2)
	in := rows(3, time.Minute, func(i int, p *model.MetricPoint) { p.NetIO = json.RawMessage(`{}`) })
	var err error
	for _, p := range in {
		if err = r.Add(p); err != nil {
			break
		}
	}
	if err == nil {
		t.Fatal("no error for a series that cannot be decoded")
	}
}
