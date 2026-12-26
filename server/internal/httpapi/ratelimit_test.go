package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"healthbeat-server/internal/clientip"
)

// Bu testler bilerek nil havuzlu bir Deps kullanır: vurdukları her yol herhangi bir veritabanı
// erişiminden önce reddedilir; kısılmış ya da hatalı biçimli bir isteğin yapması gereken tam olarak budur.

func newLimitedDeps() *Deps {
	return NewDeps(nil, nil, nil, RateLimits{AuthFailuresPerMinute: 60, IngestPerMinute: 60}, nil)
}

func do(h http.Handler, method, path, remoteAddr string, headers map[string]string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = remoteAddr
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestIngestAuthFailuresAreThrottledPerIP(t *testing.T) {
	h := newLimitedDeps().Router()

	// Hatalı bir X-Host-ID herhangi bir DB aramasından önce reddedilir; ilk authFailureBurst
	// deneme 401 alır ve her biri IP'den düşer.
	for i := 0; i < authFailureBurst; i++ {
		rec := do(h, "POST", "/api/v1/metrics", "203.0.113.7:4000", nil, "{}")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d, want 401", i+1, rec.Code)
		}
	}

	rec := do(h, "POST", "/api/v1/metrics", "203.0.113.7:4000", nil, "{}")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status after burst = %d, want 429", rec.Code)
	}
	if secs, err := strconv.Atoi(rec.Header().Get("Retry-After")); err != nil || secs < 1 {
		t.Fatalf("Retry-After = %q, want a positive integer", rec.Header().Get("Retry-After"))
	}

	// Farklı bir kaynak IP etkilenmez ve kaynak portu önemsizdir.
	if rec := do(h, "POST", "/api/v1/metrics", "198.51.100.9:4000", nil, "{}"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("other IP: status = %d, want 401", rec.Code)
	}
	if rec := do(h, "POST", "/api/v1/metrics", "203.0.113.7:9999", nil, "{}"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("same IP, new port: status = %d, want 429", rec.Code)
	}
}

func TestLoginThrottledOnceFailureBudgetSpent(t *testing.T) {
	d := newLimitedDeps()
	h := d.Router()

	for i := 0; i < authFailureBurst; i++ {
		d.loginFailures.Allow("203.0.113.7") // başarısız bir girişin bıraktığı gibi
	}

	rec := do(h, "POST", "/api/v1/auth/login", "203.0.113.7:1234", nil, `{"email":"a@b.c","password":"x"}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("login status = %d, want 429", rec.Code)
	}
	rec = do(h, "POST", "/api/v1/auth/refresh", "203.0.113.7:1234", nil, `{"refresh_token":"x"}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("refresh status = %d, want 429 (shares the login failure budget)", rec.Code)
	}

	// Kısılmamış bir IP'de doğrulama hataları yine çalışır ve DB'ye dokunmaz.
	rec = do(h, "POST", "/api/v1/auth/login", "198.51.100.9:1234", nil, `{}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty login body status = %d, want 400", rec.Code)
	}
}

func TestLoginAndIngestFailureBudgetsAreSeparate(t *testing.T) {
	d := newLimitedDeps()
	h := d.Router()

	for i := 0; i < authFailureBurst; i++ {
		d.ingestFailures.Allow("203.0.113.7")
	}

	// Aynı NAT'ın arkasındaki kötü davranan bir push host, panel kullanıcılarının giriş yapmasını
	// engellememeli.
	rec := do(h, "POST", "/api/v1/auth/login", "203.0.113.7:1234", nil, `{}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("login status = %d, want 400 (not throttled)", rec.Code)
	}
}

