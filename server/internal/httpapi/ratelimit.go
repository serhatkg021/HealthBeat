package httpapi

import (
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"healthbeat-server/internal/ratelimit"
)

// remoteIP, hız sınırlarının ve denetim kaydının kullandığı istemci IP'sidir. Router'daki resolveClientIP onu istek
// başına bir kez belirler: TCP eşi, ya da eş TRUSTED_PROXIES'teki bir reverse proxy ise X-Forwarded-For'daki istemci
// (bkz. internal/clientip — başlığa başka hiç kimseden güvenilmez, yoksa herkes sınırlayıcıyı atlatırdı). Router
// dışından çağrılırsa (context'te yoksa) TCP eşine düşer.
func remoteIP(r *http.Request) string {
	if ip, ok := clientIPFromContext(r.Context()); ok {
		return ip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// limitKey, IP başına sayılan sınırların anahtarıdır. IPv4'te adresin kendisi; IPv6'da /64 ağıdır, çünkü tek bir
// bağlantı genellikle /64'ün tamamını kullanır ve her istekte yeni bir adresle gelebilirdi. Denetim kaydı ve loglar tam
// adresi (remoteIP) yazmaya devam eder.
func limitKey(r *http.Request) string {
	ip := remoteIP(r)
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	addr = addr.Unmap().WithZone("")
	if addr.Is4() {
		return addr.String()
	}
	return netip.PrefixFrom(addr, 64).Masked().String()
}

// attempt, yalnızca başarısızlığı sayan bir sınırdan önceden alınmış haktır. Hak iş başlamadan alınır: önce denetleyip
// sonra düşmek, aynı anda gelen isteklerin aynı hakkı kullanmasına izin verirdi.
type attempt struct {
	limiter *ratelimit.Limiter
	key     string
	failed  bool
}

// beginAttempt, l'den key için bir hak alır; hak yoksa 429 yazar ve false döner. Dönen attempt'in done'ı mutlaka
// (defer ile) çağrılmalıdır.
func beginAttempt(w http.ResponseWriter, l *ratelimit.Limiter, key string) (*attempt, bool) {
	if ok, retry := l.Allow(key); !ok {
		writeTooManyRequests(w, retry)
		return nil, false
	}
	return &attempt{limiter: l, key: key}, true
}

// fail, denemeyi başarısız sayar: alınan hak geri verilmez.
func (a *attempt) fail() { a.failed = true }

// done, başarısız sayılmamış denemenin hakkını geri verir.
func (a *attempt) done() {
	if !a.failed {
		a.limiter.Refund(a.key)
	}
}

func writeTooManyRequests(w http.ResponseWriter, retryAfter time.Duration) {
	secs := int(math.Ceil(retryAfter.Seconds()))
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	writeError(w, http.StatusTooManyRequests, "çok fazla istek")
}
