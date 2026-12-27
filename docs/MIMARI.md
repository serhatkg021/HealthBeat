# HealthBeat — Mimari ve tasarım kararları

Bu belge sistemin **ne yaptığını ve neden öyle yaptığını** anlatır; kod yorumları buradaki bölüm numaralarına atıf yapar
("bkz. docs/MIMARI.md bölüm 5"). Kurulum ve işletim için `docs/DEPLOYMENT.md`, `docs/AGENT.md`, `docs/DISTRIBUTION.md`;
sürümler arası uyum için `docs/COMPATIBILITY.md`; veritabanı için `docs/VERITABANI.md`.

---

## 1. Proje özeti

HealthBeat, sunuculardaki **CPU, RAM, disk kullanımı** ve **Docker container durumlarını** izleyen, eşik aşımında
**alert (e-posta)** üreten bir agent–server monitoring sistemidir.

Temel prensip: **Tüm karar mekanizması (eşik kontrolü, alert üretimi, bildirim) server tarafında çalışır.** Agent yalnızca
veri toplar ve iletir/döner; hiçbir karar mantığı taşımaz.

Kapsam: monitoring + alert + dashboard/panel. Sonraki adımlar bölüm 10'da.

---

## 2. Mimari ve teknoloji yığını

### Bileşenler

- **Server** (`server/`): merkezi izleme, karar mekanizması, veri deposu, API.
- **Panel** (`server/panel/`): web arayüzü (React SPA); server'la aynı sürüm hattında yayınlanır.
- **Agent** (`agent/`): izlenen makineye kurulan küçük Go binary'si; metrik toplar, push ya da pull modunda çalışır.

Terimler: **host** = izlenen makine (panelde "sunucu"); **agent** = o makinede çalışan program.

### Teknoloji kararları

| Katman | Teknoloji |
| --- | --- |
| Agent | Go (yalnızca stdlib) |
| Server | Go |
| Panel | React, TypeScript, Vite |
| Veritabanı | PostgreSQL ≥ 15 |
| İletişim | REST/HTTPS |
| Bildirim | SMTP (e-posta), Slack (incoming webhook) |

PostgreSQL: ilişkisel veriler (organizasyon, sunucu, eşik, alert, kullanıcı/rol) ile zaman serisi metrik verisi tek
veritabanında tutulur. Metrik hacmi çok büyürse aynı PostgreSQL üzerine **TimescaleDB** eklenebilir; bu yüzden `metrics`
tablosu doğal anahtar `(host_id, recorded_at)` ile zamana göre partition'a açık tasarlanmıştır.

### Çalışma modları (sunucu bazında seçilir, oluşturulurken)

| Mod | Trafik yönü | Açıklama |
| --- | --- | --- |
| **Push** (agent → server) | İçeriden dışarı | Agent, belirlenen aralıkla metrikleri server'a gönderir. Yalnızca çıkış izni yeter. |
| **Pull** (server → agent) | Dışarıdan içeri | Server, belirlenen aralıkta agent'a bağlanıp durumu sorgular; agent'ta yerel bir HTTPS API'si dinler. |

Bir server aynı anda push ve pull sunucuları yönetebilir; mod, sunucu eklenirken seçilir ve sonradan değişmez.

```mermaid
flowchart LR
    subgraph Push
    C1[Agent] -- metrik gönderir --> S1[Server]
    end
    subgraph Pull
    S2[Server] -- durum sorgular --> C2[Agent]
    end
```

---

## 3. Veri modeli

Tam şema, ilişkiler ve kısıtlar: **`docs/VERITABANI.md`** (tek kaynak). Öne çıkan kararlar:

- **Organizasyonlar bir ağaçtır** (üst şirket → alt şirketler). Sunucu bir organizasyona bağlıdır.
- **Sunucu üç tabloya yayılır:** `hosts` (kimlik/bağlantı), `host_status` (anlık durum), `host_inventory` (yavaş değişen
  envanter). Panelde görünen ad `hosts.title`; makinenin kendi hostname'i envanterde.
- **Eşikler:** `threshold_defaults` (genel ya da organizasyon) + `host_custom_thresholds` (sunucuya özel; mount, container,
  disk, sensör ya da servis başına olabilir). Eşiği olmayan durum alert'lerinin ayarı `status_alert_rules`'tadır (aynı
  kapsamlar). Çözümleme sırası bölüm 8'de.
