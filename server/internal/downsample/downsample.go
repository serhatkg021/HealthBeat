// Package downsample, uzun bir aralığın metrik satırlarını grafikte çizilebilecek sayıya indirir. Aralık eşit zaman
// dilimlerine bölünür ve her dilimden, alan alan, en düşük ve en yüksek değer alınır: ortalama almak kısa bir tepe
// noktasını (ör. bir alert'i tetikleyen okuma) gizlerdi.
package downsample

import (
	"encoding/json"
	"time"

	"healthbeat-server/internal/model"
)

// Reducer, zaman sırasıyla eklenen satırları en çok max noktaya indirir. Satır sayısı max'ı aşmıyorsa satırlar olduğu
// gibi döner. Bellekte en çok max nokta ve tek bir açık dilim durur.
type Reducer struct {
	max      int
	end      time.Time
	raw      []model.MetricPoint // max aşılana kadar
	reducing bool
	start    time.Time
	width    time.Duration
	current  int // açık dilimin sırası
	bucket   *bucket
	out      []model.MetricPoint
}

// New, end'de biten aralık için bir Reducer döndürür; max en az 2'dir (dilim başına iki nokta).
func New(end time.Time, max int) *Reducer {
	return &Reducer{max: max, end: end}
}

// Add bir satır ekler. Satırlar artan zaman sırasıyla gelmelidir.
func (r *Reducer) Add(p model.MetricPoint) error {
	if !r.reducing {
		if len(r.raw) < r.max {
			r.raw = append(r.raw, p)
			return nil
		}
		// Dilimler istenen aralığın değil verinin başından başlar: istek veriden çok önce başlıyorsa bütün satırlar
		// birkaç dilime sıkışmasın.
		r.reducing = true
		r.start = r.raw[0].Timestamp
		r.width = r.end.Sub(r.start)/time.Duration(r.max/2) + 1
		raw := r.raw
		r.raw = nil
		for _, q := range raw {
			if err := r.fold(q); err != nil {
				return err
			}
		}
	}
	return r.fold(p)
}

func (r *Reducer) fold(p model.MetricPoint) error {
	// Aralığın sonundan yeni satırlar (olmaması gerekir) son dilime girer; nokta sınırı aşılmaz.
	i := min(max(int(p.Timestamp.Sub(r.start)/max(r.width, 1)), 0), r.max/2-1)
	if r.bucket != nil && i != r.current {
		if err := r.flush(); err != nil {
			return err
		}
	}
	if r.bucket == nil {
		r.bucket, r.current = &bucket{}, i
	}
	return r.bucket.add(p)
}

func (r *Reducer) flush() error {
	points, err := r.bucket.points()
	r.out = append(r.out, points...)
	r.bucket = nil
	return err
}

// Points sonucu döndürür; sonrasında Add çağrılmaz.
func (r *Reducer) Points() ([]model.MetricPoint, error) {
	if !r.reducing {
		return r.raw, nil
	}
	if r.bucket != nil {
		if err := r.flush(); err != nil {
			return nil, err
		}
	}
	return r.out, nil
}

// extent, bir alanın dilimdeki en düşük ve en yüksek değeridir. Hangisinin önce görüldüğü de tutulur: dilimin ilk
// noktası önce görüleni taşır, böylece çizginin yönü (yükseliş, düşüş) korunur.
type extent struct {
	lo, hi     float64
	loAt, hiAt int
	seen       bool
}

func (e *extent) add(v float64, at int) {
	if !e.seen || v < e.lo {
		e.lo, e.loAt = v, at
	}
	if !e.seen || v > e.hi {
		e.hi, e.hiAt = v, at
	}
	e.seen = true
}

func (e *extent) value(first bool) float64 {
	if first == (e.loAt <= e.hiAt) {
		return e.lo
	}
	return e.hi
}

// addOpt, bilinmeyen (nil) değeri atlar; opt, dilimde hiç görülmeyen alan için nil döner.
func addOpt[T int | int64 | float64](e *extent, v *T, at int) {
	if v != nil {
		e.add(float64(*v), at)
	}
}

func opt[T int | int64 | float64](e *extent, first bool) *T {
	if !e.seen {
		return nil
	}
	v := T(e.value(first))
	return &v
}

// mountExtent, bir mount'un en az ve en çok dolu olduğu kayıtlardır; toplam, boş alan ve inode aynı kayıttan gelir.
type mountExtent struct {
	lo, hi     model.DiskUsage
	loAt, hiAt int
}

