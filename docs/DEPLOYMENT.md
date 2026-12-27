# HealthBeat — Dağıtım (Deployment)

Bu doküman üretim kurulumunu anlatır: API server'ı, panelin ayrı bir static host'ta
servis edilmesi ve TLS. Geliştirme ortamı için `PROGRESS.md`'ye bak.

## 1. Topoloji

```mermaid
flowchart LR
    B[Tarayıcı] -- "HTTPS (panel dosyaları)" --> W["Static host<br/>panel.example.com<br/>(nginx, server/panel/Dockerfile)"]
    B -- "HTTPS + CORS (JSON API)" --> S["API server<br/>api.example.com:8443<br/>(Go, TLS'i kendisi sonlandırır)"]
    C1[Agent - push] -- "HTTPS" --> S
    S -- "HTTPS (pull scheduler)" --> C2[Agent - pull]
    S --> D[(PostgreSQL)]
```

- **Panel** (`server/panel/`) yalnızca statik dosyalardır; iş mantığı ve veri server'dadır.
- **Panel ve API farklı origin'lerdedir** (`panel.example.com` ↔ `api.example.com`), bu
  yüzden server'da **CORS izin listesi** tanımlamak zorunludur (bölüm 4).
- **Server tek kopya çalışır.** Arka plan işleri her kopyada ayrı çalışır: iki kopya aynı veritabanına bağlanırsa pull
  agent'lar iki kez sorgulanır (her rapor çift metrik satırı yazar); hız sınırları ve rol izinleri önbelleği de kopya
  başınadır. Bildirim kuyruğu ve alert açma çoklu kopyada da güvenlidir (aynı alert iki kez açılmaz, bildirim bir kez
  gider). Yüksek erişilebilirlik gerekirse pull zamanlayıcısı için bir lider seçimi (ör. PostgreSQL advisory lock)
  eklenmelidir.
- **Server düz HTTP dinlemez**: `ListenAndServeTLS` ile TLS'i kendisi sonlandırır
  (PROMPT bölüm 5: HTTPS zorunlu). İleride Docker'a alındığında da sertifika dosyaları
  container'a mount edilir ya da önüne, arka tarafa yeniden TLS ile bağlanan bir proxy konur.

## 2. Server yapılandırması (ortam değişkenleri)

