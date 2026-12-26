package httpapi_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"healthbeat-server/internal/httpapi"
	"healthbeat-server/internal/testdb"
)

// loginFrom, verilen adresten bir giriş denemesi yapar ve durum kodunu döndürür.
func (a *api) loginFrom(addr, email, pass string) int {
	a.t.Helper()
	req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(fmt.Sprintf(`{"email":%q,"password":%q}`, email, pass)))
	req.RemoteAddr = addr
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, req)
	return rec.Code
}

// Aynı anda gelen denemeler aynı hakkı paylaşamaz: sınır, sırayla denendiğindeki kadardır.
func TestParallelLoginsCannotOutrunTheLimit(t *testing.T) {
	a := newAPIWithLimits(t, httpapi.RateLimits{AuthFailuresPerMinute: 1, IngestPerMinute: 6000})
	testdb.User(t, a.pool, "u@x.test", "operator", password)

	const attempts, burst = 60, 10
	codes := make([]int, attempts)
	var wg sync.WaitGroup
	for i := range attempts {
		wg.Go(func() { codes[i] = a.loginFrom("203.0.113.7:4000", "u@x.test", "wrong-password-123") })
	}
	wg.Wait()

	tried := 0
	for _, c := range codes {
		switch c {
		case http.StatusUnauthorized:
			tried++
		case http.StatusTooManyRequests:
		default:
			t.Fatalf("unexpected status %d", c)
		}
	}
	if tried > burst+1 { // +1: test sürerken dolan hak
		t.Fatalf("%d passwords were checked in parallel, want at most %d", tried, burst)
	}
}

// Başarılı girişler bütçeyi harcamaz.
func TestSuccessfulLoginsDoNotSpendTheBudget(t *testing.T) {
	a := newAPIWithLimits(t, httpapi.RateLimits{AuthFailuresPerMinute: 1, IngestPerMinute: 6000})
	testdb.User(t, a.pool, "u@x.test", "operator", password)
	for i := range 15 {
		if code := a.loginFrom("203.0.113.7:4000", "u@x.test", password); code != http.StatusOK {
			t.Fatalf("login %d = %d, want 200", i+1, code)
		}
	}
}

// Denemeler çok sayıda IP'ye dağıtılsa da hesap başına sınır uygulanır; kayıtlı olmayan e-posta aynı yanıtları alır.
// Hesaba daha önce girilmiş bir ağ etkilenmez: saldırgan sahibini dışarıda bırakamaz.
func TestAccountLimitAcrossAddresses(t *testing.T) {
	a := newAPIWithLimits(t, httpapi.RateLimits{AuthFailuresPerMinute: 60, IngestPerMinute: 6000})
	testdb.User(t, a.pool, "u@x.test", "operator", password)
	const home = "198.51.100.9:4000"
	if code := a.loginFrom(home, "u@x.test", password); code != http.StatusOK {
		t.Fatalf("first login = %d", code)
	}

	// throttle, her denemesi yeni bir adresten gelen hatalı girişleri 429 gelene kadar sürdürür. Hak 30 saniyede bir dolduğu
	// için yavaş bir makinede 30'dan birkaç fazla deneme geçebilir; üst sınır geçen süreden hesaplanır.
	throttle := func(email string) {
		t.Helper()
		start := time.Now()
		for tried := 0; ; tried++ {
			code := a.loginFrom(fmt.Sprintf("203.0.113.%d:4000", tried+1), email, "wrong-password-123")
			if code == http.StatusTooManyRequests && tried >= 30 {
				return
			}
			if code != http.StatusUnauthorized {
				t.Fatalf("%s: attempt %d = %d, want 401", email, tried+1, code)
			}
			if most := 30 + int(time.Since(start)/(30*time.Second)); tried+1 > most {
				t.Fatalf("%s: %d attempts were let through, want at most %d", email, tried+1, most)
			}
		}
	}

	throttle("u@x.test")
	if code := a.loginFrom("203.0.113.201:4000", "u@x.test", password); code != http.StatusTooManyRequests {
		t.Fatalf("right password from an unknown address = %d, want 429 while the account is throttled", code)
	}
	if code := a.loginFrom(home, "u@x.test", password); code != http.StatusOK {
		t.Fatalf("login from the user's known address = %d, want 200", code)
	}
	throttle("nobody@x.test")
}

// Rol ve hesabın varlığı her istekte veritabanından okunur.
func TestDemotedOrDeletedUserLosesAccessImmediately(t *testing.T) {
	a := newAPI(t)
	root, _ := a.login("root@x.test", "super_admin")
	other, otherID := a.login("other@x.test", "super_admin")
	a.expect(200, "GET", "/api/v1/users", other, nil, nil)

	a.expect(200, "PUT", "/api/v1/users/"+otherID.String(), root, map[string]any{"role": "operator"}, nil)
	a.expect(403, "GET", "/api/v1/users", other, nil, nil)
	a.expect(403, "POST", "/api/v1/users", other, map[string]any{"email": "new@x.test", "password": "some-password-123", "role": "super_admin"}, nil)
	a.expect(200, "GET", "/api/v1/me", other, nil, nil)

	a.expect(204, "DELETE", "/api/v1/users/"+otherID.String(), root, nil, nil)
	a.expect(401, "GET", "/api/v1/me", other, nil, nil)
}

// Şifre ya da e-posta değişince önceden istenmiş sıfırlama bağlantısı çalışmaz.
func TestPendingResetLinkDiesWithTheCredentialChange(t *testing.T) {
	for name, change := range map[string]func(a *api, root, user, userID string){
		"own password": func(a *api, _, user, _ string) {
			a.expect(200, "POST", "/api/v1/me/password", user, map[string]string{"current_password": password, "new_password": "my-own-password-456"}, nil)
		},
		"password set by an administrator": func(a *api, root, _, id string) {
			a.expect(200, "PUT", "/api/v1/users/"+id, root, map[string]any{"password": "set-by-admin-789"}, nil)
		},
		"e-mail": func(a *api, root, _, id string) {
			a.expect(200, "PUT", "/api/v1/users/"+id, root, map[string]any{"email": "moved@x.test"}, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAPI(t)
			mail := &fakeMailer{enabled: true}
			a.deps.SetPasswordReset(mail, panelBase)
			root, _ := a.login("root@x.test", "super_admin")
			user, id := a.login("u@x.test", "operator")

			a.forgot("u@x.test", 204)
			token := tokenFrom(t, a.mails(mail)[0])
			change(a, root, user, id.String())
			a.reset(token, "attacker-password-1", 400)
		})
	}
}

// Aynı adresten gelen bozuk bir agent, token'ı doğru olan ötekileri engellemez; kendi denemeleri yine kısılır.
func TestBrokenAgentDoesNotBlockOthersBehindTheSameAddress(t *testing.T) {
	a := newAPIWithLimits(t, httpapi.RateLimits{AuthFailuresPerMinute: 1, IngestPerMinute: 6000})
	root, _ := a.login("root@x.test", "super_admin")
	org := a.createOrg(root, "A")
	broken, healthy := a.createPushHost(root, org, "broken"), a.createPushHost(root, org, "healthy")

	throttled := false
	for range 15 {
		throttled = a.push(broken, "wrong-token", metrics(1, 1)) == http.StatusTooManyRequests || throttled
	}
	if !throttled {
		t.Fatal("wrong tokens were never throttled")
	}
	if code := a.push(healthy, healthy.APIToken, metrics(1, 1)); code != http.StatusNoContent {
		t.Fatalf("healthy agent behind the same address = %d, want 204", code)
	}
}