type diskExtent struct {
	name                                                                 string
	readIOPS, writeIOPS, readBps, writeBps, utilPct, awaitMs, queueDepth extent
}

type netExtent struct {
	rx, tx extent
	// total'ın hata ve düşen paket sayaçları dilimin toplamıdır (her satırdaki değer kendi aralığının farkıdır).
	total model.NetIO
}

type stallExtent struct{ some10, some60, full10, full60 extent }

func (s *stallExtent) add(p *model.PressureStall, at int) {
	if p == nil {
		return
	}
	s.some10.add(p.Some10, at)
	s.some60.add(p.Some60, at)
	addOpt(&s.full10, p.Full10, at)
	addOpt(&s.full60, p.Full60, at)
}

func (s *stallExtent) value(first bool) *model.PressureStall {
	if !s.some10.seen {
		return nil
	}
	return &model.PressureStall{
		Some10: s.some10.value(first), Some60: s.some60.value(first),
		Full10: opt[float64](&s.full10, first), Full60: opt[float64](&s.full60, first),
	}
}

type systemExtent struct {
	ioWait, steal, blocked             extent
	available, cached, swapIn, swapOut extent
	cpu, memory, io                    stallExtent
	retrans, established, timeWait     extent
}

func (s *systemExtent) add(v model.SystemSample, at int) {
	if c := v.CPUDetail; c != nil {
		addOpt(&s.ioWait, c.IOWaitPct, at)
		addOpt(&s.steal, c.StealPct, at)
		addOpt(&s.blocked, c.ProcsBlocked, at)
	}
	if m := v.MemoryDetail; m != nil {
		addOpt(&s.available, m.AvailableMB, at)
		addOpt(&s.cached, m.CachedMB, at)
		addOpt(&s.swapIn, m.SwapInPerS, at)
		addOpt(&s.swapOut, m.SwapOutPerS, at)
	}
	if p := v.Pressure; p != nil {
		s.cpu.add(p.CPU, at)
		s.memory.add(p.Memory, at)
		s.io.add(p.IO, at)
	}
	if t := v.TCP; t != nil {
		addOpt(&s.retrans, t.RetransPct, at)
		addOpt(&s.established, t.Established, at)
		addOpt(&s.timeWait, t.TimeWait, at)
	}
}

func (s *systemExtent) value(first bool) model.SystemSample {
	var out model.SystemSample
	if c := (model.CPUDetail{
		IOWaitPct: opt[float64](&s.ioWait, first), StealPct: opt[float64](&s.steal, first), ProcsBlocked: opt[int](&s.blocked, first),
	}); c != (model.CPUDetail{}) {
		out.CPUDetail = &c
	}
	if m := (model.MemoryDetail{
		AvailableMB: opt[int64](&s.available, first), CachedMB: opt[int64](&s.cached, first),
		SwapInPerS: opt[float64](&s.swapIn, first), SwapOutPerS: opt[float64](&s.swapOut, first),
	}); m != (model.MemoryDetail{}) {
		out.MemoryDetail = &m
	}
	if p := (model.Pressure{CPU: s.cpu.value(first), Memory: s.memory.value(first), IO: s.io.value(first)}); p != (model.Pressure{}) {
		out.Pressure = &p
	}
	if t := (model.TCP{
		RetransPct: opt[float64](&s.retrans, first), Established: opt[int](&s.established, first), TimeWait: opt[int](&s.timeWait, first),
	}); t != (model.TCP{}) {
		out.TCP = &t
	}
	return out
}

// bucket bir zaman dilimidir. Diskler, mount'lar ve arayüzler ilk görüldükleri sırayla tutulur.
type bucket struct {
	n           int
	first, last time.Time
	cpu, ram    extent
	mounts      []mountExtent
	disks       []diskExtent
	nets        []netExtent
	system      systemExtent
}

func (b *bucket) add(p model.MetricPoint) error {
	at := b.n
	if at == 0 {
		b.first = p.Timestamp
	}
	b.last = p.Timestamp
	b.n++
	b.cpu.add(p.CPUUsagePct, at)
	b.ram.add(p.RAMUsagePct, at)
	for _, d := range p.Disk {
		b.addMount(d, at)
	}

	var system model.SystemSample
	var disks []model.DiskIO
	var nets []model.NetIO
	if err := decode(p.System, &system); err != nil {
		return err
	}
	if err := decode(p.DiskIO, &disks); err != nil {
		return err
	}
	if err := decode(p.NetIO, &nets); err != nil {
		return err
	}
	b.system.add(system, at)
	for _, d := range disks {
		b.addDisk(d, at)
	}
	for _, n := range nets {
		b.addNet(n, at)
	}
	return nil
}