| Değişken | Zorunlu | Açıklama |
| --- | --- | --- |
| `DATABASE_URL` | evet | PostgreSQL bağlantı adresi. Üretimde `sslmode=require` (ya da `verify-full`) kullan. |
| `TLS_CERT_FILE`, `TLS_KEY_FILE` | evet | PEM sertifika zinciri ve özel anahtar. Değişiklikler yeniden başlatmadan algılanır (bölüm 3). |
| `JWT_ACCESS_SECRET`, `JWT_REFRESH_SECRET` | evet | Her biri **en az 32 bayt** ve birbirinden **farklı** olmalı (`openssl rand -base64 48`); aksi halde server başlamaz. |
| `BOOTSTRAP_ADMIN_EMAIL`, `BOOTSTRAP_ADMIN_PASSWORD` | ilk kurulumda | **İlk super_admin'i** oluşturur — yalnızca hiç super_admin yokken, yani her açılışta güvenle bırakılabilir; ilk açılıştan sonra ortamdan **kaldır**. İkisi birlikte verilmeli; şifre en az 12 karakter. Hesap **ilk girişte yeni bir şifre belirlemek zorundadır**. Hiç super_admin yoksa ve bunlar da verilmemişse server açılır ama log'a `level=WARN msg="no super_admin exists …"` yazar (kimse panele giremez). |
| `SECRETS_ENCRYPTION_KEY` | evet | `pull_secret`'ları ile bildirim kanallarının sırlarını (SMTP şifresi, Slack webhook adresleri) şifreler. `openssl rand -base64 32`. **Yedekle** — kaybolur ya da değişirse saklı değerler çözülemez: server yine açılır, etkilenen pull agent'larının credential'ı yenilenir, SMTP şifresi panelden yeniden girilir (o zamana kadar e-posta gönderilmez; panel alt çubukta uyarır). |
| `CORS_ALLOWED_ORIGINS` | panel ayrı origin'deyse | Virgülle ayrılmış tam origin listesi, örn. `https://panel.example.com`. `*`, path ve sondaki `/` **reddedilir** (server başlamaz). Boşsa hiç CORS başlığı gönderilmez. |
| `TRUSTED_PROXIES` | proxy arkasındaysa | Server'ın `X-Forwarded-For` başlığına güvendiği reverse proxy'ler: virgülle ayrılmış IP, CIDR ya da **host adı** (host adları 30 sn'de bir, çözülemedikleri sürece 2 sn'de bir ve tanınmayan bir eşten `X-Forwarded-For`'lu istek gelince hemen yeniden çözülür; docker'da container IP'si değişebilir). İstemci IP'si (hız sınırları, denetim kaydı) yalnızca istek bunlardan birinden geldiğinde başlıktan okunur; aksi halde TCP eşidir. Docker Compose varsayılanı `panel`; bare-metal'de boş (başlık hiç okunmaz). `0.0.0.0/0` ve geçersiz girdiler **reddedilir** (server başlamaz). Bkz. "Hız sınırları ve istemci IP'si". |
| `DB_MAX_CONNS` | hayır | Veritabanı bağlantı havuzunun üst sınırı (en fazla `1000`). Boşsa `DATABASE_URL`'deki `pool_max_conns`, o da yoksa 4 ile CPU sayısından büyüğü. Açılışta `database pool max_conns=…` satırıyla loglanır. Bkz. "Veritabanı". |
| `AUTO_MIGRATE` | hayır | Açılışta bekleyen veritabanı migration'larını uygula (varsayılan `true`). `false` ise uygulamaz, şema geriyse açılmaz. Bkz. "Veritabanı migration'ları". |
| `PULL_CA_CERT_FILE` | hayır | Pull agent sertifikalarını doğrulayacak CA (PEM). Verilmezse doğrulama kapalıdır. Bkz. "Özel (kurum içi) CA". |
| `HTTP_ADDR` | hayır | Varsayılan `:8443`. |
| `PANEL_HTTP_ADDR` | hayır | Panel API'leri için ikinci dinleme adresi (ör. `:8444`). Ayarlıysa `HTTP_ADDR` yalnızca agent'lara hizmet eder. Boş = her şey `HTTP_ADDR`'de (bare-metal varsayılanı); Docker Compose varsayılanı `:8444`. Bkz. "Agent ve panel portları". |
| `PUBLIC_PANEL_API` | hayır | `true` ise `PANEL_HTTP_ADDR` ayarlıyken de panel API'leri `HTTP_ADDR`'de açık kalır. Varsayılan `false`; Docker Compose'da `API_BASE_URL` doluysa kendiliğinden `true`. |
| `LOG_FORMAT` | hayır | `text` (varsayılan, `key=value`) ya da `json` (log toplayıcılar için). |
| `LOG_FILE` | hayır | Logun stdout'a ek olarak yazıldığı **kalıcı dosya** (saklama sınırları panelden, bkz. 2.1); o dizinde günlük dosyalar tutulur (`server-YYYY-MM-DD.log`, eski günler `.log.gz`). Boş = kapalı (bare-metal varsayılanı). Docker Compose varsayılanı `/var/log/healthbeat/server.log` (`logs` dizini, bölüm 6). Açılamazsa server yine başlar, log'a `log file disabled` yazar. Bkz. "Loglama". |
| `AGENT_PACKAGES_DIR` | hayır | Panelden yüklenen agent paketlerinin dizini (`<sürüm>/<dosya>`; kayıtları veritabanında). Boş = paket yükleme ve indirme kapalı (bare-metal varsayılanı). Docker Compose varsayılanı `/var/lib/healthbeat/agent-packages` (`agent-packages` dizini, bölüm 6). Dizin yazılamazsa server yine başlar, log'a `agent packages disabled` yazar. Bkz. "Agent paketleri". |

2.0.0'dan önce ortamda olan `SMTP_*`, `PANEL_BASE_URL`, `LATEST_AGENT_VERSION`, `MIN_SUPPORTED_AGENT_VERSION`,
`*_RETENTION_DAYS`, `ACCESS_TOKEN_TTL`, `REFRESH_TOKEN_TTL`, `RATE_LIMIT_*`, `LOG_LEVEL`, `LOG_ERROR_BODY_BYTES` ve
`LOG_FILE_MAX_*` artık **okunmaz** (bkz. 2.1). Ortamda dolu kalırlarsa server açılışta her biri için
`level=WARN msg="<AD> is no longer read; manage it from the panel (Settings)"` yazar ve onları yok sayar.

### 2.1 Panelden yönetilen ayarlar

Aşağıdakiler veritabanında (`app_settings`, `notification_channels`, `contacts`, `notification_routes`; bkz.
`docs/VERITABANI.md`) tutulur ve panelde **Ayarlar** ve **Bildirim** sayfalarından (izin: `settings.view` okur,
`settings.manage` değiştirir; varsayılan olarak yalnızca süper admin) ya da `/api/v1/settings`,
`/api/v1/notification-channels`, `/api/v1/system-contacts`, `/api/v1/notification-routes` uçlarından değişir. Değişiklik **yeniden başlatmadan** uygulanır, server loguna (`settings: changed`) ve denetim kaydına
eski/yeni değerleriyle yazılır. Varsayılanlar ve sınırlar veritabanındadır; "Varsayılana dön" ayarı ona döndürür.

| Ayar | Varsayılan | Açıklama |
| --- | --- | --- |
| Sistem kuralları ve sistem kişileri | yok | **Bütün sunucuların alert'lerini alanlar** (Bildirim → Bildirim kuralları → Sistem). Alıcı bir süper admin ya da bir **sistem kişisidir** (Bildirim → Kişiler; panel hesabı gerekmez, "NOC masası" gibi ortak adres olabilir) ya da ortak bir Slack hedefidir; kural kanalı ve en düşük seviyeyi seçer. Organizasyon ve sunucu kuralları bunlara eklenir. Açık bir kanala giden sistem kuralı yoksa kendine kural yazılmamış sunucuların bildirimi kimseye gitmez; panel bunu bir uyarı şeridiyle söyler. |
| E-posta kanalı (SMTP) | kapalı | Sunucu, port (varsayılan 587), kullanıcı adı, şifre ve gönderen adres (kimin hangi seviyeden alacağı bildirim kurallarındadır). Sunucu ve gönderen girilmeden açılamaz ("Ayar gerekli"). **Port 465 = implicit TLS**; diğer portlarda sunucu STARTTLS sunuyorsa kullanılır; kullanıcı adı/şifre yalnızca TLS üzerinden (ya da localhost'a) gönderilir. Şifre `SECRETS_ENCRYPTION_KEY` ile şifreli saklanır ve API'den asla geri okunmaz. **Deneme gönder** kayıtlı ayarla (kanal kapalıyken de) hemen bir e-posta yollar. Kanal kapalıyken alert ve şifre e-postaları yalnızca loglanır. |
| Slack hedefleri | yok | Her hedef bir Slack kanalıdır: ad ve o kanalın **incoming webhook** adresi (Slack uygulamasının Incoming Webhooks sayfasından). Adres `SECRETS_ENCRYPTION_KEY` ile şifreli saklanır ve API'den asla geri okunmaz. **Deneme gönder** hedef kapalıyken de bir ileti yollar. Hedefe giden kuralları yalnızca süper admin yazar; kuralı olan hedef silinemez. Server `hooks.slack.com` adresine 443 üzerinden çıkabilmelidir. |
| Panel adresi | boş | Panelin kullanıcıya görünen adresi (`scheme://host[:port]`), ör. `https://panel.example.com`. Alert e-postalarındaki bağlantının ve **"Şifremi unuttum" bağlantısının kökü**; isteğin `Host` başlığından türetilmez (başlık enjeksiyonuyla bağlantının saldırgan bir alan adına yöneltilmesini önler). Boşsa e-posta ile şifre sıfırlama kapalıdır. |
| Saat dilimi | boş | Kurulumun saat dilimi (IANA adı, ör. `Europe/Istanbul`; panelde aranabilir liste, ofsetiyle). **Tekrarlı bakım pencereleri** bu dilimde hesaplanır ("her gün 02:00" = bu dilimde 02:00; yaz saati geçişleri kendiliğinden izlenir) ve **alert e-postalarındaki saatler** bu dilimde, dilimin adı ve o andaki ofsetiyle yazılır ("11.10.2026 00:57:21 (Europe/Istanbul, UTC+3)"). Boşsa server sürecinin `TZ` ortam değişkeni (geçerliyse), o da yoksa UTC; container'lar varsayılan olarak UTC'dir, yani ayar boşken e-postalar eskisi gibi UTC yazar. Değişince panelin alt çubuğundaki server saati de güncellenir. Saat dilimi verisi binary'ye gömülüdür. |
| Agent sürüm politikası | en güncel `1.0.0`, en düşük boş | Panelin agent'ları "güncel / güncelleme var / desteklenmiyor" diye sınıflandırdığı sürümler (SemVer). **Elle yönetilir:** yeni bir agent yayınlanınca en güncel sürüm buradan girilir. Yalnızca bilgilendirir, hiçbir agent reddedilmez. Bkz. `docs/COMPATIBILITY.md`. |
| Saklama süreleri | metrik 30, denetim 0, çözülmüş alert 0 gün | `0` = sonsuza kadar sakla. Eski kayıtlar saatlik bir işle silinir; açık ve onaylanmış alert'ler silinmez, silinen alert'lerin bildirim geçmişi 30 gün sonra bildirim kuyruğu temizliğiyle gider. |
| Oturum süreleri | erişim 15 dk, oturum 168 saat | Erişim 1 dk – 24 saat, oturum 1 saat – 90 gün ve erişimden uzun. Değişiklik yeni girişlere uygulanır. |
| Hız sınırları | başarısız giriş 10, rapor 120 (dakikada) | Başarısız giriş/agent kimlik doğrulaması IP başına, rapor doğrulanmış push agent başına; `0` = kapalı. Şifre sıfırlama sınırları başarısız giriş sınırına bağlıdır. |
| Log seviyesi | `info` | `debug`, `info`, `warn`, `error`. Başarılı agent raporları, `/healthz` ve `/readyz` yalnızca `debug`'da loglanır. Açılış ve migration logları (veritabanı okunmadan önce) her zaman `info`'dadır. |
| Hata isteklerinde gövde | 4096 bayt | 4xx/5xx isteklerde loga yazılan istek/yanıt gövdesinin azami boyutu (en fazla 1048576); `0` = yazılmaz. |
| Log dosyası geçmişi / toplamı | 14 gün / 1024 MB | `LOG_FILE` açıksa. Sınırlar veritabanından okunana kadar açılışta hiçbir log dosyası silinmez. |
| Paket indirme | açık | Agent paketlerinin indirme ucu (Ayarlar → Agent sürümleri → Agent paketleri). Kapalıyken indirme adresleri 404 döner; paketler ve kayıtları silinmez. Bkz. "Agent paketleri". |

### E-posta ile şifre sıfırlama

Giriş sayfasındaki **Şifremi unuttum** bağlantısı çalışsın diye **e-posta kanalı açık** ve **panel adresi** girilmiş
olmalı (Ayarlar); biri eksikse özellik kapalıdır (giriş sayfası bunu kullanıcıya açıkça söyler, server nedenini log'lar).
Değişiklik yeniden başlatmadan yansır.

Akış: kullanıcı e-postasını girer → server **tek kullanımlık, 30 dakika geçerli** bir bağlantı e-postalar
(`<panel adresi>/reset-password#token=…`) → bağlantıda yeni şifre seçilir → tüm açık oturumlar kapanır ve
kullanıcıya "şifreniz değiştirildi" e-postası gider. Denetim kaydına `auth.password_reset_requested` ve `auth.password_reset` yazılır.

Güvenlik: yanıt hesabın var olup olmadığını sızdırmaz (her geçerli biçimli e-postaya aynı `204`); ham token veritabanında
**saklanmaz** (yalnızca SHA-256 özeti); kullanıcı başına yalnızca **son** bağlantı geçerlidir; token adresin `#` parçasında
taşınır (server günlüklerine/`Referer`'a girmez); istekler IP başına ve e-posta başına sınırlıdır (posta bombası önlemi);
kullanılmış/süresi dolmuş kayıtlar saatlik işle temizlenir. Kullanıcı yalnızca kendi e-posta kutusuna erişimiyle sıfırlayabilir:
**e-posta hesabı ele geçirilirse şifre de ele geçirilir**, bu yüzden yönetici hesaplarında güvenilir bir kutu kullan.

Denemek için gerçek SMTP gerekmez: `docker compose --profile mail up -d` bir **Mailpit** yakalayıcısı başlatır
(e-postalar iletilmez, `http://localhost:8025` gelen kutusunda görünür). Panelde Bildirim → Kanallar'nda sunucu
`mailpit`, port `1025`, gönderen `healthbeat@localhost` girip kanalı aç ve "Deneme gönder" ile dene; Ayarlar → Panel
adresi'ne `https://localhost` yaz. Yeniden başlatma gerekmez.

**Alert e-postaları kalıcı bir kuyruktan gönderilir:** metrik alma (push/pull) yolunu bloklamazlar; alert değişikliğiyle
aynı transaction'da `notification_outbox`'a **alıcı başına bir satır** yazılır (her alıcı ayrı ileti alır, alıcılar
birbirini görmez) ve arka plandaki işçi gönderir. Gönderilemeyen satır geri çekilerek yeniden denenir; server yeniden
başlasa da kaybolmaz. Bir alıcının adresi reddedilirse yalnızca onun satırı yeniden denenir. SMTP oturumu en fazla 30 sn
sürer. **Zaman aşımları:** API sunucusu okuma tarafında sıkıdır (header 10 sn, gövde 30 sn), boşta kalan bağlantıları
120 sn sonra kapatır.

### Loglama

Server logu stderr'e yazar (Docker'da `docker compose logs server`); her satırın seviyesi (`level=`) vardır. Biçim
`LOG_FORMAT` ile `text` (`key=value`) ya da `json` seçilir.

- **İstek kimliği:** her isteğe bir `X-Request-ID` verilir (istekte geçerli bir tane gelirse — ör. önündeki reverse proxy'den —
  o korunur) ve yanıt başlığında döner. O isteğin bütün log satırları `request_id=` taşır; bir kullanıcının aldığı hatayı
  logda bulmak için yanıttaki kimliği ara. İstek satırlarında ayrıca `user_id` (panel kullanıcısı), `host_id` (agent) ve
  `ip` bulunur.
- **İstek satırları:** metot, yol, durum ve süre (`duration_ms`, milisaniye; ör. `duration_ms > 500` ile yavaş istekler
  süzülür). `5xx` → `ERROR`, `4xx` → `WARN`, diğerleri `INFO`; başarılı agent raporları (`POST /api/v1/metrics`)
  ve `/healthz` yalnızca log seviyesi `debug`'dayken görünür (Ayarlar → Loglama) (150+ agent ~30 sn'de bir rapor verir).
- **Hata ayrıntısı:** hata alan isteklerde veriyle ilgili sorunlar yeniden üretmeden incelenebilsin diye `query`, izin
  listesindeki başlıklar (`req_headers`: Content-Type, User-Agent, agent sürümü vb.), istek gövdesi (`req_body`) ve
  hata yanıtı (`resp_body`) de yazılır; en fazla "hata isteklerinde gövde" ayarı kadar bayt (kesilirse `req_body_truncated=true`).
  Adında `password`, `token`, `secret` geçen alanlar `[REDACTED]` olur; `Authorization` ve `Cookie` başlıkları hiç
  yazılmaz. Gövdeler e-posta adresi gibi kişisel veri içerebilir: log erişimini buna göre sınırla ya da
  Ayarlar → Loglama'da o ayarı `0` yaparak kapat.
- **Arka plan işleri:** alert motoru, pull scheduler, offline izleyici ve retention da seviyeli ve alanlı yazar
  (`host_id`, `alert_id`, `metric` …): veritabanı hataları ve gönderilemeyen e-postalar `ERROR`, beklenen operasyonel
  durumlar (ulaşılamayan pull agent, dolan e-posta kuyruğu) `WARN`. Bir agent raporu sırasında yazılan alert motoru
  satırları o isteğin `request_id`'sini, bir pull poll'u sırasında yazılanlar `poll-…` kimliğini taşır; alert'i açan
  isteğin kimliği, e-posta daha sonra gönderilemezse o satırda da görünür.
- **Beklenmeyen hata (panic):** istek `500` ve `request_id`'li bir JSON yanıtla biter, log'a yığın iziyle
  `msg="panic recovered"` yazılır; server çalışmaya devam eder. Arka plan işleri (pull scheduler, offline izleyici,
  retention vb.) panic'lerse loglanıp birkaç saniye sonra yeniden başlatılır.

#### Kalıcı log dosyası

`LOG_FILE` ayarlıysa (Docker Compose'da varsayılan olarak açık) aynı satırlar — HTTP istek/yanıt satırları ve uygulama
satırları birlikte — o dizindeki günlük dosyalara da yazılır:

```
/var/log/healthbeat/
  server-2026-09-26.log        ← bugün (açık dosya)
  server-2026-09-25.log.gz     ← önceki günler sıkıştırılır
  server-2026-09-24.1.log.gz   ← bir gün çok büyürse aynı gün parçalara bölünür
```

- **Saklama:** bugün dahil son "log dosyası geçmişi" kadar gün (varsayılan 14) tutulur; toplam boyut "log dosyaları toplamı"nı
  (varsayılan 1024 MB) aşarsa en eski günler daha erken silinir (ikisi de Ayarlar → Loglama). Server yeniden başlarsa aynı günün dosyasına devam eder.
  Gün sınırı container saatine göredir (varsayılan UTC; log zaman damgaları da UTC).
- **Kalıcılık (Docker Compose):** dosyalar `logs` dizinindedir (`$HB_VOLUMES_DIR/logs`, varsayılan `./volumes/logs`;
  `HB_VOLUMES_DIR` boşsa `logs` volume'ü, bölüm 6): `docker compose down` / `restart` ve sürüm güncellemeleri onları silmez.
  `docker compose logs` ise container'a bağlıdır ve güncellemede sıfırlanır — geçmiş için dosyalara bak.
- **Okuma:**
  ```sh
  # bugünün dosyasında bir istek kimliği
  docker compose exec server grep 9324a487 /var/log/healthbeat/server-2026-09-26.log
  # önceki bir gün
  docker compose exec server sh -c 'zcat /var/log/healthbeat/server-2026-09-25.log.gz | grep 9324a487'
  # bütün dosyaları hosta kopyala (sonra zgrep, jq, less)
  docker compose cp server:/var/log/healthbeat ./server-logs
  ```
  `LOG_FORMAT=json` ile her satır bir JSON nesnesidir: `zcat server-*.log.gz | jq 'select(.status >= 500)'`.
- **Hostta:** `HB_VOLUMES_DIR` doluyken dosyalar zaten hostta, `volumes/logs/` altındadır (sahibi server kullanıcısı, 10001;
  okumak için `sudo`). Sahipliği her `docker compose up`'ta `init` adımı ayarlar.
- Dosyaya yazılamazsa (disk dolu, izin) server durmaz: log stdout'ta devam eder, sorun bir kez stderr'e yazılır.
- Bare-metal'de `LOG_FILE` boş varsayılandır; systemd servisi olarak çalışan server'ın logu zaten journal'dadır.
- **Panelden okuma:** bu dosyalar panelde **Sistem Araçları → Log Analiz** sekmesinde gün gün incelenir (seviye, metin,
  `request_id` ve saat süzgeçleri; günün düz metin olarak indirilmesi). İzin `system.logs.view` (varsayılan olarak yalnızca
  süper admin); bir günün açılması ve indirilmesi denetim kaydına yazılır. `LOG_FILE` boşsa sekme kapalıdır: bare-metal'de
  panelden log okumak için `LOG_FILE`'ı ayarla. Günler server'ın tarihine göre ayrılır.

### Agent paketleri

Süper admin (`agent.package.manage`) agent paketlerini (`.deb`, `.rpm`, `.tar.gz`) panelde **Ayarlar → Agent sürümleri →
Agent paketleri**'nden yükler; makineler onları agent'ların bağlandığı API adresinden indirir:

```
https://<server>:8443/agent/download/<sürüm>/<dosya>
```

- Dosyalar seçilince önce bir liste açılır: her dosyanın sürümü ve mimarisi orada seçilir (dosya adından okunabiliyorsa
  dolu gelir, her durumda değiştirilebilir). Biçim (.deb, .rpm, .tar.gz) dosyanın içeriğinden anlaşılır; başka dosyalar
  yüklenmez. Dosya başına en fazla 50 MB.
- Server paketi, yüklenen ad ne olursa olsun release adıyla saklar ve sunar (`healthbeat-agent_1.1.0_amd64.deb`,
  `healthbeat-agent-1.1.0-1.x86_64.rpm`, `healthbeat-agent_1.1.0_linux_amd64.tar.gz`; önsürümde `.deb`/`.rpm` adı
  `1.2.0~rc.1`); yüklenen ad paketin ayrıntısında görünür. Bir sürümün aynı mimari ve biçimden tek paketi olur: yerine
  yenisini koymak için önce eskisi silinir.
- İndirme ucu giriş istemez. Kaynak IP başına dakikada 30 istek sınırı vardır; yarıda kalan indirme `Range` ile sürer.
  Her indirme IP adresi ve `User-Agent` ile kaydedilir (panelde paketin ayrıntısında); kayıtlar denetim kaydının saklama
  süresiyle temizlenir, paketin indirme sayacı kalır.
- Panel adresi kopyalarken API adresini `API_BASE_URL`'den, o boşsa panelin alan adı ve `HB_API_PORT`'tan kurar.
  Makineler server'a farklı bir adla bağlanıyorsa adresin başı ona göre değiştirilir.
- İndirme panelden kapatılabilir (bölüm 2.1, "Paket indirme"); `AGENT_PACKAGES_DIR` boşsa yükleme ve indirme kapalıdır.
- Makinede kurulum: `docs/DISTRIBUTION.md` bölüm 4.5.

### Agent ve panel portları

Docker Compose kurulumunda server iki port dinler:

| Port | Erişim | Sunduğu |
| --- | --- | --- |
| `8443` (`HB_API_PORT`) | dışarıya açık | `POST /api/v1/metrics`, `GET /agent/download/…`, `/healthz`, `/readyz`; diğer her adres `404` |
| `8444` | yalnızca Docker'ın iç ağı, yayınlanmaz | API'nin tamamı; panel container'ı `/api/` isteklerini buraya iletir |

Tarayıcı API'ye panel portundan ulaşır; bu yüzden panel portuna konan bir erişim kısıtı (ör. yalnızca belirli IP'ler)
panel API'lerini de kapsar. Agent'ların adresi ve portu değişmez.

- **8444'ü yayınlama:** `ports`'a eklenirse ayrımın anlamı kalmaz.
- **`.env`'de `API_PROXY_URL=https://server:8443` varsa sil** (ya da `8444` yap); kalırsa panel `404` alır.
- **API'yi doğrudan kullanan betikler** panel adresini kullanmalı (`https://<panel>/api/v1/…`).
- **Panel ayrı alan adındaysa** (`API_BASE_URL` dolu, bölüm 4) tarayıcı API portuna doğrudan gider; panel API'leri orada
  açık kalır (`PUBLIC_PANEL_API` kendiliğinden `true`).
- **Eski sürüme dönerken** `docker-compose.yml`'ın da eskisini kullan: eski server `8444`'ü dinlemez.
- Açılış logu her portun ne sunduğunu yazar: `HealthBeat server listening (TLS) addr=:8443 serves="agents only"`.
- **Docker'sız kurulumda** `PANEL_HTTP_ADDR=127.0.0.1:8444` ver ve panelin proxy'sini ona yönlendir.

Panel portunu hostun `ufw`'siyle kısıtlıyorsan dışarıdan dene: Docker'ın yayınladığı portlar `ufw` kurallarından
geçmeyebilir.

### Hız sınırları ve istemci IP'si

Rate limiter süreç içidir: birden fazla server kopyası çalıştırırsan her biri kendi sayacını tutar.

| Sınır | Neyi sayar | Kime göre | Varsayılan |
| --- | --- | --- | --- |
| Giriş (IP) | Başarısız giriş, oturum yenileme, şifre değiştirme | İstemci IP'si | 10 hak, dakikada 10 dolar (panelden değişir) |
| Giriş (hesap) | Başarısız giriş | E-posta | 30 hak, dakikada 2 dolar |
| Agent kimliği | Hatalı sunucu kimliği ya da token | İstemci IP'si | Giriş (IP) ile aynı |
| Agent raporu | Doğrulanmış raporlar | Sunucu | 20 hak, dakikada 120 dolar (panelden değişir) |

- **IPv6'da "IP" bir /64 ağıdır:** tek bir bağlantı genellikle ağın tamamını kullanabildiği için adres başına saymak bir şey
  sınırlamazdı. Denetim kaydı tam adresi yazar.
- **Hak denemeden önce alınır, başarılıysa geri verilir.** Aynı anda gönderilen istekler sınırı aşamaz, başarılı girişler
  hakkı harcamaz.
- **Hesap sınırı kilit değildir.** Son 30 günde o hesaba başarıyla girilmiş bir ağ ondan etkilenmez; böylece bilerek
  hatalı deneyen biri hesabın sahibini dışarıda bırakamaz. Yeni bir ağdan girmesi gereken kullanıcı şifresini e-postayla
  sıfırlayınca sınır da sıfırlanır.
- **Token'ı doğru olan agent, aynı adresteki bozuk agent'lardan etkilenmez:** agent kimliği sınırı yalnızca hatalı isteklere
  uygulanır.

```mermaid
flowchart TD
    G[Giriş isteği] --> IP{Bu IP'nin<br/>hakkı var mı?}
    IP -- hayır --> D[429, şifreye bakılmaz]
    IP -- evet, hak alınır --> H{Bu hesabın<br/>hakkı var mı?}
    H -- evet, hak alınır --> S{Şifre doğru mu?}
    H -- hayır --> B{Hesaba bu ağdan<br/>son 30 günde girilmiş mi?}
    B -- hayır --> D
    B -- evet --> S
    S -- hayır --> F[401, alınan haklar yanar]
    S -- evet --> O[Oturum açılır, haklar geri verilir]
```

Giriş ve şifre sıfırlama sınırları **istemci IP'si** başına sayılır; denetim kaydı da bu IP'yi yazar.
İstemci IP'si normalde TCP eşidir. Server bir reverse proxy'nin arkasındaysa eş proxy'nin kendisidir — Docker Compose'da
panel `/api/`'yi server'a proxy'lediği için bütün panel kullanıcıları tek IP (panel container'ı) görünürdü ve tek bir
kişinin hatalı girişleri herkesi kilitlerdi. Bu yüzden `TRUSTED_PROXIES`'teki proxy'lerden gelen isteklerde istemci IP'si
`X-Forwarded-For`'dan okunur: başlık **sağdan sola** okunur ve güvenilir proxy olmayan ilk adres alınır. Başlığa başka
hiç kimseden güvenilmez — aksi halde server'a doğrudan bağlanan biri her istekte başka bir sahte IP yazarak sınırları
atlatırdı. Push agent'lar server'a doğrudan bağlandığı için onlar için her zaman TCP eşi kullanılır.

Compose'da varsayılan `TRUSTED_PROXIES=panel`'dir (docker adı; panel server'dan sonra açıldığı için açılışta çözülemez,
2 sn'de bir yeniden denenir; container yeniden oluşup IP'si değişirse yeni adresten gelen ilk istek yeniden çözümü tetikler.
Ad çözülene kadar panelden gelen istekler panelin IP'siyle sayılır — güvenli taraf). Docker ağının tamamına
güvenilmez, çünkü host'tan (ve bazı kurulumlarda dışarıdan) gelen bağlantılar ağ geçidi adresiyle görünebilir. Server'ın
önüne kendi reverse proxy'ni koyarsan (yük dengeleyici vb.) onun adresini ekle ve proxy'nin `X-Forwarded-For`'u **ezdiğinden
ya da sonuna eklediğinden** emin ol (panelin nginx'i `$remote_addr` ile ezer). Açılışta log, hangi proxy'lere güvenildiğini
(`client IPs: …`) ve host adlarının çözüldüğü adresleri (`msg="trusted proxy resolved" proxy=panel addrs=[…]`) yazar.

### Veritabanı

- **PostgreSQL ≥ 15 gerekir** (şema `UNIQUE NULLS NOT DISTINCT` ve `ON DELETE SET NULL (sütun)` kullanır).
  Şemanın tamamı: [docs/VERITABANI.md](VERITABANI.md).
- Metrik uç noktası (`GET /hosts/:id/metrics`) aralıktaki her ham örneği olduğu gibi döner; çok geniş aralıklı/çok
  örnekli istekler yanıtı büyütür. `points=N` (2–5000) verilirse en çok N nokta döner: aralık zaman dilimlerine bölünür ve
  her dilimin en düşük ve en yüksek değerleri alınır (ortalama yok, kısa tepe noktaları kaybolmaz; ağ hata ve düşen paket
  sayaçları toplanır). Panelin geçmiş grafikleri bunu kullanır; örnek sayısı N'i aşmayan aralık yine hamdır. Server
  satırları gruplar hâlinde okur; geniş aralık server belleğini büyütmez. Anlık
  durum için `GET /hosts/:id/metrics/latest` yalnızca en son ham örneği döner (hiç yoksa `204`). Docker container'ları için yalnızca **son durum**
  saklanır (geçmiş tutulmaz).
- Kullanıcı e-postaları küçük harfe normalize edilir (veritabanı kısıtı da bunu zorlar).
- **Bağlantı havuzu:** varsayılan üst sınır 4 ile CPU sayısından büyüğüdür. Her agent raporu birkaç sorgu çalıştırır ve
  pull modunda raporu vadesi gelen her sunucu aynı anda sorgulanır; küçük bir makinede çok sayıda pull agent varsa
  sorgular havuz için sıraya girer. `DB_MAX_CONNS` ile artır (PostgreSQL'in `max_connections`'ını, varsayılan `100`,
  aşmamalı).

### Kapasite ve disk

Disk ihtiyacını sunucu sayısı, rapor aralığı ve metrik saklama süresi (Ayarlar → Veri saklama) belirler. Bir rapor
veritabanında yaklaşık 1,4–2,1 KB yer tutar (disk, ağ arayüzü ve container sayısına göre değişir). 30 saniyelik aralık ve
30 günlük saklama ile yalnızca metrikler:

| Sunucu | Yaklaşık disk |
| --- | --- |
| 10 | 1,2–1,9 GB |
| 100 | 12–19 GB |
| 500 | 60–93 GB |
| 1000 | 120–185 GB |

Aralığı 60 saniyeye çıkarmak ya da saklama süresini yarıya indirmek ihtiyacı yarıya düşürür. Yedekler, WAL ve büyüme için
ayrıca pay bırak.

İşlemci ve bellek genellikle sınır değildir. Server 2 CPU / 1 GB, PostgreSQL 2 CPU / 2 GB ile sınırlanmış bir denemede
(aynı makinede, ağ gecikmesi olmadan, 30 saniyelik aralıkla) 5000 sunucunun raporları hatasız ve %99'u 50 ms'nin altında
alındı; server en çok 272 MB bellek kullandı. Bu bir garanti değil, büyüklük fikridir: asıl kurulumda yavaş disk ve ağ
sonucu değiştirir.

### Sağlık uçları

- `GET /healthz`: süreç ayakta mı. Veritabanına bakmaz; container sağlık kontrolü (`server/Dockerfile`) bunu kullanır,
  çünkü veritabanı düştüğünde server'ı yeniden başlatmak bir şey düzeltmez. Kontrolü binary'nin kendisi yapar:
  `healthbeat-server healthcheck`, `HTTP_ADDR`'deki porta container'ın içinden bağlanır, 200 alırsa 0 ile çıkar.
- `GET /readyz`: istek karşılamaya hazır mı. Veritabanına ping atar (2 sn): ulaşılabiliyorsa `200 {"status":"ok"}`,
  değilse `503` ve `code: database_unavailable`. Yük dengeleyici ya da orkestratörün trafik yönlendirme denetimi içindir.
  İkisi de kimlik doğrulama istemez.

### Veritabanı migration'ları

Migration dosyaları `server/migrations/` altındadır (`NNNNNN_ad.up.sql` / `.down.sql`) ve **server
binary'sine gömülüdür** — ayrıca dosya dağıtmana gerek yok. **Server açılırken bekleyen migration'ları
kendisi uygular** (`AUTO_MIGRATE`, varsayılan `true`).

- Her migration **kendi işleminde** çalışır; geçmiş kaydıyla birlikte commit olur. Bir hata olursa o
  migration'dan **hiçbir şey kalmaz** ve server açılmaz; dosyayı düzeltip yeniden başlatmak yeterli.
- **Birden çok kopya aynı anda açılabilir:** PostgreSQL advisory lock'u sayesinde her migration tam bir kez
  çalışır (birden çok server'ın aynı anda açıldığı denemede her migration tek bir server tarafından uygulanır).
- Geçmiş `healthbeat_migrations` tablosundadır (sürüm, ad, **checksum**, zaman).
- **Uygulanmış bir migration'ı asla düzenleme** — server checksum uyuşmazlığında açılmaz. Değişiklik için
  yeni, bir sonraki numaralı bir dosya ekle. Uygulanmış en yüksek sürümden **küçük** numaralı bekleyen
  bir migration da (dal birleştirme hatası) ve veritabanı, binary'nin bilmediği migration'lara sahipse
  (yani **eski bir sürümü yeni bir şemada** çalıştırmak) da reddedilir.
- `AUTO_MIGRATE=false` ile server hiçbir şey uygulamaz ama **şema geride ise açılmayı reddeder**;
  o zaman migration'ları kendin uygula.

Komutlar (yalnızca `DATABASE_URL` gerekir; `.env` de okunur):

```sh
healthbeat-server migrate status         # her migration: applied <zaman> / pending
healthbeat-server migrate up             # bekleyenleri uygula
healthbeat-server migrate baseline <N>   # elle kurulmuş bir veritabanını benimse (aşağıya bak)
```

**Elle kurulmuş bir veritabanını benimseme (nadiren gerekir):** tabloları olan ama migration geçmişi olmayan bir
veritabanı **asla boş sanılmaz** (`CREATE TABLE`'ları canlı veri üstünde yeniden çalıştırmak felaket olurdu); server ve
`migrate up` açık bir hata verip durur. Şemanın hangi sürümde olduğunu belirledikten sonra
`healthbeat-server migrate baseline <N>` o sürüme kadarkileri "uygulanmış" diye **kaydeder, hiçbirini çalıştırmaz**. Yanlış sürüm
verirsen server olmayan bir şemayı var sanır: önce kontrol et (ör. yeni bir veritabanına tüm migration'ları uygulayıp
`pg_dump --schema-only` çıktısını karşılaştır).

**Geri alma otomatik değildir.** `.down.sql` dosyaları elle (`psql -f`) çalıştırılır ve ardından geçmişten
o sürümün satırı silinmelidir (`DELETE FROM healthbeat_migrations WHERE version = N`).

**İlk yönetici:** migration'lar hiçbir hesap eklemez. İlk açılışta `BOOTSTRAP_ADMIN_EMAIL` /
`BOOTSTRAP_ADMIN_PASSWORD` ile ilk süper admini oluştur; panele bu şifreyle girince **yeni bir şifre belirlemen istenir**
ve önceki oturumlar kapanır. İlk girişten sonra bu iki değişkeni silebilirsin.

Şifre politikası her yerde aynı: **en az 12 karakter, en çok 72 bayt** (bcrypt sınırı).

## 3. TLS

### Geliştirme
Kendinden imzalı sertifika: `openssl req -x509 -newkey rsa:2048 -nodes -keyout key.pem -out cert.pem -days 365 -subj "/CN=localhost"`.
Agent'larda `insecure_skip_verify: true` gerekir.

### Üretim (Let's Encrypt)

```sh
# API'nin alan adı için (80. porta erişim gerekir; yoksa DNS-01 kullan)
certbot certonly --standalone -d api.example.com
```

```sh
TLS_CERT_FILE=/etc/letsencrypt/live/api.example.com/fullchain.pem
TLS_KEY_FILE=/etc/letsencrypt/live/api.example.com/privkey.pem
```

- Server bu dosyaları **başlangıçta doğrular** (bozuksa açılmaz) ve sonrasında yaklaşık
  **dakikada bir** değişiklik olup olmadığına bakar. certbot yenilediğinde (~60 günde bir)
  yeni sertifika **yeniden başlatma olmadan** kullanılmaya başlar. Yeni dosyalar bozuksa
  eskisi sunulmaya devam eder ve log'a yazılır (`tls: certificate files changed but cannot be loaded`).
- `privkey.pem` varsayılan olarak yalnızca root tarafından okunabilir. Server'ı root
  olmayan bir kullanıcıyla çalıştırıyorsan, bir certbot `--deploy-hook`'u ile dosyaları
  server kullanıcısının okuyabileceği bir dizine kopyala ve `TLS_*_FILE`'ı oraya yönlendir.
- Halka açık bir CA sertifikasıyla agent'lar sertifikayı **normal şekilde
  doğrular**: `insecure_skip_verify` alanını `false` bırak (sistem kök sertifikaları
  kullanılır).

### Özel (kurum içi) CA

Sertifikalarını kendi CA'n imzalıyorsa, doğrulamayı kapatmana gerek yok:

- **Push agent → server:** agent yapılandırmasında `ca_cert_file` (PEM). Verildiğinde **yalnızca o CA**
  güvenilir (`curl --cacert` gibi; sistem kökleri değil) ve sertifikanın **adresi de doğrulanır** — server
  sertifikası, agent'ın `server_url`'deki host'u için geçerli olmalı (DNS ya da IP SAN). Kurulum script'iyle:
  `install.sh install --mode push … --ca-cert /yol/ca.crt` (CA'yı `/etc/healthbeat/ca.pem`'e koyar).
  `ca_cert_file`, `insecure_skip_verify` ile birlikte verilemez (çelişkili); pull modunda anlamsızdır.
- **Server → pull agent:** server'da `PULL_CA_CERT_FILE` (PEM). Verildiğinde scheduler her poll'da agent'ın
  sertifikasını bu CA'ya karşı doğrular. **Agent'lar IP ile poll edildiği için** her agent sertifikası, o
  agent'ın IP adresini **IP SAN** olarak içermelidir (`subjectAltName=IP:10.0.0.5`); süresi dolmuş, başka CA'dan
  gelen ya da başka bir IP için düzenlenmiş sertifikalar reddedilir ve **paylaşılan secret o agent'a
  gönderilmez**. Agent sertifikasını kurulumda `--tls-cert/--tls-key` ile ver.
- Dosyalar açılışta doğrulanır: yol yanlışsa ya da dosyada PEM sertifika yoksa server/agent **açılmaz**
  (yazım hatası doğrulamayı sessizce kapatmasın diye).
- `PULL_CA_CERT_FILE` verilmezse pull agent sertifikaları **doğrulanmaz** (bu geriye dönük uyumlu varsayılan;
  kendinden imzalı pull kurulumları çalışmaya devam eder). Bu durumda kimlik doğrulama paylaşılan secret +
  agent tarafındaki IP izin listesiyle yapılır ve server açılışta bunu log'a yazar;
  panel de pull sunucusu eklerken ve sunucunun bağlantı ayarlarında uyarır (ağa girebilen biri secret'ı ele geçirebilir).

Örnek (openssl ile bir agent sertifikası):

```sh
openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -subj /CN=agent-10.0.0.5 \
        -keyout agent.key -out agent.csr
openssl x509 -req -in agent.csr -CA ca.crt -CAkey ca.key -CAcreateserial -days 365 -out agent.crt \
        -extfile <(printf 'subjectAltName=IP:10.0.0.5\nextendedKeyUsage=serverAuth\n')
```

### Bilinen TLS sınırlamaları
- **Pull doğrulaması opt-in:** `PULL_CA_CERT_FILE` yoksa scheduler agent sertifikalarını doğrulamaz (yukarıya bak).
- **CA rotasyonu/CRL/OCSP yok:** iptal edilmiş sertifikalar için sertifika iptal listesi denetlenmez; CA'yı
  değiştirmek dosyayı güncelleyip server/agent'ı yeniden başlatmayı gerektirir.
- mTLS yok (PROMPT: v2+).

## 4. Panel — ayrı static host

Panel bir SPA'dır (`server/panel/`, React + Vite). Build çıktısı (`server/panel/dist`) her yerde servis
edilebilir; tek gereksinim **SPA fallback**'idir (bilinmeyen yolların `index.html`'e
düşmesi — `/alerts` gibi istemci tarafı (SPA) route'lar için).

### Yapılandırma: API adresi çalışma zamanında

API adresi bundle'a gömülmez; `config.js` dosyasından okunur (`server/panel/public/config.js`):

```js
window.HEALTHBEAT_CONFIG = { apiBaseUrl: 'https://api.example.com' }
```

Böylece **aynı build her ortamda** kullanılır. `apiBaseUrl` boşsa istekler aynı origin'e
gider (Vite dev proxy'si böyle çalışır).

### Docker ile

Panel kendi TLS'ini kendi sonlandırır — `/certs/cert.pem` + `/certs/key.pem` okur, tıpkı server gibi
(bölüm 6, "Kendi sertifikanı kullanmak"). Compose kullanıyorsan bu, server'la **aynı** `certs`
dizinidir (bölüm 6); panel'i tek başına çalıştırıyorsan kendi sertifika çiftini mount et:

```sh
cd server/panel
docker build -t healthbeat-panel .
docker run -p 443:8443 -v /yol/certs:/certs:ro -e API_BASE_URL=https://api.example.com healthbeat-panel
```

Container açılışta `API_BASE_URL`'i **doğrular** (yalnızca `https://host[:port]` /
`http://host[:port]`; path, tırnak, boşluk `;` reddedilir ve container başlamaz), sonra
`config.js`'i yazar ve aynı değeri CSP başlığına koyar. nginx yapılandırması
`server/panel/deploy/nginx.conf.template` içindedir:

- SPA fallback, `/assets/` için 1 yıl cache (dosya adları içerik hash'li), `index.html` ve
  `config.js` için cache yok.
- Güvenlik başlıkları: **CSP** (`script-src 'self'`; `connect-src` yalnızca kendisi + API),
  `X-Frame-Options: DENY`, `nosniff`, `Referrer-Policy`, HSTS. Panel token'larını
  `localStorage`'da tuttuğu için (bilinen v1 trade-off'u) script enjeksiyonuna karşı asıl
  savunma bu CSP'dir.
- Container yalnızca **HTTPS (8443, dışarıya istediğin porttan yayınlarsın)** dinler; düz HTTP hiç
  sunulmaz. `/certs`'te sertifika yoksa nginx açılmayı reddeder — bilerek: yarım bir yapılandırmayla
  sessizce HTTP'ye düşmek yerine.
- `/certs/cert.pem`+`key.pem` değişince (yıllık rotasyon gibi) nginx bunu **kendiliğinden algılamaz**
  (server'ın Go tarafındaki hot-reload'unun aksine); container'ı yeniden başlat.

### Docker'sız
`npm ci && npm run build`, ardından `dist/` içeriğini kendi TLS'ini sonlandıran bir static
host'a koy, `config.js`'i elle düzenle ve SPA fallback'i aç (nginx: `try_files $uri /index.html;`).
CSP'yi kendi host'unda da uygulamanı öneririz (`deploy/nginx.conf.template`'e bak).

### Server tarafı: CORS
Panelin origin'ini server'a bildir:

```sh
CORS_ALLOWED_ORIGINS=https://panel.example.com
```

Yalnızca listedeki origin'lere CORS başlıkları verilir (izin verilen istekler: `GET, POST,
PUT, DELETE`; başlıklar: `Authorization, Content-Type`). Kimlik doğrulama `Authorization`
başlığıyla yapıldığı için `Allow-Credentials` kullanılmaz. Push/pull agent'lar tarayıcı
olmadığından CORS'tan etkilenmez.

## 5. Üretim kontrol listesi

- [ ] `JWT_*_SECRET`, `SECRETS_ENCRYPTION_KEY` rastgele üretildi ve **güvenli yerde yedeklendi**
- [ ] İlk süper admin `BOOTSTRAP_ADMIN_*` ile oluşturuldu, şifresi ilk girişte değiştirildi ve `BOOTSTRAP_ADMIN_*` ortamdan kaldırıldı
- [ ] `DATABASE_URL` TLS kullanıyor, veritabanı yedekleniyor (migration'lardan önce de yedek al: bir migration veri dönüştürebilir)
- [ ] Birden çok kopya ve otomatik migration kullanılacaksa `AUTO_MIGRATE` kararı verildi (ör. üretimde `false` + dağıtım adımında `migrate up`)
- [ ] API için CA imzalı sertifika + otomatik yenileme (certbot) kurulu
- [ ] `CORS_ALLOWED_ORIGINS` yalnızca panel origin'ini içeriyor
- [ ] Server bir proxy arkasındaysa `TRUSTED_PROXIES` yalnızca o proxy'yi içeriyor; iki farklı istemciden giriş yapılıp
      denetim kaydında (`/audit`) iki farklı IP görüldü
- [ ] Panel gerçek bir sertifika sunuyor (kendinden imzalı değil) — bkz. bölüm 6, "Kendi sertifikanı kullanmak"
- [ ] Bildirim → Kanallar'nda e-posta kanalı kuruldu, "Deneme gönder" ile doğrulandı ve kanal açıldı
- [ ] Bildirim → Kişiler'e alert'leri alacak sistem kişileri (ya da ortak adresler) eklendi, Bildirim kuralları → Sistem'de
      onlara kural yazıldı (alt çubuktaki uyarı şeridi kalmadı) ve bir test alert'iyle e-postanın gittiği görüldü
- [ ] Ayarlar → Saat dilimi seçildi (bakım pencereleri ve e-postalardaki saatler için; alt çubuktaki server saati doğru)
- [ ] Ayarlar → Panel adresi girildi; "Şifremi unuttum" bir hesapla uçtan uca denendi
- [ ] `.env`'de 2.0.0'da taşınan eski değişken kalmadı (açılış logunda `is no longer read` uyarısı yok)
- [ ] Agent'lar `insecure_skip_verify: false` ile bağlanıyor (özel CA kullanıyorsan `ca_cert_file` ile)
- [ ] Metrikler için yeterli disk ayrıldı (bölüm 2, "Kapasite ve disk")
- [ ] Pull agent kullanılıyorsa `PULL_CA_CERT_FILE` kararı verildi (agent sertifikalarında IP SAN'ı unutma)

## 6. Docker Compose (tek komutla kurulum)

> **Yayınlanmış bir sürümü kurmak** için kaynak kod gerekmez: GitHub Release'teki **kurulum paketi**
> (`healthbeat-server_X.Y.Z.tar.gz`; compose dosyası, sürümü dolu `.env.example`, `init-env.sh`, `KURULUM.md`) yeterlidir.
> Kurulum, güncelleme ve geri alma (veritabanı yedeği dahil): [docs/DISTRIBUTION.md](DISTRIBUTION.md#8-server-dağıtımı).
> Aşağıdaki komutlar depodan (kaynak koddan) çalışır: yayınlanmış imajlar için `.env`'ye `HB_REGISTRY=ghcr.io/<sahip>` ve
> `HB_VERSION=X.Y.Z` ekle; yerelde derlemek için ikisini boş bırak.

Yukarıdaki bölümler server ve panel'i ayrı ayrı, elle dağıtmayı anlatır. Tek makinede hızlı
kurulum (ya da küçük bir üretim) için proje kökündeki `docker-compose.yml`, PostgreSQL + API
server + panel'i tek komutla ayağa kaldırır. **Docker Compose v2.18 ya da üstü** gerekir (dosya iç içe değişken
kullanır; eski sürümler `invalid interpolation format` deyip hiçbir şey başlatmaz).

```sh
./deploy/init-env.sh        # .env üretir (rastgele sırlar); yalnızca bir kez
docker compose up -d --build
```

- **Panel:** `https://localhost` (`HB_PANEL_PORT`, varsayılan `443`) · **API:** `https://localhost:8443` (`HB_API_PORT`, agent'lar buraya bağlanır). İkisi de aynı sertifikayı sunar; kendi sertifikan yoksa kendinden imzalıdır ve tarayıcı ilk seferde bir güven uyarısı gösterir (aşağıdaki "Kendi sertifikanı kullanmak").
- **`docker-compose.yml`'ı düzenlemen gerekmez:** portlar, adresler ve dizinler `.env`'den gelir. Port satırlarındaki sağ
  taraf (`:8443`) container'ın içidir, değiştirme. API portu yalnızca agent'lara hizmet eder; panel server'a iç ağdan
  bağlanır (bölüm 2, "Agent ve panel portları"). Dışarıya açılan portu `HB_PANEL_PORT` / `HB_API_PORT` belirler.
- `init-env.sh` var olan bir `.env`'e **dokunmaz** — sırları yeniden üretmek istersen dosyayı
  sil ve yeniden çalıştır (bu, saklı pull secret'ları ve mevcut oturumları geçersiz kılar).
- Çıktıdaki geçici admin şifresi yalnızca o an gösterilir (`.env`'de `BOOTSTRAP_ADMIN_PASSWORD`
  olarak da durur); ilk girişte yeni şifre belirlemen istenir.
- **İlk girişten sonra:** Bildirim → Kanallar'da e-posta (SMTP) ayarını gir, "Deneme gönder" ile doğrula ve kanalı aç;
  Bildirim → Kişiler'e alert'leri alacak sistem kişilerini ekle ve Bildirim kuralları → Sistem'de onlara kural yaz;
  Ayarlar'da Panel adresi'ni yaz ("Şifremi unuttum" ve e-postalardaki bağlantılar için). Bunlar yapılana kadar panelin üstünde "alert bildirimleri kimseye gitmiyor" uyarısı
  görünür (bölüm 2.1).

**Servisler:**

| Servis | Ne yapar |
| --- | --- |
| `db` | PostgreSQL 16, `pgdata` dizininde. Kendi dizinini kendisi hazırlar; `init`'i **beklemez** (sertifika sorunu veritabanını durdurmaz, yedek/geri yükleme için yalnızca `db` kaldırılabilir). |
| `init` | Her `up`'ta root olarak bir kez çalışıp çıkar (`deploy/init/init.sh`). `certs`: sertifika yoksa `HB_TLS_HOSTS` için kendinden imzalı bir çift üretir; varsa denetler (çift tam mı, anahtar şifresiz mi, sertifikayla eşleşiyor mu) ve sahipliği/izinleri server'ın okuyacağı hale getirir (`10001`, anahtar `640`). Kullanılamayan bir çiftte açık bir hatayla durur, server başlamaz; süresi dolmuş/dolmak üzere olan sertifika yalnızca uyarıdır. `logs` ve `agent-packages`: sahibini server kullanıcısı yapar. 2.1.x'e kadar adı `certs-init`'ti. |
| `server` | API server; `db` sağlıklı ve `init` başarıyla bitince başlar. |
| `panel` | Panel; kendi TLS'ini `certs` dizininden (server'la aynı sertifika) sonlandırır. `API_PROXY_URL=https://server:8444` ile panel `/api/` isteklerini server'a **kendi origin'inden** proxy'ler (CORS ve sertifika onayı gerekmez — bkz. `server/panel/deploy/docker-entrypoint.d/15-healthbeat-config.sh`). Panel ile API'yi ayrı alan adlarında sunacaksan `.env`'de `API_PROXY_URL=` (boş) yap, `API_BASE_URL` ve `CORS_ALLOWED_ORIGINS` ver (bölüm 4). |

**Kalıcı veriler** `.env`'deki `HB_VOLUMES_DIR`'in altındadır (`init-env.sh`'ın ürettiği `.env`'de `./volumes`, yani
proje dizininde; mutlak yol da olur):

```
volumes/
  pgdata/   PostgreSQL veri dizini: tüm kullanıcılar, sunucular, metrikler, alert'ler (sahibi postgres, 70)
  certs/    cert.pem + key.pem (+ isteğe bağlı ca.pem): server VE panelin sunduğu tek sertifika çifti
  logs/     server'ın kalıcı log dosyaları (bölüm 2 "Loglama")
  agent-packages/  panelden yüklenen agent paketleri (bölüm 2 "Agent paketleri")
```

- Dizinler yoksa oluşturulur; sahiplik ve izinleri `init` ve postgres imajı ayarlar — elle `chown` gerekmez. Docker'ın
  oluşturduğu dizinler `root`'a ait olduğundan içlerine dosya koymak/silmek için `sudo` gerekir.
- `docker compose down` dizinlere dokunmaz. `HB_VOLUMES_DIR` **boşsa** (2.1.x ve öncesinin varsayılanı, eski `.env`'ler)
  aynı dizinler Docker'ın adlandırılmış volume'leridir (`<proje>_pgdata`, …); onları yalnızca `docker compose down -v` siler.
- `HB_VOLUMES_DIR`'i kurulumdan sonra değiştirmek verileri **taşımaz**: yeni dizinde boş bir veritabanıyla açılır. Taşımak
  için önce yedek al, `docker compose down`, eski yerin içeriğini sahiplik korunarak kopyala (`sudo cp -a`), sonra değeri
  değiştirip `up -d` (adlandırılmış volume'ün yeri: `docker volume inspect <proje>_pgdata`).

**Panel her zaman HTTPS'tir**, kendinden imzalı ya da gerçek bir sertifikayla — hiçbir zaman düz HTTP
sunmaz, bu yüzden `HB_PANEL_BIND` varsayılanı `0.0.0.0`'dır. Gerçek sertifikan yoksa tarayıcı kendinden
imzalı olana bir kez güven uyarısı gösterir; bağlantı yine de uçtan uca şifrelidir.

**Kendi sertifikanı kullanmak** (önerilir — nereden geldiği bu projenin ilgi alanı dışında: satın alınmış,
müşterinin verdiği, bir CA'ya imzalattığın, fark etmez): `cert.pem` (PEM, **tam zincir**: önce sunucu sertifikası, sonra ara
sertifikalar) ve `key.pem`'i (PEM, **şifresiz**) `$HB_VOLUMES_DIR/certs/` içine koy ve `docker compose up -d` çalıştır.
Sertifika, tarayıcıların ve agent'ların bağlanacağı adresi (DNS ya da IP SAN) içermeli. **Server ve panel aynı çifti okur.**

```sh
sudo mkdir -p volumes/certs
sudo cp /yol/fullchain.pem volumes/certs/cert.pem
sudo cp /yol/privkey.pem   volumes/certs/key.pem
docker compose up -d        # init denetler ve sahipliği düzeltir; sorun varsa: docker compose logs init
```

- İlk kurulumda dosyaları **ilk `up`'tan önce** koyarsan kendinden imzalı sertifika hiç üretilmez. Sonradan koyarsan
  üretilmiş olanın yerine geçer.
- **Yenileme:** aynı iki dosyayı değiştir, `docker compose up -d` (init sahipliği yeniden düzeltir; server yeni sertifikayı
  yeniden başlamadan, yaklaşık bir dakika içinde kullanır), ardından `docker compose restart panel` (nginx kendiliğinden
  algılamaz). certbot kullanıyorsan bu üç adımı bir `--deploy-hook`'a koy.
- **Kendinden imzalı sertifika** `HB_TLS_HOSTS`'taki adresler için üretilir (virgülle ayrılmış DNS/IP; tarayıcının VE
  agent'ların bağlanacağı gerçek domain'i buraya ekle, ör. `HB_TLS_HOSTS=healthbeat.xxx.com`), 825 gün geçerlidir ve yalnızca
  `certs/` boşken üretilir: adresleri değiştirmek için iki dosyayı silip `docker compose up -d`. Push agent'lar onu ancak
  `--ca-cert` ile bu `cert.pem` verilirse doğrular.

**Yedekleme:** `mkdir -p -m 700 backups && (umask 077; docker compose exec -T db pg_dump -U healthbeat healthbeat > backups/backup.sql)`
(`backups/` gitignore'dadır; `pgdata/` dizinini çalışırken kopyalamak tutarlı bir yedek değildir). `.env`'deki `JWT_*`,
`SECRETS_ENCRYPTION_KEY`, `POSTGRES_PASSWORD`'ü de ayrıca güvenli bir yerde tut.

**Güncelleme:** `git pull && docker compose up -d --build --remove-orphans` — server açılışta bekleyen
migration'ları kendisi uygular (`AUTO_MIGRATE`, bölüm 2). `--remove-orphans`, adı değişen servislerin eski container'larını
temizler (ör. 2.1.x'ten gelirken `certs-init`); yoksa Compose yalnızca uyarır.

**Log'lar:** iki yerde tutulur.

| | `docker compose logs -f server` (ya da `panel`, `db`, `init`) | `logs` dizini (`LOG_FILE`, yalnızca server) |
| --- | --- | --- |
| Ne için | canlı akış, son olaylar | geçmiş: bir `request_id`'yi günler sonra bulmak |
| Sınır | servis başına `HB_DOCKER_LOG_MAX_FILE` × `HB_DOCKER_LOG_MAX_SIZE` (varsayılan 3 × 10 MB, eskiler gzip'li); dolunca en eski parça silinir | bugün dahil son 14 gün, toplam 1 GB |
| Güncelleme / `down` | container yeniden oluşturulunca **sıfırlanır** | kalır |

Seviye, biçim, hata ayrıntısı ve dosyaları okuma: bölüm 2, "Loglama".