- **Protokol 4 verisi iki yere yazılır:** zaman serisi (CPU/bellek ayrıntısı, PSI, TCP, disk ve ağ G/Ç'si) metrik satırının
  JSONB sütunlarına; geçmişi tutulmayan anlık durumlar (sıcaklık, RAID, kapasite, süreçler, güncellemeler, saat senkronu, OOM
  sayacı) `host_status.system_state`'e; systemd servisleri `host_services`'e. Değerler ölçüldüğü gibi saklanır, yuvarlama
  panelde yapılır.
- **Yetkiler veritabanındadır:** `roles`, `permissions`, `role_permissions`. Kod `if role == "admin"` demez; yetki
  denetimi her zaman `permission_key` üzerindendir (`internal/rbac`). İleride özel roller eklemek yeni satırdır.
- **Bakım pencereleri** (`maintenance_windows` + kapsam ve tek tekrar istisnası tabloları) bölüm 8'de anlatılır; tekrarlar
  kurulumun saat dilimine (`app_settings.timezone`) göre hesaplanır.
- **Bildirim kuralları** (`notification_routes`) ve **kişiler** (`contacts`: sistem kişileri ve organizasyonların iletişim
  kişileri) bölüm 8'de anlatılır.
- Kullanıcı tablosunda ileride iki faktörlü doğrulama için `two_factor_enabled` / `two_factor_channel` alanları hazırdır;
  şimdilik yalnızca saklanır.

---

## 4. Roller ve yetkilendirme (RBAC)

| Rol | Kapsam |
| --- | --- |
| **Süper Admin** | Tüm organizasyonlar ve sunucular üzerinde tam yetki (kullanıcı yönetimi, organizasyon ağacı, genel eşikler ve sistem ayarları dahil) |
| **Organizasyon Admin** | Atandığı organizasyon(lar)ı **ve altındaki tüm dalı** yönetir; üst zincirini yalnızca adıyla görür, kardeş dalları göremez |
| **Operatör** | Yalnızca kendisine atanan sunucuları görür (tek tek ya da "organizasyondaki tüm sunucular" ile toplu atanır); alert'leri onaylayabilir |

Kurallar:

- **Atama aşağıya miras kalır.** Bir yöneticiyi alt şirkete atamak yalnızca o dalı verir; üst şirkete atamak tüm dalı verir.
- **Üst zincir bağlam olarak görünür:** organizasyon listesinde `access: "context"` ile, yalnızca ad ve konum; adres,
  sunucular, kişiler, eşikler ve kurallar (kendi dalının dışındakiler) kapalıdır.
- **Organizasyon ağacını yalnızca süper admin değiştirir** (oluşturma, taşıma, silme).
- **Sistem ayarları** (Ayarlar sayfası: çalışma zamanı ayarları; Bildirim sayfasında kanallar, sistem kişileri ve sistem
  kapsamlı bildirim kuralları) `settings.view` ve `settings.manage` izinleriyle korunur; varsayılan olarak yalnızca süper
  admindedir.
- **Sistem Araçları** (server'ın iç durumunu salt okunur gösteren sayfa) araç başına ayrı izinle korunur:
  `system.queue.view` (bildirim kuyruğu), `system.cache.view` (server sürecinin bellekteki durumu: izin önbelleği, hız
  sınırlayıcılar, pull zamanlayıcı, güvenilen proxy'ler, TLS sertifikası), `system.logs.view` (kalıcı log dosyalarının gün
  gün okunması ve indirilmesi; denetim kaydına yazılır); varsayılan olarak yalnızca süper admindedir.
- **Bakım pencereleri:** `maintenance.view` (üç rol) ve `maintenance.manage` (süper admin, organizasyon admin). Kullanıcı
  kapsamında en az bir sunucusu ya da organizasyonu olan pencereyi görür; görmediği kapsam sayı olarak yazılır. Düzenlemek,
  bitirmek ve silmek için pencerenin bütün kapsamını yönetebilmelidir.
- **Agent paketleri:** `agent.package.manage` (süper admin) paket yükler, siler ve indirme günlüğünü okur; indirmeyi
  açıp kapamak bir ayardır (`settings.manage`). İndirme ucu giriş istemez.
- Bir sunucu oluşturulurken organizasyon seçimi zorunludur (bkz. bölüm 6).

Uygulama: her istek iki denetimden geçer. **İzin** (ne yapabilir) `role_permissions`'tan gelir (`internal/rbac`; rol başına
60 sn bellekte tutulur, tabloyu elle değiştirmek en geç bu süre sonra etkili olur). **Kapsam** (nerede yapabilir) yukarıdaki
kurallardır ve tek yerde uygulanır: `internal/access`, istek başına bir `Scope` (`CanManageOrg`, `OrgAccess`, `CanViewHost`,
`VisibleHostIDs`); atama kümeleri istek içinde bir kez okunur. `GET /api/v1/me` kullanıcının izin anahtarlarını
(`permissions`) da döndürür. Panel menüyü ve düğmeleri rol adına değil bu izinlere göre gösterir (`auth/permissions.ts`,
`useAuth().can`); `/me`'yi açılışta ve girişten sonra okur, böylece rol ya da izin tablosu değişikliği sayfa yenilenince
yansır. Kapsam kuralları panelde ayrıca uygulanır (ör. genel eşikleri yalnızca super_admin düzenler).

---

## 5. Server auth ve panel güvenliği

### Panel (kullanıcı) auth

- E-posta + şifre; şifreler bcrypt ile hash'lenir; en az 12 karakter, en çok 72 bayt.
- Kısa ömürlü access token + döndürülen refresh token (aile bazlı iptal; yeniden kullanım tüm aileyi kapatır).
- Yönetici tarafından oluşturulan hesap ilk girişte şifresini değiştirmek zorundadır.
- **Token yalnızca kimliği taşır, yetkiyi değil:** hesabın varlığı, rolü ve "şifresini değiştirmeli" durumu her istekte
  veritabanından okunur. Rolü düşürülen ya da silinen kullanıcı, access token'ının süresi dolmadan yetkisini kaybeder.
- Yöneticinin bir kullanıcı için belirlediği şifre (yeni hesapta da sonradan da) geçicidir; kullanıcı kendi şifresini
  seçmeden başka bir şey yapamaz.
- E-posta ile şifre sıfırlama (tek kullanımlık, kısa ömürlü, yalnızca özet saklanır). Şifre ya da e-posta değişince
  bekleyen bağlantı aynı işlemde geçersiz olur.
- Başarısız girişler hem kaynak ağ hem hesap başına sınırlıdır (ayrıntı ve sayılar: `docs/DEPLOYMENT.md`, "Hız sınırları
  ve istemci IP'si").
- HTTPS zorunludur: panel ve API, aynı domain için aynı sertifikayı (kendinden imzalı ya da operatörün sağladığı;
  bkz. `docs/DEPLOYMENT.md`) kendi başlarına sunar — düz HTTP hiçbir zaman servis edilmez.
- Rol bazlı erişim her uçta uygulanır (bölüm 4).
- **Audit log:** kritik işlemler (sunucu/organizasyon/kullanıcı/eşik/kişi/bildirim kuralı değişiklikleri, girişler) kim, ne
  zaman, hangi IP'den olduğuyla kaydedilir.

Panelden gelen her istek şu denetimlerden sırayla geçer:

```mermaid
flowchart TD
    R[İstek + access token] --> T{Token geçerli mi?}
    T -- hayır --> E401[401]
    T -- evet --> U{Kullanıcı veritabanında<br/>duruyor mu?}
    U -- hayır --> E401
    U -- evet --> P{Şifresini<br/>değiştirmesi mi gerekiyor?}
    P -- evet --> E403a[403<br/>yalnızca şifre değiştirme açık]
    P -- hayır --> I{Güncel rolünün<br/>bu işleme izni var mı?}
    I -- hayır --> E403[403]
    I -- evet --> K{Organizasyon / sunucu<br/>kapsamında mı?}
    K -- hayır --> E403
    K -- evet --> OK[İşlem yapılır]
```

### Agent auth (push/pull) — panel auth'undan tamamen ayrıdır

- **Push:** sunucu eklenirken bir API token üretilir (yalnızca özeti saklanır); agent her istekte `X-Host-ID` ve
  `Authorization: Bearer <token>` gönderir. Doğrulanan sunucunun rapor hızı sınırlıdır; hatalı kimlik denemeleri ayrıca
  kaynak ağ başına sınırlanır ve aynı adresteki sağlam agent'ları etkilemez.
- **Pull:** agent'ın yerel API'si yalnızca izin verilen server IP'lerinden gelen istekleri kabul eder; TLS zorunludur (özel CA
  desteklenir); server istekleri paylaşılan bir secret ile doğrulanır (secret veritabanında şifreli saklanır). Server
  yalnızca sunucunun kayıtlı IP'sine bağlanır: endpoint `/` ile başlayan bir yoldur, yönlendirmeler izlenmez, link-local
  (bulut üst veri servisi dahil) ve multicast adresler kabul edilmez.

---

## 6. Kurulum akışları

### Server tarafında sunucu ekleme

1. **Organizasyon seçimi (zorunlu).** Yoksa önce organizasyon oluşturulur.
2. Panelde adım adım sihirbaz: sunucu (ad, IP, mod, aralık) → diskler (hangi mount'lar alert üretsin) → eşikler → özet.
3. Push: bir API token üretilir ve **tek seferlik** gösterilir. Pull: port/endpoint girilir, paylaşılan secret üretilir.
4. Eşikler varsayılanı izler ya da sunucuya özel değer alır.

### Agent kurulumu

Paket (`.deb`/`.rpm`) ya da tarball + `install.sh`; ayrıntı `docs/AGENT.md` ve `docs/DISTRIBUTION.md`.

```mermaid
flowchart TD
    A[Panel: Sunucu ekle] --> Org[Organizasyon seç]
    Org --> B{Mod}
    B -- Push --> C[Token üret]
    B -- Pull --> D[Port/endpoint + secret üret]
    C --> E[Agent kurulumunda host_id + token gir]
    D --> F[Agent'ta whitelist + TLS + dinleme portu]
```

---

## 7. API sözleşmeleri

Tam liste `server/internal/httpapi/router.go`'dadır; özet (ilk iki grup ve sağlık adresleri dışarıya açık portta, panel grubu
Docker Compose'da yalnızca iç portta sunulur; bkz. `docs/DEPLOYMENT.md`, "Agent ve panel portları"):

```
# agent -> server (push)
POST   /api/v1/metrics                          X-Host-ID + Bearer token

# makine -> server (agent paketi indirme; kimlik doğrulamasız, IP başına hız sınırı, Range)
GET    /agent/download/{sürüm}/{dosya}

# server -> agent (pull)
GET    https://<agent>:<port>/<pull_endpoint>   Bearer paylaşılan secret

# panel (auth zorunlu, rol/kapsam bazlı)
POST   /api/v1/auth/login | refresh | logout | forgot-password | reset-password
GET    /api/v1/me (+ permissions) | /me/hosts | /meta        PATCH /api/v1/me (kendi adı ve telefonu)
       /api/v1/organizations[/:id]              (ağaç: parent_organization_id, address)
       /api/v1/organizations/:id/contacts       + /api/v1/contacts/:id
       /api/v1/organizations/:id/hosts
       /api/v1/hosts[/:id]                      metrics[/latest] | docker | thresholds | disk-alerts | rotate-credentials
                                                | services | watched-services | status-rules
       /api/v1/thresholds[/:id]                 varsayılan eşikler (genel ya da organizasyon)
       /api/v1/status-rules                     durum kuralları (genel ya da organizasyon)
       /api/v1/notification-routes[/:id]        + .../organizations/:id|hosts/:id/notification-routes | -recipients
GET    /api/v1/notification-routes/system | /notification-recipients/system         (settings.view; yazmak settings.manage)
GET    /api/v1/hosts/:id/notification-preview?level=…   "Bu alert kime gider?" (notification.view)
       /api/v1/maintenance-windows[/:id]        + POST …/preview | …/:id/end | …/:id/end-occurrence | …/:id/skip-next
GET    /api/v1/alerts?status=open&level=…       POST /api/v1/alerts/:id/acknowledge · GET …/:id/notifications
       /api/v1/users[/:id]                      + organizations | hosts atamaları
GET    /api/v1/audit-logs | /dashboard/summary | /dashboard/overview
GET    /api/v1/settings  PATCH /api/v1/settings  POST /api/v1/settings/reset          (settings.view / settings.manage)
       /api/v1/notification-channels[/:channel][/test]  + GET …/options (notification.view)
       /api/v1/system-contacts[/:id]
GET    /api/v1/system/queue | /system/queue/items?status=…&kind=…                     (system.queue.view)
GET    /api/v1/system/cache                                                          (system.cache.view)
GET    /api/v1/system/logs | /system/logs/entries?day=…&level=…&q=… | /system/logs/download?day=…   (system.logs.view)
GET    /api/v1/agent-packages | …/:id/downloads   POST /api/v1/agent-packages (multipart: version, arch, file)   DELETE …/:id   (agent.package.manage)
```

### Hata yanıtları

Her hata yanıtı aynı biçimdedir ve her yanıt `X-Request-ID` başlığını taşır:

```json
{"error": "geçersiz istek gövdesi", "code": "validation_failed", "request_id": "4b453012-…", "fields": {"interval_seconds": "tam sayı olmalı"}}
```

- `error`: kullanıcıya gösterilen Türkçe mesaj; istemciler karar için buna **bakmaz**.
- `code`: makine-okur kod. Genel kodlar durum kodundan gelir: `validation_failed` (400 ve diğer 4xx), `unauthorized` (401),
  `forbidden` (403), `not_found` (404), `conflict` (409), `rate_limited` (429, `Retry-After` ile), `internal` (5xx). Özel
  kodlar bunların yerine geçer: `password_change_required` (403), `reset_link_invalid` (400). Yeni kod eklenebilir, var
  olanın anlamı değişmez.
- `request_id`: o isteğin log satırlarındaki kimlik (`docs/DEPLOYMENT.md`, "Loglama"). Panel onu yalnızca `5xx`'te gösterir.
- `fields`: istek gövdesi çözülemediğinde ve sorun bir alana bağlanabildiğinde (yanlış tür, bilinmeyen alan) ya da bir sistem
  ayarı geçersiz olduğunda (`{"access_token_ttl_seconds": "60 ile 86400 arasında olmalı"}`): alan adı → sorun; iç içe alanlar
  noktayla, map anahtarı dahil (`thresholds.cpu.warning_level`, `config.port`). Bozuk JSON gibi alana bağlanamayan hatalarda yoktur.
  Kural ihlalleri (ör. `ip geçerli bir IP adresi olmalı`) yalnızca `error` ile döner.

Agent–server sürüm/protokol sözleşmesi: `docs/COMPATIBILITY.md`.

---

## 8. Alert mekanizması

- **Seviyeler:** `info` (yalnızca bilgi), `warning`, `critical`. Her metrik için `warning` ve `critical` eşiği tanımlanır
  (örn. disk %85 → warning, %95 → critical).
- **Eşik çözümleme (en özel olan kazanır):** sunucunun kendi eşiği (metrik ya da mount/container/disk/sensör/servis başına)
  → sunucunun organizasyonunun varsayılanı → üst şirketlerin varsayılanı (en yakın önce) → genel varsayılan. Hiçbiri yoksa o
  metrik alert üretmez; eşik sonradan kaldırılırsa o türün açık alert'leri sonraki raporda çözülür.
  Bir kapsamda kapatılan eşik (`is_off`) devralmayı orada durdurur: daha üstteki değere düşülmez, daha yakındaki bir değer
  yine kazanır, mount/container/disk/sensör/servis eşikleri geçerli kalır. Genel eşik kapatılmaz, silinir.
- **Sayısal alert türleri:** CPU, RAM, disk (mount başına), docker restart (container başına) ve protokol 4 ile disk
  gecikmesi (disk başına), sıcaklık (sensör başına), servis yeniden başlatma döngüsü (izlenen servisin son 10 dakikadaki
  yeniden başlatma sayısı) ve saat farkı. **Süre koşulu** yalnızca protokol 4 türlerinde: eşik `duration_seconds` kadar
  kesintisiz aşılırsa alert açılır; o zamana kadar durum `alert_pending`'de bekler (server yeniden başlasa da süre korunur).
- **Durum kuralları** (`status_alert_rules`): eşiği olmayan, bir durumu bildiren alert'ler — izlenen servis çalışmıyor,
  container sağlıksız, container bellek yetmezliği, çekirdek OOM ile süreç öldürdü, dosya sistemi salt okunur oldu, RAID
  bozuk / yeniden kuruluyor, saat senkron değil / saat kaynağı sorunlu, yeniden başlatma gerekli, güvenlik güncellemesi
  bekliyor. Seviyeleri (`off`/`info`/`warning`/`critical`) ve süreleri eşiklerle aynı zincirle çözülür; bir kapsamdaki `off`
  üst kapsamdaki kuralı orada kapatır. **Sistem varsayılanı yoktur:** yeni türler, biri açana kadar alert üretmez. Listeden
  kalkan konunun (servis, container, dizi) alert'i çözülür.
- **Durumlar:** `open` → `acknowledged` (onaylayan kullanıcı kaydedilir) → `resolved`. Sunucu + alert türü + subject
  (mount/container) başına en fazla bir **aktif** (açık ya da onaylanmış) alert vardır; eşik altına inince otomatik `resolved`.
- **Onay "gördüm, sustur ama izle" demektir:** onaylanan alert çözülene kadar aktif kalır; metrik eşiğin üstünde kaldıkça aynı
  olay için yeni alert ya da e-posta açılmaz, eşik altına inince (ya da mount/container kaybolunca, sunucu tekrar rapor verince)
  çözülür ve "ÇÖZÜLDÜ" e-postası gider. Seviye **yükselirse** (uyarı → kritik) onay kalkar ve alert yeniden açık olur — durum
  ciddileşti, biri yeniden sahiplenmeli; seviye düşerse onay korunur.
- **Alert kaydı** tetiklendiği andaki ölçümü ve eşiği taşır (panel "%97,5 (eşik %95)" gösterir).
- **Dedup:** aktif alert varken aynı olay için yeniden bildirim gitmez. Seviye değiştiğinde (iki yönde de) yeni seviyenin
  tüm alıcılarına yeniden e-posta gider; açılış ve çözülme de bildirilir.
- **Bakım pencereleri:** planlı işte (yeniden başlatma, DC bakımı) e-posta yağmasın diye. Pencere tek seferlik ya da
  günlük / haftalık / aylık tekrarlıdır ve sunucuları ve/veya organizasyonları kapsar (organizasyon yalnızca doğrudan bağlı
  sunucularını; alt organizasyonlar ayrıca seçilir). Bakımdaki sunucuda alert'ler her zamanki gibi açılır, seviye değiştirir
  ve çözülür; yalnızca **bildirim gitmez**: olay alert'e `notify_pending` olarak işaretlenir. Bir iş 30 saniyede bir
  işaretli alert'lere bakar; sunucu bakımdan çıkınca hâlâ aktif olan alert'in **güncel durumunu** tek bildirimle ("bakım
  sırasında açıldı" notuyla) kuyruğa yazar ve işareti kaldırır. Bakımda çözülen alert'in çözülmesi bildirilmez. Durum
  veritabanındaki işarettir, server yeniden başlasa da bekleyen bildirim kaybolmaz. Pencereler okunamazsa sunucu bakımda
  sayılmaz (bildirim susturulmaktansa gider). Tekrar hesabı saf Go paketi `internal/maintenance`'tadır: tekrarları
  kurulumun saat diliminde üretir (yaz saati geçişinde olmayan saat ileri kayar, iki kez yaşanan saatte ilki alınır),
  "Sıradaki tekrarı atla" ve "Bu tekrarı bitir" istisnalarını uygular. API yerel saati duvar saati olarak alır ve verir
  (`"2026-10-12T01:00"`, `"02:30"`); kesin ana (UTC) çeviriyi server yapar.
- **Saat dilimi:** kurulum geneli tek ayardır (Ayarlar → Saat dilimi, `app_settings.timezone`; boşsa server'ın `TZ`'si, o da
  yoksa UTC; `internal/tz`, saat dilimi verisi binary'ye gömülü). Tekrarlı bakım pencereleri ve e-postalardaki saatler buna
  göredir; e-posta saati dilimin adı ve o andaki ofsetiyle yazar ("11.10.2026 00:57:21 (Europe/Istanbul, UTC+3)").
  `/api/v1/meta` dilimi, ofseti ve server saatini döndürür; panel alt çubukta server saatini gösterir.
- **Offline tespiti:** pull'da agent'a ulaşılamazsa, push'ta beklenen sürede veri gelmezse ayrı bir `host_offline` alert'i.
  Beklenen süre sunucunun rapor aralığının üç katıdır ve **server'ın raporları alabildiği andan** sayılır: server yeniden
  başlayınca ya da veritabanı kesintisi bitince süre baştan başlar. Böylece server'ın kendi kesintisi (güncelleme,
  yeniden başlatma) çalışan sunucular için alert üretmez; kesinti sırasında gerçekten kapanan sunucu ise üç aralık sonra
  bildirilir (30 sn aralıkta yaklaşık 100 sn, 1 saatlik aralıkta 3 saat).

  ```mermaid
  flowchart TD
      C[Her 10 sn'de bir denetim] --> Q{Son raporun üzerinden<br/>3 aralık geçti mi?}
      Q -- hayır --> OK[Çevrimiçi]
      Q -- evet --> S{Server 3 aralıktır<br/>kesintisiz çalışıyor mu?}
      S -- hayır --> W[Bekle: rapor server<br/>kapalıyken gelememiş olabilir]
      S -- evet --> A[Çevrimdışı işaretle<br/>host_offline alert'i aç]
      W --> C
  ```
  Seçili bir disk üst üste birkaç raporda görünmezse `disk_missing`.
- **Kime gider — bildirim kuralları:** kanal **nasıl** gideceğini, bildirim kuralı **kime** gideceğini söyler. Bir alert'in
  alıcıları üç kapsamdaki kuralların **toplamıdır** (hiçbiri diğerini ezmez):
  1. **Sistem kuralları** (Bildirim → Bildirim kuralları → Sistem): bütün sunucular için. Yalnızca `settings.manage`
     yazar; alıcı süper admin, **sistem kişisi** ya da ortak bir hedef olabilir (bildirim sunucu adı, IP ve organizasyon
     taşır; bütün sunucuları yalnızca süper admin görür).
  2. Sunucunun organizasyonunun **ve bütün üst organizasyonlarının** kuralları.
  3. Sunucunun kendi kuralları.
  - Kural: kapsam, alıcı (panel kullanıcısı, kişi ya da ortak hedef), kanal ve en düşük seviye. Kurala yalnızca o
    kapsam için seçilebilir alıcılar yazılabilir (sistem: süper adminler ve sistem kişileri; organizasyon/sunucu: kapsamdaki yöneticiler, sunucuya
    atanmış operatörler, organizasyon zincirinin kişileri).
  - **Ortak hedefe giden kural** (ör. bir Slack kanalı) kişi taşımaz; alıcı hedefin kendisidir. Her kapsamda yalnızca
    `settings.manage` yazar, değiştirir ve siler; kapsamın öteki yöneticileri kuralı yalnızca görür. Kural bir kişiden ortak
    hedefe ya da tersine çevrilemez.
  - **Kişiler** (`contacts`, Bildirim → Kişiler): organizasyonu boş olan **sistem kişisi** (panel hesabı olmayan kişi ya da
    "NOC masası" gibi ortak adres; `settings.view` görür, `settings.manage` düzenler) ya da organizasyonun **iletişim
    kişisi** (organizasyon sayfasında düzenlenir). Kişi silinince alıcı olduğu kurallar da silinir.
  - **Gönderim anında erişim:** kullanıcı alıcılar her bildirimde panelin erişim kuralıyla (bölüm 4) yeniden süzülür:
    organizasyondan çıkarılan org admin, sunucusu alınan operatör ya da sistem kuralındayken rolü düşen biri o sunucuyu
    artık göremiyorsa ileti almaz. Kural silinmez; alert motoru WARN loglar ve önizleme "erişimi yok" gösterir. Kişilerin
    panel hesabı olmadığı için süzülmez.
  - Aynı kanal ve adres bir kez bildirilir (biri birden çok kuralda geçse tek ileti alır; aynı adresi erişimi olan bir
    kaynak da veriyorsa ileti gider).
  - **Varsayılan alıcı yoktur:** süper admin ya da organizasyon yöneticisi olmak kendiliğinden bildirim almak demek değildir.
    Açık bir kanala giden sistem kuralı yoksa kendine kural yazılmamış sunucuların bildirimi kimseye gitmez; panel bunu süper
    admine bir uyarı şeridiyle söyler.
  - **"Bu alert kime gider?"** (Bildirim → Bildirim kuralları; sunucu sayfasında Ayarlar → Bildirimler): bir sunucu ve seviye
    için alıcılar gerçek gönderimin kurallarıyla (`alertengine.Engine.Preview`) hesaplanır: gidecekler kaynaklarıyla
    (sistem / organizasyon / sunucu, aynı adresi ayrıca veren kaynaklar dahil), gitmeyecekler nedeniyle (kanal kapalı,
    desteklenmiyor ya da erişimi yok) ve sunucu bakımdaysa bunun notu. Sistem kurallarından gelenler yalnızca
    `settings.view` olana adıyla görünür; ötekine kanal başına sayı olarak gelir.
- **Kanallar** (`notification_channels`, Bildirim → Kanallar) sistem düzeyindedir: ayarı (ör. SMTP) ve sırrı
  (şifreli) orada tutulur; kimin hangi seviyeden alacağı kanalda değil kurallardadır. Ayarı eksik ya da kapalı kanal
  kurallarda seçilemez. Kanalı kapatılan kurallar silinmez ama çalışmaz: alert motoru onları atlar ve loglar, panel kuralın
  yanında "Kanal kapalı" / "Hedef kapalı" gösterir. İki tür kanal vardır:
  - **Kişiye giden** (e-posta): adres alıcının kaydından gelir. Tektir, eklenip silinmez.
  - **Ortak hedef** (Slack): panelden eklenir, adlandırılır, silinir; her hedef bir satırdır ve bir Slack kanalının incoming
    webhook adresini taşır. Anahtarı (`slack-<rastgele>`) değişmez, adı değişebilir. Kuralı olan hedef silinemez (409). Webhook
    adresi sırdır: şifreli saklanır, API'den okunmaz, hata metnine ve loga yazılmaz. Gönderici her gönderimde kayıtlı ayardan
    kurulur; eklenen ya da değişen hedef yeniden başlatmadan çalışır.
  - **Slack iletisi:** başlıkta seviyenin ikonu (🛑 kritik, ⚠️ uyarı, ℹ️ bilgi, ✅ çözüldü) ve adı, organizasyon, sunucu, IP ve
    olay; ekte değer ve zamanlar ile panel bağlantısı. Değerlerdeki `&`, `<`, `>` dönüştürülür; sunucu adındaki `<!channel>` gibi bir metin komut sayılmaz.
- **Teslim — kalıcı kuyruk:** bildirim, alert değişikliğiyle **aynı transaction'da** `notification_outbox`'a (**alıcı başına bir
  satır**, hazır konu ve gövdeyle) yazılır; alıcılar o anki kurallara ve erişime göre çözülür. Her alıcı ayrı ileti alır:
  kişiye giden kanallarda alıcılar birbirini görmez ve bir adresin hatası yalnızca onun satırını yeniden denetir. Bir işçi satırları alıp kanalın
  `Notifier`'ıyla gönderir; başarısızlıkta geri çekilerek (30 sn, 1 dk, 2 dk… en çok 1 saat) en çok 10 kez dener, sonra
  vazgeçip ERROR loglar. Alert kaydı esastır: bildirim kuyruğa yazılamazsa alert yine kaydedilir, yalnızca o olayın
  bildirimi gitmez (ERROR). Server yeniden başlasa da bekleyen bildirim kaybolmaz; birden çok server kopyası aynı satırı
  almaz (`FOR UPDATE SKIP LOCKED`). **Ortak hedeflerin ayrı bir işçisi vardır**, yanıt vermeyen bir hedef e-postayı
  bekletmez: aynı hedefe iletiler tek tek ve en az 1 sn arayla gider, istek 10 sn'de zaman aşımına uğrar. Geçici hatada
  (429, 5xx, bağlantı) hedefin bütün iletileri en az 30 sn, `Retry-After` daha uzunsa o kadar bekler; yeniden denenen bir
  ileti daha yeni bir iletiden sonra gelebilir. Kalıcı hatada (ör. silinmiş webhook: 404) hemen vazgeçilir. Şifre sıfırlama ve "şifreniz değişti" e-postaları da aynı kuyruktan gider; sıfırlama
  bağlantısı şifreli saklanır, bağlantıyla birlikte geçersiz olur ve yenisi istenince eski e-posta gönderilmez.
- **Bildirim geçmişi:** alert bildirimleri alert durdukça gövdesiyle saklanır; panelde alert ayrıntısında olay olay
  gruplanmış olarak (her alıcının kendi durumu: gitti mi, ne zaman) görünür, listelerde toplu durum rozeti vardır. Alıcı adreslerini ve hata metnini yalnızca
  `notification.view` izni olanlar görür. Hesap e-postaları ve sahipsiz satırlar 30 gün sonra silinir.

---

## 9. Görselleştirme / dashboard (panel)

- **Özet ekranı:** tüm sunucuların özeti — genel sağlık, açık alert sayısı, kritik durumdaki sunucular; organizasyon, durum,
  mod, alert ve agent sürümüne göre süzülür.
- **Sunucu sayfası** sabit altı sekmedir: **Genel** (son durum, açık sorunlar, anlık durum uyarıları), **Performans**,
  **Servisler** (Docker container'ları ve systemd servisleri, izlenen servis seçimi), **Envanter**, **Alert'ler**, **Ayarlar**
  (bağlantı ve geçerli alert kuralları, salt okunur).
- **Performans** konuya göre düzenlidir (Alert kurallarıyla aynı konu menüsü): Özet, CPU, Bellek, Disk, Ağ, Sıcaklık, Sistem
  sınırları. Bir konunun şu anki değerleri, alert kuralları, geçmiş grafikleri (tek zaman seçici, imleç ortak; ana grafikte
  eşik çizgileri) ve son raporu (süreçler, diskler, arayüzler, sensörler, kapasite, RAID) bir aradadır. Konu kataloğu ve
  alert türü → konu eşlemesi `server/panel/src/pages/perfTopics.ts`'tedir.
- **Envanter** makinenin ne olduğu ve bakımıdır: Makine ve işletim sistemi, Ağ (adresler ve DNS yapılandırması), Saat,
  Bakım (2×2; Saat ve Bakım'da ilgili alert kuralları).
- **Alert kuralları** sayfası eşikleri, durum kurallarını ve disk alert seçimini sistem / organizasyon / sunucu kapsamında tek
  yerde düzenler. Üç kapsamda da kurallar konuya göre gruplanır (solda konu menüsü: CPU ve bellek, Disk, Sıcaklık, Servisler,
  Container, Saat, Sistem bakımı, Erişilebilirlik); bir konunun eşiği, durum kuralı, seçimi ve konuya özel değerleri yan
  yanadır. Devralınan değerin kaynağı (sistem ya da hangi organizasyon) yazılır; organizasyon ve sunucuda "Kapat" kuralı o
  kapsamda kapatır, "Devral" kapsamın kendi ayarını kaldırır; kapsamdaki değişiklikler tek Kaydet ile birlikte kaydedilir.
  Konu kataloğu `server/panel/src/pages/ruleTopics.ts`'tedir: yeni bir eşik türü ya da durum kuralı
  bir konuya eklenmezse panel testi kırılır. **Bildirim** sayfası kanalları, bildirim kurallarını (sistem / organizasyon /
  sunucu) ve kişileri (sistem kişileri, organizasyonların iletişim kişileri) toplar.
- **Bakım pencereleri** sayfası (Alert Yönetimi altında): pencere listesi (tür, kapsam sayısı, süren / sıradaki / son
  tekrar, durum; satır açılınca kural, geçerlilik, kapsam ve sonraki 3 tekrar), form (önizlemeli) ve ⋯ menüsünde Düzenle,
  Bu tekrarı bitir / Sıradaki tekrarı atla, Pencereyi bitir, Sil. Bakımdaki sunucu sunucu sayfasında şeritle, Sunucular ve
  Özet'te "Bakımda" rozetiyle, bildirimi ertelenmiş alert "Bakım bitince" işaretiyle görünür. Bakım ekranlarındaki tarihler
  `YYYY.AA.GG SS:DD` biçimindedir, kısa ofsetle ("(+3)").
- **Organizasyon sayfası:** sunucular, sunucu ekleme sihirbazı, iletişim kişileri; ayarlar (ağaçtaki yer, adres) çarkla açılan
  pencerede.
- Harici görselleştirme araçları (Grafana/Prometheus) kullanılmaz; grafikler uygulama içindedir.
- Görünürlük her yerde bölüm 4'teki kapsamı izler (aynı sorgu altyapısı).

---

## 10. Kapsam ve sonraki adımlar

### Şimdi olanlar

Organizasyon ağacı, CPU/RAM/disk/Docker metrikleri, sistem sağlığı ve performans verileri (protokol 4: PSI, disk ve ağ
G/Ç'si, systemd servisleri, sıcaklık, RAID, saat senkronu …), push ve pull, sunucu yönetimi, hiyerarşik eşikler ve
mount/container/disk/sensör/servis başına eşikler, süre koşulu ve durum kuralları, e-posta alert'i ve bildirim kuralları, bakım pencereleri, offline/disk kayıp tespiti, roller ve yetkiler, panel auth (JWT, şifre
sıfırlama, denetim kaydı), in-house dashboard, sürüm uyumluluğu, paket dağıtımı.

### Sonra (henüz yok)

- Ek bildirim kanalları: özel webhook, SMS, Teams, Google Chat, Discord, Telegram, PagerDuty
- İki faktörlü doğrulama (alanlar hazır)
- Otomatik aksiyon (self-healing), log ve ağ/port izleme
- Tamamen özel rol/izin matrisi (veri modeli buna hazır)