func (b *bucket) addMount(d model.DiskUsage, at int) {
	for i := range b.mounts {
		m := &b.mounts[i]
		if m.lo.Mount != d.Mount {
			continue
		}
		if d.UsedPct < m.lo.UsedPct {
			m.lo, m.loAt = d, at
		}
		if d.UsedPct > m.hi.UsedPct {
			m.hi, m.hiAt = d, at
		}
		return
	}
	b.mounts = append(b.mounts, mountExtent{lo: d, hi: d, loAt: at, hiAt: at})
}

func (b *bucket) addDisk(d model.DiskIO, at int) {
	i := 0
	for i < len(b.disks) && b.disks[i].name != d.Name {
		i++
	}
	if i == len(b.disks) {
		b.disks = append(b.disks, diskExtent{name: d.Name})
	}
	e := &b.disks[i]
	e.readIOPS.add(d.ReadIOPS, at)
	e.writeIOPS.add(d.WriteIOPS, at)
	e.readBps.add(d.ReadBps, at)
	e.writeBps.add(d.WriteBps, at)
	e.utilPct.add(d.UtilPct, at)
	e.awaitMs.add(d.AwaitMs, at)
	e.queueDepth.add(d.QueueDepth, at)
}

func (b *bucket) addNet(n model.NetIO, at int) {
	i := 0
	for i < len(b.nets) && b.nets[i].total.Interface != n.Interface {
		i++
	}
	if i == len(b.nets) {
		b.nets = append(b.nets, netExtent{total: model.NetIO{Interface: n.Interface}})
	}
	e := &b.nets[i]
	e.rx.add(n.RxBps, at)
	e.tx.add(n.TxBps, at)
	e.total.RxErrors += n.RxErrors
	e.total.TxErrors += n.TxErrors
	e.total.RxDrops += n.RxDrops
	e.total.TxDrops += n.TxDrops
}

// points, dilimin ilk ve son satırının zamanında iki nokta döndürür (tek satırlık dilimde bir).
func (b *bucket) points() ([]model.MetricPoint, error) {
	first, err := b.point(true)
	if err != nil || b.n == 1 {
		return []model.MetricPoint{first}, err
	}
	second, err := b.point(false)
	return []model.MetricPoint{first, second}, err
}

func (b *bucket) point(first bool) (model.MetricPoint, error) {
	p := model.MetricPoint{Timestamp: b.last, CPUUsagePct: b.cpu.value(first), RAMUsagePct: b.ram.value(first), Disk: make([]model.DiskUsage, 0, len(b.mounts))}
	if first {
		p.Timestamp = b.first
	}
	for _, m := range b.mounts {
		if first == (m.loAt <= m.hiAt) {
			p.Disk = append(p.Disk, m.lo)
		} else {
			p.Disk = append(p.Disk, m.hi)
		}
	}
	var err error
	if s := b.system.value(first); s != (model.SystemSample{}) {
		if p.System, err = json.Marshal(s); err != nil {
			return p, err
		}
	}
	if len(b.disks) > 0 {
		disks := make([]model.DiskIO, len(b.disks))
		for i := range b.disks {
			e := &b.disks[i]
			disks[i] = model.DiskIO{
				Name: e.name, ReadIOPS: e.readIOPS.value(first), WriteIOPS: e.writeIOPS.value(first),
				ReadBps: e.readBps.value(first), WriteBps: e.writeBps.value(first), UtilPct: e.utilPct.value(first),
				AwaitMs: e.awaitMs.value(first), QueueDepth: e.queueDepth.value(first),
			}
		}
		if p.DiskIO, err = json.Marshal(disks); err != nil {
			return p, err
		}
	}
	if len(b.nets) > 0 {
		nets := make([]model.NetIO, len(b.nets))
		for i := range b.nets {
			e := &b.nets[i]
			// Sayaçların toplamı yalnızca ilk noktadadır: panel satırları topladığında iki kez sayılmasın.
			nets[i] = model.NetIO{Interface: e.total.Interface}
			if first {
				nets[i] = e.total
			}
			nets[i].RxBps, nets[i].TxBps = e.rx.value(first), e.tx.value(first)
		}
		if p.NetIO, err = json.Marshal(nets); err != nil {
			return p, err
		}
	}
	return p, nil
}

// decode, NULL sütunu (eski agent) atlar.
func decode(raw json.RawMessage, into any) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, into)
}
