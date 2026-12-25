package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"healthbeat-server/internal/access"
	"healthbeat-server/internal/authsvc"
	"healthbeat-server/internal/logging"
	"healthbeat-server/internal/model"
	"healthbeat-server/internal/store"
)

// requireAuth, bearer access token'ı çıkarır ve doğrular, sonra kimliği doğrulanmış kullanıcının
// kimliğini/rolünü sonraki handler'lar için istek bağlamına ekler.
//
// Şifresini değiştirmesi gereken bir kullanıcı (Claims.MustChangePassword),
// requireAuthEvenIfPasswordChangeDue ile sarılan iki rota dışında her yerde
// 403 password_change_required ile reddedilir.
func (d *Deps) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return d.authenticated(next, false)
}

// requireAuthEvenIfPasswordChangeDue, şifre değiştirme kapısı olmayan requireAuth'tur:
// yalnızca kişinin kendi profilini okuması ve şifreyi değiştirmesi içindir.
func (d *Deps) requireAuthEvenIfPasswordChangeDue(next http.HandlerFunc) http.HandlerFunc {
	return d.authenticated(next, true)
}

func (d *Deps) authenticated(next http.HandlerFunc, allowPasswordChangeDue bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		token, ok := strings.CutPrefix(header, "Bearer ")
		if !ok || token == "" {
			writeError(w, http.StatusUnauthorized, "Bearer token eksik")
			return
		}

		claims, err := d.tokenSvc.ParseAccessToken(token)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "geçersiz ya da süresi dolmuş token")
			return
		}

		// Rol ve hesabın varlığı token'dan değil veritabanından okunur: rolü düşürülen ya da silinen bir kullanıcı,
		// token'ının süresi dolana kadar eski yetkisiyle kalmamalı.
		user, err := d.users.GetByID(r.Context(), claims.UserID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "geçersiz ya da süresi dolmuş token")
			return
		}
		if err != nil {
			// 401 değil: panel 401'de oturumu kapatır, oysa sorun kullanıcıda değil.
			slog.ErrorContext(r.Context(), "auth: lookup user", "err", err)
			writeError(w, http.StatusInternalServerError, "oturum doğrulanamadı")
			return
		}

		if (claims.MustChangePassword || user.MustChangePassword) && !allowPasswordChangeDue {
			writeErrorCode(w, http.StatusForbidden, "devam etmeden önce şifrenizi değiştirmelisiniz", errorCodePasswordChangeRequired)
			return
		}

		ctx := withUser(r.Context(), user.ID, user.Email, user.Role)
		ctx = withScope(ctx, d.access.Scope(user.Role, user.ID))
		next(w, r.WithContext(ctx))
	}
}

// requirePermission requireAuth'u içerir, sonra çağıranın rolünü permKey için role_permissions
// tablosuna karşı denetler (bkz. internal/rbac — burada asla sabit kodlanmaz). Sonuç rbac.Cache'ten gelir.
func (d *Deps) requirePermission(permKey string, next http.HandlerFunc) http.HandlerFunc {
	return d.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		role, _ := roleFromContext(r.Context())

		ok, err := d.perms.HasPermission(r.Context(), role, permKey)
		if err != nil {
			slog.ErrorContext(r.Context(), "permission check error", "err", err)
			writeError(w, http.StatusInternalServerError, "yetki denetimi başarısız")
			return
		}
		if !ok {
			writeError(w, http.StatusForbidden, "yetkiniz yok")
			return
		}
		next(w, r)
	})
}

// requireHostAuth, push modundaki bir agent'ı (host kimliği + token) doğrular; panelin JWT kimlik
// doğrulamasından tamamen ayrıdır (bkz. docs/MIMARI.md bölüm 5: "Host auth
// (push/pull) — panel auth'undan tamamen farklı bir konu"). Host kendini X-Host-ID
// ile bir Bearer api_token ile tanıtır; her istekte tüm push modu host'ların hash'ini
// taramak yerine o tek host'ı kimliğiyle bulur ve token'ı saklı hash'ine karşı doğrularız.
func (d *Deps) requireHostAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Sınır yalnızca başarısız isteklere uygulanır: aynı NAT'ın arkasındaki bozuk bir agent, token'ı doğru olan
		// ötekileri engellememeli. Token rastgele 256 bit olduğu için bu, tahmin etmeyi kolaylaştırmaz.
		reject := func(message string) {
			if ok, retry := d.ingestFailures.Allow(limitKey(r)); !ok {
				writeTooManyRequests(w, retry)
				return
			}
			writeError(w, http.StatusUnauthorized, message)
		}

		hostID, err := uuid.Parse(r.Header.Get("X-Host-ID"))
		if err != nil {
			reject("X-Host-ID başlığı eksik ya da geçersiz")
			return
		}

		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || token == "" {
			reject("Bearer token eksik")
			return
		}

		mode, orgID, apiTokenHash, err := d.hosts.GetAuthByID(r.Context(), hostID)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				// Veritabanı hatası agent'ın suçu değildir: 401 ve IP'nin bütçesi değil.
				slog.ErrorContext(r.Context(), "host auth: lookup host", "err", err)
				writeError(w, http.StatusInternalServerError, "sunucu kimliği doğrulanamadı")
				return
			}
			reject("geçersiz sunucu kimlik bilgisi")
			return
		}
		if mode != model.HostModePush || apiTokenHash == nil || !authsvc.VerifyOpaqueSecret(*apiTokenHash, token) {
			reject("geçersiz sunucu kimlik bilgisi")
			return
		}

		// Host kimliğine göre anahtarlanır ve yalnızca token doğrulandıktan sonra ulaşılır; bu yüzden
		// bir host'ın kimliğini yalnızca bilen bir saldırgan onun bütçesini tüketemez.
		if ok, retry := d.ingestRate.Allow(hostID.String()); !ok {
			writeTooManyRequests(w, retry)
			return
		}

		next(w, r.WithContext(withHostID(r.Context(), hostID, orgID)))
	}
}

// resolveClientIP, istemci IP'sini istek başına bir kez belirleyip context'e koyar; remoteIP (hız sınırları, denetim
// kaydı) onu okur. Güvenilir proxy yoksa TCP eşidir (bkz. clientip.Resolver.ClientIP).
func (d *Deps) resolveClientIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := d.clientIPs.ClientIP(r)
		logging.RequestInfoFrom(r.Context()).SetIP(ip)
		next.ServeHTTP(w, r.WithContext(withClientIP(r.Context(), ip)))
	})
}

// scope, isteğin erişim kapsamıdır (requireAuth kurar). Kümeleri istek içinde bir kez okunur; bu yüzden aynı isteğin
// bütün denetimleri aynı Scope'u kullanmalıdır.
func (d *Deps) scope(r *http.Request) *access.Scope {
	if s, ok := r.Context().Value(ctxKeyScope).(*access.Scope); ok {
		return s
	}
	// requireAuth'tan geçmemiş bir çağrı (yalnızca testler): bağlamdaki kimlikle, bu çağrıya özel bir kapsam.
	role, _ := roleFromContext(r.Context())
	userID, _ := userIDFromContext(r.Context())
	return d.access.Scope(role, userID)
}