// Varsayılan compose kurulumunda panel /api/'yi server'a proxy'ler: TCP eşi her kullanıcı için panel container'ıdır.
// Güvenilir proxy tanımlıyken başarısız girişler X-Forwarded-For'daki istemci başına sayılmalı; aksi halde tek bir
// kişinin hatalı girişleri herkesi kilitlerdi.
func TestLoginFailuresAreCountedPerClientBehindTrustedProxy(t *testing.T) {
	d := newLimitedDeps()
	proxies, err := clientip.ParseProxies("172.18.0.5")
	if err != nil {
		t.Fatal(err)
	}
	d.SetClientIPResolver(clientip.New(proxies))
	h := d.Router()
	const panel = "172.18.0.5:40000"

	for i := 0; i < authFailureBurst; i++ {
		d.loginFailures.Allow("85.1.1.1") // Ali'nin hatalı girişleri
	}
	rec := do(h, "POST", "/api/v1/auth/login", panel, map[string]string{"X-Forwarded-For": "85.1.1.1"}, `{"email":"a@b.c","password":"x"}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("throttled client via proxy: status = %d, want 429", rec.Code)
	}
	rec = do(h, "POST", "/api/v1/auth/login", panel, map[string]string{"X-Forwarded-For": "91.2.2.2"}, `{}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("other client via the same proxy: status = %d, want 400 (not throttled)", rec.Code)
	}

	// Server'a doğrudan bağlanan biri sahte X-Forwarded-For ile kendi bütçesinden kaçamaz.
	for i := 0; i < authFailureBurst; i++ {
		d.loginFailures.Allow("66.6.6.6")
	}
	rec = do(h, "POST", "/api/v1/auth/login", "66.6.6.6:5000", map[string]string{"X-Forwarded-For": "1.2.3.4"}, `{}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("direct peer with spoofed header: status = %d, want 429", rec.Code)
	}
}

func TestForwardedForIgnoredWithoutTrustedProxies(t *testing.T) {
	d := newLimitedDeps()
	h := d.Router()
	for i := 0; i < authFailureBurst; i++ {
		d.loginFailures.Allow("172.18.0.5")
	}
	rec := do(h, "POST", "/api/v1/auth/login", "172.18.0.5:40000", map[string]string{"X-Forwarded-For": "91.2.2.2"}, `{}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429: without TRUSTED_PROXIES the TCP peer is the client", rec.Code)
	}
}

func TestOversizedBodyRejected(t *testing.T) {
	h := newLimitedDeps().Router()

	big := `{"email":"` + strings.Repeat("a", maxBodyBytes) + `","password":"x"}`
	rec := do(h, "POST", "/api/v1/auth/login", "198.51.100.9:1234", nil, big)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for a body over %d bytes", rec.Code, maxBodyBytes)
	}
}

// Hız sınırı panelden kapatılınca (0) kısılmış IP hemen serbest kalır; yeniden açılınca sınır yeniden uygulanır.
func TestSetRateLimitsAppliesAtRuntime(t *testing.T) {
	d := newLimitedDeps()
	h := d.Router()
	for range authFailureBurst {
		do(h, "POST", "/api/v1/metrics", "203.0.113.7:4000", nil, "{}")
	}
	if rec := do(h, "POST", "/api/v1/metrics", "203.0.113.7:4000", nil, "{}"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status after burst = %d, want 429", rec.Code)
	}

	d.SetRateLimits(RateLimits{AuthFailuresPerMinute: 0, IngestPerMinute: 60})
	if rec := do(h, "POST", "/api/v1/metrics", "203.0.113.7:4000", nil, "{}"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status with the limit disabled = %d, want 401", rec.Code)
	}

	d.SetRateLimits(RateLimits{AuthFailuresPerMinute: 60, IngestPerMinute: 60})
	for range authFailureBurst {
		do(h, "POST", "/api/v1/metrics", "203.0.113.7:4000", nil, "{}")
	}
	if rec := do(h, "POST", "/api/v1/metrics", "203.0.113.7:4000", nil, "{}"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status after re-enabling and another burst = %d, want 429", rec.Code)
	}
}

// limitKey: IPv4'te adres, IPv6'da /64 ağı (IPv4 eşlemeli adres IPv4 sayılır).
func TestLimitKeyGroupsIPv6ByNetwork(t *testing.T) {
	for remote, want := range map[string]string{
		"203.0.113.7:4000":            "203.0.113.7",
		"[::ffff:203.0.113.7]:4000":   "203.0.113.7",
		"[2001:db8:1:2::1]:4000":      "2001:db8:1:2::/64",
		"[2001:db8:1:2:a:b:c:d]:4000": "2001:db8:1:2::/64",
		"[2001:db8:1:3::1]:4000":      "2001:db8:1:3::/64",
		"[fe80::1%eth0]:4000":         "fe80::/64",
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		if got := limitKey(r); got != want {
			t.Errorf("limitKey(%s) = %q, want %q", remote, got, want)
		}
	}
}

func TestIngestFailuresAreCountedPerIPv6Network(t *testing.T) {
	h := newLimitedDeps().Router()
	for i := range authFailureBurst {
		addr := "[2001:db8::" + strconv.Itoa(i+1) + "]:4000"
		if rec := do(h, "POST", "/api/v1/metrics", addr, nil, "{}"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d, want 401", i+1, rec.Code)
		}
	}
	if rec := do(h, "POST", "/api/v1/metrics", "[2001:db8::ffff]:4000", nil, "{}"); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("new address in the same /64: status = %d, want 429", rec.Code)
	}
}

func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	h := newLimitedDeps().Router()
	for _, path := range []string{"/healthz", "/api/v1/me", "/no-such-path"} { // 200, 401, 404
		rec := do(h, "GET", path, "203.0.113.7:4000", nil, "")
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Strict-Transport-Security") == "" {
			t.Errorf("%s (%d): headers = %v", path, rec.Code, rec.Header())
		}
	}
}
