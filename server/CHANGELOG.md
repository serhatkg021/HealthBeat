# Server ve panel değişiklik günlüğü

Biçim [Keep a Changelog](https://keepachangelog.com/) ilkelerini izler; sürümler [SemVer](https://semver.org/)'dir.
Server ve panel **birlikte** yayınlanır ve tek sürüm numarası taşır: `server/vX.Y.Z` etiketiyle (server, panel ve
init imajları — 2.1.x'e kadar certs-init — aynı sürümle GHCR'a gider; bkz. `docs/DISTRIBUTION.md`). Agent'tan bağımsızdır: agent'ın kendi
günlüğü `agent/CHANGELOG.md`. Her sürümün başlığı `## [X.Y.Z] - YYYY-AA-GG` biçimindedir:
`scripts/release-notes.sh server X.Y.Z` release notlarını buradan çıkarır. Panel değişiklikleri "Panel:" ile başlar.
Davranışı değiştirmeyen iç düzenlemeler, bölümün sonundaki "İç değişiklikler (davranış değişmedi)" başlığında listelenir
(bkz. `CONTRIBUTING.md` §3).

## [Yayınlanmamış]

## [2.4.0] - 2026-12-28

Slack bildirimleri, kapatılabilen eşikler ve güvenlik sıkılaştırması sürümü. Migration `000011` ve `000012` (eklemeli).
Agent'lar (1.0.0, 1.1.x) olduğu gibi çalışır.

### Öne çıkanlar
- Slack: alert'ler Slack kanallarına gönderilebiliyor; kanallar bildirim kurallarında alıcı olarak seçiliyor.
- Eşikler ve durum kuralları organizasyonda ya da sunucuda kapatılabiliyor.
- API portu (8443) yalnızca agent'lara hizmet ediyor; panel API'lerine yalnızca panel portundan ulaşılıyor.
- Güvenlik: giriş sınırı, oturum yetkisi ve şifre sıfırlama düzeltmeleri; Go 1.27.5.
- Performans grafiklerinde "Son 30 gün"; uzun aralıklar tarayıcıyı kilitlemiyor.

### Güncellemeden önce
- **Yedek al.** Migration `000011` ve `000012` açılışta kendiliğinden uygulanır. 2.3.0'a yalnızca sürüm numarasını
  değiştirerek dönülemez: yedek ya da `.down.sql` gerekir (`docs/DISTRIBUTION.md` §8.3).
- **Yeni `docker-compose.yml`'i al** (kurulum paketi ya da `git checkout server/v2.4.0`): port ayrımı ve container
  kısıtlamaları onunla gelir. Eskisiyle server açılır, bu ikisi devreye girmez.
- **`.env`'e bak:** `API_PROXY_URL=https://server:8443` varsa sil, yoksa yeni compose ile panel API'ye ulaşamaz.
  2.0.0'da panele taşınan eski adları da sil (liste: `docs/DEPLOYMENT.md` §2).
- Panel API'lerini 8443'ten kullanan betikler panel adresini kullanmalı.
- Pull sunucularında `/` ile başlamayan endpoint artık sorgulanmaz: sunucuyu doğru endpoint'le yeniden ekle.
- Slack kullanılacaksa server `hooks.slack.com` adresine 443 üzerinden erişebilmeli.

### Eklendi
- Hesap başına başarısız giriş sınırı: aynı e-postaya farklı adreslerden yapılan denemeler de yavaşlatılır (30 denemeden
  sonra 30 saniyede bir). Hesaba son 30 günde girilmiş ağlar etkilenmez. Panel: Sistem Araçları → Cache Durumu'nda görünür.
- Panel: pull agent sertifikaları doğrulanmıyorsa (`PULL_CA_CERT_FILE` boş) sunucu eklerken ve pull sunucusunun bağlantı
  ayarlarında uyarı gösterilir.
- API yanıtlarında `X-Content-Type-Options` ve `Strict-Transport-Security` başlıkları.
- `SECURITY.md` (açık bildirme) ve `docs/DEPLOYMENT.md`'de kapasite ve disk tablosu.
- Panel: performans grafiklerinde "Son 30 gün" aralığı.
- Eşikler organizasyonda ve sunucuda kapatılabiliyor: üst kapsamda tanımlı bir eşik o kapsamda alert üretmez, açık alert'i
  sonraki raporda çözülür. Mount, container, disk, sensör ve servise özel eşikler çalışmaya devam eder. API: eşik uçları
  `{"off": true}` alıyor. Panel: Alert kurallarında eşik ve durum kuralı satırlarına "Kapat" düğmesi eklendi; "Devral" geri
  döndürür. Migration `000011` (eklemeli); geri dönüş `000011_threshold_off.down.sql` ya da yedekle: `.down.sql`
  kapatılmış eşikleri siler, o kapsamlar yeniden devralır.
- Slack bildirimleri: alert'ler Slack kanallarına gönderilebiliyor. Her kanal, incoming webhook adresiyle bir hedef
  olarak eklenir ve bildirim kurallarında alıcı olarak seçilir; bu kuralları yalnızca süper admin yazar. İletinin
  başlığında seviyenin ikonu, organizasyon, sunucu ve olay görünür. Webhook adresi şifreli saklanır. Server'ın
  `hooks.slack.com` adresine 443 üzerinden erişebilmesi gerekir. API: `POST` ve `DELETE /api/v1/notification-channels`.
  Panel: Bildirim → Kanallar'da Slack kartı; hedefin adı kurallarda, önizlemede, alert geçmişinde ve kuyrukta görünür.
  Migration `000012` (eklemeli); geri dönüş `000012_shared_channels.down.sql` ya da yedekle: `.down.sql` Slack
  hedeflerini ve kurallarını siler.

### Değişti
- `docker-compose.yml`: server ve panel container'ları ek Linux yetkileri olmadan çalışır, server'ın dosya sistemi salt
  okunurdur (yalnızca log ve agent paketi dizinlerine yazar). Yeni compose dosyasıyla gelir; eskisi çalışmaya devam eder.
- Yöneticinin var olan bir kullanıcıya verdiği şifre artık geçicidir: kullanıcı ilk girişte kendi şifresini seçer (yeni
  hesaplarda zaten böyleydi).
- Pull sunucusunun endpoint'i `/` ile başlamalı ve IP'si link-local ya da multicast olmamalı. **Güncellemeden önce:** `/`
  ile başlamayan bir endpoint kaydı artık sorgulanmaz (server loguna yazılır); sunucuyu doğru endpoint'le yeniden ekle.
  Agent'ın yönlendirme yanıtı izlenmez.
- Bir rapordan en çok 1000 container ve 256 disk işlenir; fazlası loglanıp atılır, rapor reddedilmez. İzlenen
  diskler (seçilen ya da kendi eşiği olan) önce tutulur.
- API portu (8443) yalnızca agent'lara hizmet ediyor; panel API'lerine yalnızca panel portundan ulaşılıyor, panel portuna
  konan erişim kısıtı onları da kapsıyor. Agent'larda değişiklik gerekmez. Yeni compose dosyasıyla gelir; eskisi
  çalışmaya devam eder. **Güncellemeden önce:** `.env`'de `API_PROXY_URL=https://server:8443` varsa sil; API'yi 8443'ten
  kullanan betikler panel adresini kullanmalı. Ayrı alan adı kurulumunda (`API_BASE_URL`) davranış aynı.
- 2.0.0'da panele taşınan 19 ortam değişkeni `docker-compose.yml`'den kaldırıldı; `.env`'de dolu kalanlar için açılışta
  artık uyarı yazılmıyor. **Güncellemeden önce:** `.env`'de kalan eski adları sil (liste: `docs/DEPLOYMENT.md` §2).
- Sunucu adı en çok 200 karakter, rapor aralığı en çok 86400 saniye (1 gün) olabilir.
- Panel: "alert bildirimleri kimseye gitmiyor" uyarısı yalnızca e-postaya değil, açık olan bütün kanallara bakıyor.
- Panel: bildirim kurallarında kapalı kanalın etiketi kısaldı; dar ekranda seviye seçimi kırpılmıyor.
- IPv6'da IP başına sınırlar /64 ağı başına sayılır. Denetim kaydı tam adresi yazmaya devam eder.

### Düzeltildi
- **Güvenlik:** başarısız giriş sınırı, aynı anda gönderilen isteklerde de uygulanıyor.
- **Güvenlik:** rolü düşürülen ya da silinen kullanıcı yetkisini hemen kaybediyor; önceden oturumunun access token'ı
  dolana kadar (varsayılan 15 dakika) eski rolüyle işlem yapabiliyordu.
- **Güvenlik:** şifre ya da e-posta değişince önceden istenmiş şifre sıfırlama bağlantısı geçersiz oluyor.
- **Güvenlik:** bir pull sunucusu kaydı ya da agent yanıtı, server'a başka adreslere istek attıramıyor.
- Server yeniden başlayınca (ör. güncellemede) ya da veritabanı kesintisinden sonra çalışan sunucular için yanlış
  "çevrimdışı" alert'i ve e-postası üretilmiyor.
- IPv6 adresli pull sunucuları sorgulanabiliyor.
- Çok geniş bir metrik aralığı istemek server belleğini doldurmuyor; yanıt grup grup yazılıyor.
- Metin alanında NUL karakteri ya da çok büyük bir aralık 500 yerine 400 döndürüyor.
- Bozuk bir istek gövdesi loglanırken kaçış içeren anahtarların değeri de maskeleniyor.
- Aynı IP adresinin arkasındaki (NAT) hatalı token'lı bir agent, sağlam agent'ların raporlarını engellemiyor.
- Agent kimliği doğrulanırken veritabanı hatası olursa 401 yerine 500 dönüyor.
- Server Go 1.27.5 ile derleniyor: Go 1.27.4 standart kütüphanesinde, server'ın çağırdığı kodu etkileyen altı güvenlik
  açığı kapandı (`govulncheck` temiz).
- İmajlar derlenirken taban imajın işletim sistemi paketleri güncelleniyor (`apk upgrade`): önceden yayımlanan imajlar,
  taban imajda düzeltmesi hazır olan açıkları taşıyabiliyordu.
- Panel: `vite` ve `es-toolkit` güncellendi (bilinen güvenlik açıkları; `npm audit` temiz).
- Panel: uzun aralıkta (7 gün ve üstü) performans grafikleri tarayıcıyı kilitlemiyor. `GET /hosts/:id/metrics` isteğe
  bağlı `points` alıyor: aralık zaman dilimlerine bölünüyor, her dilimin en düşük ve en yüksek değeri dönüyor.
- Panel: grafik aralığı hızlı değiştirilince geç gelen eski yanıt yeni aralığın verisini ezmiyor.
- Panel: üst kapsamda kapatılmış bir durum kuralı "tanımlı değil" yerine "Kapalı" ve kaynağıyla gösteriliyor.
- Panel: Alert kurallarında telefon genişliğinde düğmeler ve süre alanı yanlarındaki yazıların üstüne binmiyor.

### İç değişiklikler (davranış değişmedi)
- Hesap başına giriş sınırı testi yavaş makinelerde düşmüyor.
- Bağımlılıklar güncellendi — `jwt` 5.4.0, `x/crypto` 0.62.0 (`x/text` 0.45.0).
- Panel: bağımlılıklar güncellendi — `lucide-react` 1.95, `react-router-dom` 7.18.8, `recharts` 3.11.3,
  `@fontsource-variable/inter` 5.3.2; geliştirme araçları `typescript` 7.1.2, `oxlint` 1.99, `@vitejs/plugin-react` 6.4,
  `@types/node` 24.19.5, `@types/react` 19.3.4.

## [2.3.0] - 2026-11-29

Agent paketlerinin server'dan dağıtıldığı sürüm; Go standart kütüphanesindeki iki güvenlik açığı da kapandı. Migration
`000010` (eklemeli). Agent'lar (1.0.0, 1.1.x) olduğu gibi çalışır.

### Öne çıkanlar
- Agent paketleri: süper admin paketleri panelden yükler, makineler onları agent'ların bağlandığı API adresinden giriş
  yapmadan indirir. İndirmeler IP adresiyle kaydedilir; indirme panelden açılıp kapanır.
- Go 1.27.4: `crypto/x509` ve `net/http` açıkları kapandı.

### Güncellemeden önce
- **Yedek al.** Migration `000010` açılışta kendiliğinden uygulanır (iki yeni tablo, bir izin, bir ayar sütunu); geri
  dönüş yedekten olur.
- Agent paketleri için **yeni `docker-compose.yml`** gerekir (`agent-packages` dizini ve `AGENT_PACKAGES_DIR`): kurulum
  paketinden ya da `git checkout server/v2.3.0` ile gelir. Eski compose ile server açılır, yalnızca paket yükleme kapalı
  kalır.
- `agent-packages` dizininin sahipliğini `init` ayarlar (`HB_VOLUMES_DIR` ile de, adlandırılmış volume ile de); elle bir
  şey yapmak gerekmez.

### Eklendi
- Agent paketleri: süper admin agent paketlerini (`.deb`, `.rpm`, `.tar.gz`) panelden server'a yükler, makineler onları
  API adresinden giriş yapmadan indirir: `https://<server>:8443/agent/download/<sürüm>/<dosya>`. Sürüm ve mimari yüklerken
  seçilir, biçim dosyanın içeriğinden anlaşılır; paket release adıyla sunulur. Her indirme IP adresiyle kaydedilir ve paket
  başına sayılır; indirme panelden açılıp kapanır. Yeni izin `agent.package.manage` (süper admin), migration `000010`,
  ortam değişkeni `AGENT_PACKAGES_DIR` ve Docker Compose'da `agent-packages` dizini (`docs/DEPLOYMENT.md` bölüm 2,
  `docs/DISTRIBUTION.md` bölüm 4.5).
- Panel: Ayarlar → Agent sürümleri'nde "Agent paketleri" bölümü: yüklemeden önce dosya başına sürüm ve mimari (dosya
  adından okunabiliyorsa dolu), sürüme göre liste, indirme adresi ve SHA256, son indirmeler, silme.

### Düzeltildi
- Server Go 1.27.4 ile derleniyor: Go standart kütüphanesindeki iki güvenlik açığı kapandı — `crypto/x509`
  (GO-2026-6809, ele geçirilmiş ara sertifikalara güvenilmesi) ve `net/http` (GO-2026-6859, istek gövdesi sınırı
  aşıldığında HTTP/1 sunucusunun çökebilmesi).

### İç değişiklikler (davranış değişmedi)
- CI ve yerel lint staticcheck v0.8.2 ve govulncheck v1.9.0'a geçti; staticcheck'in geçici Go 1.27.1 ayarı kaldırıldı.
- Bağımlılıklar güncellendi — `pgx` 5.13.0, `x/crypto` 0.59.0 (`puddle` 2.2.3, `x/sync` 0.25.0, `x/text` 0.44.0).
- Panel: bağımlılıklar güncellendi — `lucide-react` 1.65, `react`/`react-dom` 19.3.1, `react-router-dom` 7.18.5,
  `oxlint` 1.90, `vite` 8.3.5.

## [2.2.0] - 2026-10-15

Kurulum ve işletimin kolaylaştığı sürüm: server artık kaynak kod gerekmeden Release'teki imzalı kurulum paketiyle kurulup
güncellenir, kalıcı veriler tek bir dizinde durur ve kendi sertifikan dosyaları koyup `docker compose up -d` demekle
kullanılır. Server ve panel kodunda davranış değişikliği yok; migration yok. Agent'lar (1.0.0 ve 1.1.0) olduğu gibi çalışır.

### Öne çıkanlar
- Kurulum paketi `healthbeat-server_2.2.0.tar.gz` (+ `SHA256SUMS` ve GPG imzası): compose, sürümü dolu `.env.example`,
  `init-env.sh` ve kısa `KURULUM.md`. Güncelleme, yeni paketi kurulum dizininin üzerine açmaktır.
- Yeni kurulumlarda veritabanı, sertifika ve loglar `volumes/` altında (`HB_VOLUMES_DIR`).
- `init` (eski `certs-init`) kendi sertifikayı denetler ve sahipliğini düzeltir: hatalı çift açık bir Türkçe hatayla durur.

### Güncellemeden önce
- **Docker Compose v2.18 ya da üstü gerekir** (`docker compose version`). Daha eskisi yeni `docker-compose.yml`'ı okuyamaz
  (`invalid interpolation format`) ve hiçbir şey başlatmaz; önce Docker'ı güncelle.
- Migration yok: geri dönüş, 2.1.0 compose'una ve `HB_VERSION=2.1.0`'a dönmektir.
- `up -d --remove-orphans` ile başlat: eski `certs-init` container'ı böyle temizlenir.
- Mevcut `.env`'de `HB_VOLUMES_DIR` olmadığından veriler Docker'ın adlandırılmış volume'lerinde kalır; bir şey yapmak
  gerekmez. Dizine taşımak isteğe bağlıdır (`docs/DEPLOYMENT.md` bölüm 6, "Kalıcı veriler").
- 2.1.0 kurulumunu git ile yaptıysan yeni dosyalar `git checkout server/v2.2.0` ile, elle kopyaladıysan kurulum paketinden
  gelir (`docs/DISTRIBUTION.md` bölüm 8.2).

### Eklendi
- Kurulum paketi: her server sürümünün GitHub Release'inde `healthbeat-server_X.Y.Z.tar.gz` (kaynak kod gerekmeden Docker
  Compose ile kurulum: `docker-compose.yml`, `HB_REGISTRY` ve `HB_VERSION`'ı dolu `.env.example`, `deploy/init-env.sh`,
  `KURULUM.md`, `LICENSE`) ve agent'taki gibi `SHA256SUMS` + GPG imzası. Güncellemede yeni paket kurulum dizininin üzerine
  açılır; `.env` ve `volumes/` korunur (`docs/DISTRIBUTION.md` bölüm 8).
- Kalıcı veriler tek bir dizinde: `.env`'deki `HB_VOLUMES_DIR` (yeni kurulumlarda `./volumes`) altında `pgdata/`,
  `certs/` ve `logs/`. Boş bırakılırsa eskisi gibi Docker'ın adlandırılmış volume'leri kullanılır; mevcut `.env`'lerde
  değer olmadığı için güncellemede veri yeri değişmez (`docs/DEPLOYMENT.md` bölüm 6).
- Kendi sertifikan `certs/` içine `cert.pem` + `key.pem` olarak konup `docker compose up -d` ile kullanılır: hazırlık adımı
  çifti denetler (eksik, okunamayan, şifreli ya da sertifikayla eşleşmeyen anahtar açık bir Türkçe hatayla durur ve server
  başlamaz; süresi dolmuş ya da 30 günden az kalmış sertifika uyarıdır) ve sahipliği/izinleri server'ın okuyacağı hale
  getirir. Elle kopyalanan dosyalar için `chown` gerekmez; yenilemede de `docker compose up -d` yeterli (panel için
  `docker compose restart panel`).

### Değişti
- `certs-init` servisi ve imajı `init` / `healthbeat-init` oldu (sertifika ve log dizinini hazırlar). Güncellemede eski
  container'ı `docker compose up -d --remove-orphans` temizler; GHCR'daki `healthbeat-certs-init` paketi eski sürümler için
  yerinde kalır. Veritabanı (`db`) artık bu adımı beklemez: sertifika sorunu veritabanını durdurmaz.
- `docker-compose.yml` Docker Compose **v2.18** ya da üstünü gerektirir (daha eskileri `invalid interpolation format` deyip
  hiçbir şey başlatmaz). Dosyada port satırlarının iç tarafının değiştirilmemesi gerektiği yazıyor; portlar `.env`'den.

### İç değişiklikler (davranış değişmedi)
- CI: `deploy/init/init_test.sh` ve compose yapılandırmasının iki veri modu için denetimi.
- `scripts/release.sh`: özet/imza ve yeniden üretilebilir tarball iki hat için ortak; `release_test.sh` paketi de sınıyor,
  CI paketi üretip açarak compose yapılandırmasını denetliyor. Server hattı `GITHUB_REPOSITORY_OWNER` ve
  `GITHUB_REPOSITORY` olmadan durur (yer tutuculu imaj adresiyle paket üretilmez).
- Bağımlılıklar güncellendi — `x/crypto` 0.58.0 (`x/sync` 0.24.0, `x/text` 0.43.0).
- Panel: bağımlılıklar güncellendi — `lucide-react` 1.55, `vite` 8.3.4, `@vitejs/plugin-react` 6.1.2, `oxlint` 1.87,
  `@types/node` 24.19.2.

## [2.1.0] - 2026-10-14

Sistem sağlığı ve performans verilerinin (protokol 4), bakım pencerelerinin ve sadeleşen bildirim modelinin geldiği sürüm.
1.0.0 agent'lar bu server'la olduğu gibi çalışır; yeni veriler (servisler, disk ve ağ G/Ç'si, sıcaklık, saat senkronu, DNS…)
agent 1.1.0 ile gelir.

### Öne çıkanlar
- Protokol 4: CPU ve bellek ayrıntısı, kaynak baskısı, disk ve ağ G/Ç'si, systemd servisleri, sıcaklık, RAID, kapasite
  sınırları, süreçler, bekleyen güncellemeler, saat senkronu ve DNS yapılandırması; yeni eşikler ve durum kuralları
  (hepsi varsayılanda kapalı).
- Bakım pencereleri (tek seferlik ya da tekrarlı): bakımda alert'ler kaydedilir, bildirim bakım bitince gider. Kurulum
  geneli saat dilimi ayarı.
- Bildirim modeli sadeleşti: kanal "nasıl", bildirim kuralı "kime" gider; sistem kuralları ve sistem kişileri; alıcılar
  gönderim anında da erişime göre süzülür. "Bu alert kime gider?" önizlemesi.
- Panel konuya göre düzenlendi: sunucu sayfasının Genel sekmesi özet, Performans ve Alert kuralları konu menülü, Envanter'de
  Ağ ve DNS; Ctrl+K araması, tema seçimi, telefonda iki satırlık listeler.
- Sistem Araçları (süper admin): bildirim kuyruğu, cache durumu ve log analiz, salt okunur.
- Push sunucusunun host id'si sunucu Ayarlar'ında kopyalanabilir.

### Güncellemeden önce
- **Yedek al.** Migration `000006` (Sistem Araçları izinleri) açılışta uygulanır; yalnızca izin satırları ekler. Eski sürüm
  bu veritabanıyla açılmaz: geri dönüş `000006_system_tools_permissions.down.sql` ile (yalnızca bu izinleri siler) ya da
  yedekle olur (`docs/DISTRIBUTION.md` §8.3).
- Migration `000007` (protokol 4: sistem sağlığı ve performans) de açılışta uygulanır. Yalnızca ekleme yapar: `metrics`'e
  üç, `host_status`'a bir, `docker_containers`'a dört, eşik tablolarına bir boş bırakılabilir sütun; `host_services`,
  `host_watched_services`, `status_alert_rules` ve `alert_pending` tabloları. `alerts.alert_type` ve eşiklerin
  `metric_type` / `subject` CHECK'leri yeni türleri kabul edecek şekilde genişler; güncelleme sırasında hâlâ çalışan eski
  server süreci bu şemayla çalışır (`docs/COMPATIBILITY.md` §4). Geri dönüş
  `000007_protocol4_health_performance.down.sql` (önce `000007`, sonra `000006`'nınki) ya da yedekle: `.down.sql` yeni
  türlerdeki alert'leri ve eşikleri, servis listelerini, izlenen servis seçimini, durum kurallarını ve protokol 4 zaman
  serisini siler.
- Migration `000008` (bakım pencereleri) de açılışta uygulanır. Yalnızca ekleme yapar: `maintenance_windows`,
  `maintenance_window_hosts`, `maintenance_window_orgs` ve `maintenance_occurrence_overrides` tabloları,
  `alerts.notify_pending` ve `app_settings.timezone` sütunları, `maintenance.view` / `maintenance.manage` izinleri.
  Güncelleme sırasında hâlâ çalışan eski server süreci bu şemayla çalışır. Geri dönüş
  `000008_maintenance_windows.down.sql` (sonra `000007`'ninki, `000006`'nınki) ya da yedekle: `.down.sql` bakım
  pencerelerini ve saat dilimi ayarını siler; bakım yüzünden ertelenmiş bildirimler gönderilmeden kalır.
- Migration `000009` (sistem bildirim kuralları) de açılışta uygulanır ve **yalnızca ekleme yapmaz**:
  `organization_contacts` tablosunun adı `contacts` olur, `notification_owners` tablosu ve
  `notification_channels.owner_min_level` sütunu silinir. Sistem sahipleri aynı kimliklerle sistem kişisi olur; e-posta
  almak isteyen ve adresi olan her sahip için e-posta kanalının sahip seviyesiyle bir sistem kuralı yazılır (bildirim
  alanlar değişmez). Güncelleme anında hâlâ çalışan eski bir server süreci varsa onun alıcı sorguları hata verir ve o
  arada açılan alert'in bildirimi gitmez; belgelenen Docker Compose kurulumunda (tek kopya, sabit port) bu aralık
  oluşmaz, çakışmalı kurulumlarda önce eski süreç durdurulmalı (`docs/COMPATIBILITY.md` §4). Geri dönüş
  `000009_system_notification_rules.down.sql` (sonra `000008`'inki…) ya da yedekle: sistem kişileri sahip olarak geri
  döner (e-posta kuralı olan e-posta alır), kanalın sahip seviyesi sistem e-posta kurallarının en düşüğü olur; sistem
  kuralındaki süper adminler ve kişi başına farklı seviyeler geri alınamaz.
- **Yeni alert türleri kapalı gelir.** Disk gecikmesi, sıcaklık, servis yeniden başlatma ve saat farkı için eşik; servis
  çalışmıyor, container sağlıksız, RAID bozuk gibi durumlar için durum kuralı tanımlanmadıkça alert açılmaz (sistem
  varsayılanı yoktur). Panelde Alert kuralları'ndan açılır.

### Eklendi
- **Panel: "Bu alert kime gider?"** (önceden "Yakında"): bir sunucu ve seviye seçilince bildirimin şu an kime gideceği.
  Alıcılar gerçek gönderimin kurallarıyla hesaplanır: sistem kuralları, sunucunun organizasyonu ile üst organizasyonların
  kuralları ve sunucunun kendi kuralları. Her alıcının nereden geldiği yazılır (aynı adresi ayrıca veren kurallar
  "ayrıca: …" olarak; adres yine tek ileti alır); kanalı kapalı ya da desteklenmeyen alıcılar "Gitmeyecekler"de nedeniyle
  listelenir (sunucuyu artık göremeyen kullanıcı "erişimi yok" nedeniyle); sunucu bakımdaysa bildirimin bakım bitince
  gideceği yazılır. Bildirim → Bildirim kuralları sekmesinde ve sunucu sayfasında Ayarlar → Bildirimler'de. Sistem
  kurallarından gelen alıcıların adları yalnızca `settings.view` olana gösterilir; ötekine kanal başına sayı olarak gelir.
- API: `GET /api/v1/hosts/:id/notification-preview?level=…` (`notification.view`; seviye verilmezse `critical`).
- **Bakım pencereleri** (Alert Yönetimi → Bakım pencereleri; önceden "Yakında"). Pencere sürerken kapsamındaki
  sunucuların alert'leri kaydedilir ama **bildirim gönderilmez**; bakım bitince hâlâ açık olan alert'ler güncel
  durumlarıyla bildirilir (e-postada "bakım sırasında açıldı" notu), bakımda açılıp çözülenler bildirilmez.
  - Tek seferlik ya da tekrarlı: günlük, haftalık (seçilen günler), aylık (ayın günü, son günü ya da ilk/…/son haftanın
    günü); "her N gün / hafta / ayda bir" ve geçerlilik tarihleri. Süre günlükte en çok 24 saat, haftalık ve aylıkta 7 gün.
  - Kapsam sunucular ve/veya organizasyonlar; organizasyon yalnızca doğrudan bağlı sunucularını kapsar.
  - **Pencereyi bitir** (seri kapanır), **Bu tekrarı bitir** (süren tekrar) ve **Sıradaki tekrarı atla**.
  - Liste (tür, kapsam, süren / sıradaki / son tekrar, durum; satır açılınca kural, geçerlilik, kapsam ve sonraki 3
    tekrar) ve önizlemeli form. Sunucu sayfasında bakım şeridi ve Ayarlar → Bakım'da "Bakım planla"; Sunucular ve
    Özet'te "Bakımda" rozeti; Alert'lerde bildirimi ertelenen alert için "Bakım bitince". Bakım tarihleri
    `YYYY.AA.GG SS:DD (+3)` biçimindedir.
  - Görmek `maintenance.view` (üç rol), yönetmek `maintenance.manage` (süper admin, organizasyon admin; pencerenin bütün
    kapsamını yönetebilmeli). İşlemler denetim kaydına yazılır (Denetim Kaydı'nda "Bakım" kategorisi).
- API: `GET/POST /api/v1/maintenance-windows`, `GET/PUT/DELETE /api/v1/maintenance-windows/:id`, `POST …/preview`,
  `POST …/:id/end`, `POST …/:id/end-occurrence`, `POST …/:id/skip-next`. Saatler kurulumun saat diliminde yerel saat
  olarak alınır ve verilir (`"2026-10-12T01:00"`, `"02:30"`); yanıtlar kesin anı (UTC) da taşır. Sunucu yanıtlarına
  `maintenance_until` / `maintenance_until_local`, alert yanıtlarına `notify_pending` eklendi.
- **Saat dilimi ayarı** (Ayarlar → Saat dilimi; `PATCH /api/v1/settings` → `timezone`, IANA adı). Boşsa server'ın
  `TZ`'si, o da yoksa UTC. `/api/v1/meta` `timezone`, `utc_offset`, `utc_offset_seconds` ve `server_time` döndürür;
  panelin alt çubuğunda server saati görünür.
- **Panel: Sistem Araçları** (sol menüde Ayarlar'ın üstünde; araçlar sayfanın içinde sekmelerle ayrılır). İlk araç **Kuyruk
  Durumu**: bildirim kuyruğunda teslim bekleyen, yeniden denenecek, gönderilmiş ve vazgeçilmiş satırların sayısı, en eski
  bekleyenin yaşı, veritabanı bağlantı havuzunun kullanımı (kullanılan / en çok) ve satırların duruma ve türe göre
  süzülebilen listesi (alıcı, konu, deneme sayısı, sonraki deneme, son hata). Salt okunurdur; ileti gövdeleri gösterilmez.
- `GET /api/v1/system/queue` ve `GET /api/v1/system/queue/items` (`system.queue.view`).
- **Panel: Sistem Araçları → Cache Durumu** sekmesi: server sürecinin bellekte tuttuğu durum, salt okunur. İzin önbelleği
  (rol başına izinler ve kalan ömür), beş hız sınırlayıcı (anahtar başına harcanan hak / kapasite: IP, e-posta ya da sunucu),
  pull zamanlayıcının sunucu başına son sorgulama zamanı, güvenilen proxy'lerin çözülmüş adresleri ve sunulan TLS
  sertifikası (adlar, bitiş tarihi, kalan gün). Sır içermez; yalnızca isteği karşılayan server sürecini gösterir.
- `GET /api/v1/system/cache` (`system.cache.view`).
- **Panel: Sistem Araçları → Log Analiz** sekmesi: server'ın kalıcı log dosyaları (`LOG_FILE`) sunucuya girmeden, gün gün
  incelenir. Gün seçilir; satırlar en düşük seviyeye, metne, istek kimliğine (`request_id`) ve saat aralığına göre süzülür,
  en yeni üstte sayfalanır; satır açılınca bütün alanları (hata gövdeleri okunur biçimde) görünür ve aynı isteğin bütün
  satırlarına tek tıkla geçilir. Günün logu düz metin olarak indirilebilir. Üstte log dosyalarının kapladığı alan / sınır
  gösterilir. Bölünmüş ve gzip'li parçalar, `text` ve `json` biçimleri okunur. `LOG_FILE` boşsa sekme bunu söyler.
- `GET /api/v1/system/logs`, `GET /api/v1/system/logs/entries` ve `GET /api/v1/system/logs/download` (`system.logs.view`).
  İstemci yalnızca gün verir, dosya yolu veremez. Bir günün açılması (`system.logs.view`) ve indirilmesi
  (`system.logs.download`) denetim kaydına yazılır.
- Panel: Denetim Kaydı'nın kategori süzgecine "Sistem araçları" eklendi (log görüntüleme ve indirme kayıtları).
- Panel: **Ctrl+K (⌘K) araması**: sunuculara (ad ya da IP), organizasyonlara ve sayfalara yazarak gidilir; yalnızca
  kullanıcının görebildikleri listelenir.
- Panel: uzun listelerde (organizasyon, sunucu, üst şirket seçimi) yazarak aranabilen seçim kutuları.
- Panel: **tema seçimi** (Sistem / Açık / Koyu): üst çubuktaki simge, profil menüsü ve giriş sayfaları. Seçim bu tarayıcıda
  saklanır; "Sistem" işletim sisteminin ayarını izler ve değişince panel de değişir.
- Yeni izinler `system.queue.view`, `system.cache.view` ve `system.logs.view`; varsayılan olarak yalnızca süper admindedir.
- **Protokol 4: sistem sağlığı ve performans** (agent'ın yeni sürümüyle gelir; eski agent'lar olduğu gibi çalışır). Server
  protokol 4 raporlarını kabul eder ve saklar: CPU ve bellek ayrıntısı, kaynak baskısı (PSI), disk ve ağ G/Ç'si, TCP, swap
  zaman serisi olarak (metrik satırında); sıcaklık, RAID, kapasite sınırları, en çok kaynak kullanan süreçler, bekleyen
  güncellemeler, saat senkronu, DNS yapılandırması ve OOM sayacı son durum olarak; systemd servisleri ayrı listede; container'ların
  healthcheck sonucu, çıkış kodu ve OOM bilgisi. Değerler ölçüldüğü gibi saklanır, yuvarlama panelde yapılır. Bozuk bir
  bölüm yalnızca kendisini düşürür; CPU, RAM ve disk metriği kaybolmaz.
- **Yeni sayısal alert'ler:** disk gecikmesi (disk başına, ms), sıcaklık (sensör başına, °C), servis yeniden başlatma
  döngüsü (izlenen servisin son 10 dakikadaki yeniden başlatma sayısı) ve saat farkı (ms). Uyarı/kritik eşikleri
  sistem → organizasyon → sunucu zinciriyle devralınır; sunucu kapsamında disk, sensör ya da servis başına ayrı eşik
  verilebilir. **Süre koşulu:** eşik ancak bu kadar süre kesintisiz aşılırsa alert açılır (boşsa hemen).
- **Durum kuralları:** eşiği olmayan alert'lerin seviyesi (kapalı / bilgi / uyarı / kritik) ve süresi, aynı kapsam
  zinciriyle: izlenen servis çalışmıyor, container sağlıksız, container bellek yetmezliği, çekirdek OOM ile süreç öldürdü,
  dosya sistemi salt okunur oldu, RAID bozuk, RAID yeniden kuruluyor, saat senkron değil, saat kaynağı sorunlu, yeniden
  başlatma gerekli, güvenlik güncellemesi bekliyor. Bir kapsamdaki "kapalı" üst kapsamdaki kuralı orada kapatır. Saat
  senkronu ve yeniden başlatma bilgisi protokol 3 agent'larından da değerlendirilir.
- Yeni alert türlerinin bildirim metinleri (açıldı / seviye değişti / çözüldü); konu satırında disk, sensör, servis, RAID
  dizisi ya da saat sorununun türü yazar.
- **API:** `GET/PUT /api/v1/status-rules` ve `GET/PUT /api/v1/hosts/:id/status-rules` (`threshold.view` / `threshold.edit`;
  denetim `status_rule.update`, `host.update_status_rules`); `GET /api/v1/hosts/:id/services` ve
  `PUT /api/v1/hosts/:id/watched-services` (`host.view` / `host.update`; denetim `host.update_watched_services`); eşiklerde
  `duration_seconds` (PUT'ta verilmezse değişmez, `null` kaldırır) ve sunucu eşiklerinde `subject_thresholds`; metrik
  noktalarında `system`, `disk_io`, `net_io`; `GET /api/v1/hosts/:id`'de `system_state`; `/docker` yanıtında `health`,
  `health_failing_streak`, `exit_code`, `oom_killed`.
- **Panel: Alert kuralları** dört yeni eşik türü (süre alanıyla) ve **durum kuralları** tablosu, üç kapsamda. Sunucu
  kapsamında disk, sensör ve servis başına eşik; sensörün donanım sınırı biliniyorsa yanında gösterilir ve "Öneriyi kullan"
  ile alanlara yazılır. Sunucu ayarlarındaki "Geçerli alert kuralları" bunları da listeler.
- **Panel: Servisler → Sistem servisleri:** systemd servisleri (durum, ne zamandan beri, yeniden başlatma, açılışta),
  arama ve "yalnızca sorunlu / izlenen" süzgeçleri, servis başına "İzle" seçimi; raporlanmayan bir servis de adıyla
  izlenebilir. "Servis çalışmıyor" kuralı kapalıyken izlenen servis varsa uyarı gösterilir. Docker tablosunda sağlık
  sütunu, duran container'ın çıkış kodu ve OOM bilgisi.
- **Panel: Performans:** CPU ayrıntısı (iowait, steal), kaynak baskısı (PSI; CPU, bellek, G/Ç aynı ölçekte), disk başına
  G/Ç (gecikme, hız, IOPS), arayüz başına ağ trafiği (aralıktaki hata ve düşen paketlerle), swap ve TCP yeniden iletim
  grafikleri. Sekmedeki bütün grafikler imleci paylaşır.
- **Panel: Envanter:** sıcaklık (donanım sınırı ve alert eşiğiyle), kapasite sınırları, bekleyen güncellemeler, OOM, saat
  senkronu ayrıntısı (kaynaklarıyla), en çok kaynak kullanan süreçler ve yazılım RAID. **Genel:** bozuk RAID, salt okunur
  mount ve son 24 saatteki OOM için uyarı şeridi; disk kartında fiziksel disk başına son G/Ç. **Özet**'in alert türü
  süzgecinde yeni türler üç başlık altında (Kaynak, Servis ve container, Sistem durumu).
- Panel: Envanter'in üst sırası **Makine ve işletim sistemi** ile **Ağ** oldu; Ağ kartında hostname ve IP adreslerinin
  altında **DNS**: çözümleyici, kullanılan sunucu, arayüz başına sunucular, yedek sunucular, alan adları (yalnızca
  yönlendirme olanlar ayrı), DNSSEC ve DNS-over-TLS ayarı ya da `resolv.conf` seçenekleri. Yalnızca bilgidir, alert üretmez.

### Değişti
- Panel: sunucu Ayarlar'ındaki Kimlik bilgisi kartı ve yenileme penceresi, yeni değeri sunucuda veren
  `sudo healthbeat-agent-setup token` komutunu kopyalama düğmeli belirgin bir kutuda gösteriyor (kartta tarball için
  `sudo ./install.sh token`); sunucu eklendikten sonraki not da kurulumun token'ı isteyeceğini söylüyor. Agent token'ı
  `agent.json`'a artık şifreli yazdığı için dosyayı elle düzenleme tarifi kalktı.
- Panel: tarih ve saatler her yerde **kurulumun saat diliminde** (Ayarlar → Saat dilimi; bakım pencereleri ve
  e-postalardakiyle aynı) ve tek biçimde (GG.AA.YYYY SS:DD:SS). Önceden alert, denetim kaydı, kuyruk ve log zamanları
  tarayıcının dilinde ve saat diliminde görünüyordu. Grafik ekseni ve Performans'taki aralık seçicileri de kurulumun
  diliminde. Boş değer telefon, kernel, hostname gibi eşit aralıklı yazılan alanlarda da aynı uzun tire.
- Panel: görünüm tutarlı hale getirildi. Bağlantı olan düğmeler (Organizasyon, Profil, sunucu Ayarlar) artık mavi değil;
  organizasyonun "Alert kuralları", "Bildirim kuralları" ve "Ayarlar" düğmeleri sekme satırında, "Sunucu ekle" arama
  kutusunun yanında. Agent rozeti normal yazı tipinde; sürümü bilinmeyen agent rozetsiz "bilinmiyor". Bildirim kuralları
  kartı önizlemeyle aynı genişlikte, ekleme formu tek satırda. Ayarlar'da kutular değer uzunluğuna göre daraldı, menü
  simgeleri bölüme özgü. Profil kartları aynı genişlikte. Özet'teki "Açık alert'ler" kutuları kaldırıldı (sayaçlar üst
  çubukta); sunucu Genel'de son görülme Durum kutusunda. Telefonda CPU ve RAM kartları arasındaki fazla boşluk giderildi;
  arama kutusunun yer tutucusu kesilmiyor. Bakım pencereleri listesindeki server saati kaldırıldı (alt çubukta var).
- Panel: sunucu sayfasının **Genel** sekmesi bir özet oldu. Üstte Durum · Açık alert'ler (seviye başına sayı, en eski
  alert'in yaşı, onaylanmışlar) · Agent; altında bildirimin kime gideceği ve etkin alert kuralı sayısı. Ardından Alert
  kurallarındaki konular birer kart: CPU, Bellek, Disk, Ağ, Sıcaklık, Servisler, Container, Saat (NTP), Sistem bakımı.
  Her kartta son rapordaki değer ve ne olduğu, ayrıntı satırları, durum çipi (normal / uyarı / kritik), açık alert sayısı
  ve "etkin / toplam" kural sayısı var; kart ilgili sekmeye, kural sayısı Alert kurallarında o konuya götürür. Uyarı ve
  kritik kartların kenarı durum renginde. Sunucu çevrimdışıysa değerlerin güncel olmadığı yazılır ve kartlar renksiz
  gösterilir (son değer artık canlı gibi görünmüyor). Açık sorunlar listesi, CPU/RAM çubukları ve disk kartı kaldırıldı
  (ayrıntıları Alert'ler ve Performans'ta).
- Panel: container'ı olmayan sunucuda Docker bölümü sıfırlı kutular ve boş tablo yerine tek açıklama kartı gösteriyor;
  sistem bilgisi göndermeyen agent'ta Envanter "—" dolu kartlar yerine tek açıklama (biliniyorsa çekirdek, bellek, disk
  sayısıyla). Durmuş container sayısı uyarı rengi taşımıyor. Alert tablolarında Durum sütunu yalnızca "Tümü"
  süzgecinde; Bildirim sütununda "gönderildi" sade metin, rozet yalnızca bekleyen, gönderilemeyen ya da bakım sonrasına
  kalan bildirimde.
- Panel: Kullanıcılar'da her satır baş harf, ad ve e-posta ile aynı düzende (adı olmayanda "ad girilmemiş"); ada
  tıklayınca profil açılıyor, rol rozet, hiç giriş yapmamış kullanıcıda "hiç giriş yapmadı", ilk girişte şifre
  değiştirmesi gerekende rozet; arama ada göre de yapılıyor (yer tutucu buna göre). Kullanıcılar, organizasyon iletişim
  kişileri ve sistem kişileri tablolarında işlemler satır sonundaki "⋯" menüsünde (silme ayraçtan sonra). Organizasyon
  iletişim kişisi ekleme ve düzenleme pencerede, "Kişi ekle" listenin üstünde; silme onayı da pencerede.
- Panel: telefonda (tabloların kart düzenine geçtiği genişlikte) sunucu ve alert listeleri iki satırlık özet. Sunucu:
  durum noktası, ad, açık alert / bakım / güncellenmesi gereken agent rozeti; altta organizasyon, IP ve çevrimdışıysa ne
  zamandır görülmediği. Alert: seviye, sunucu, ne kadar önce; altta ne olduğu, sorunlu bildirim ve "Onayla". Satıra
  dokunmak sunucuyu ya da alert ayrıntısını açar. Dar telefonda üst çubuktaki tema düğmesi (seçim profil menüsünde) ve
  profil oku gizli, sayfa başlığı kesilmiyor; Performans'ta tarih aralığı alt alta; Bildirim kuralı ekleme formu ve
  Bakım listesindeki zaman aralığı ekrana sığıyor.
- Panel: Bildirim → Kanallar 2 sütunlu kart ızgarası (telefonda tek sütun): **E-posta** kartı durumu, sunucu ve gönderen
  adresi, son başarılı denemeyi ve kanalı kullanan kural sayısını iki satırda özetliyor; ayar "Düzenle" penceresinde,
  deneme gönderimi "Deneme gönder" penceresinde. **Slack**, **SMS** ve **Özel webhook** aynı biçimde "Yakında" kartları;
  Telegram kartı kalktı.
- **Bildirim modeli sadeleşti: kanal "nasıl", bildirim kuralı "kime" gider.** "Sistem sahipleri" yerine bildirim
  kurallarında **Sistem** kapsamı var (bütün sunucular; Bildirim → Bildirim kuralları → Sistem). Bir alert'in alıcıları
  sistem, organizasyon zinciri ve sunucu kurallarının toplamıdır. Sistem kurallarını yalnızca `settings.manage` yazar;
  alıcı süper admin ya da **sistem kişisi** olabilir (bildirim sunucu adı, IP ve organizasyon taşır). Kanalın "sistem
  sahiplerine hangi seviyeden" ayarı ve sahip başına "e-posta / SMS alsın" seçimi kalktı; seviye ve kanal kuralda seçilir.
  Kanalı kapalı bir sistem kuralı artık önizlemede "kanal kapalı" olarak görünür ve loglanır (önceden sahipler kapalı
  kanaldan sessizce gelmezdi; gönderim aynı).
- Panel: **Bildirim** sayfasının sekmeleri Kanallar · Bildirim kuralları · Kişiler. "Sistem sahipleri" sekmesi kalktı:
  sistem kişileri (panel hesabı olmayan kişi ya da "NOC masası" gibi ortak adres) Kişiler'de eklenir, düzenlenir ve
  silinir (silinince alıcı olduğu kurallar da silinir; pencere kaç kural olduğunu söyler); organizasyonların iletişim
  kişileri aynı sekmede salt okunur listelenir. Eski adresler yeni yerlerine yönlenir. Alt çubuktaki uyarı şeridi artık
  "e-posta alan bir sistem kuralı yok" der ve Sistem kurallarına götürür.
- Panel: Denetim Kaydı süzgecinde **Kişi** kategorisi (sistem kişileri ve iletişim kişileri; sistem kişisi işlemleri
  `contact.*` olarak yazılır, eski `notification_owner.*` kayıtları Bildirim'de kalır).
- API: `/api/v1/notification-owners` kaldırıldı; yerine `GET/POST /api/v1/system-contacts`, `PUT/DELETE
  /api/v1/system-contacts/:id` (`settings.view` / `settings.manage`; yanıtta `rule_count` ve `scope`). Sistem kuralları
  `organization_id` ve `host_id` verilmeden `POST /api/v1/notification-routes` ile yazılır; `GET
  /api/v1/notification-routes/system` ve `GET /api/v1/notification-recipients/system` eklendi. Kişi yanıtlarında `scope`
  (`system` / `organization`); organizasyon kişisi uçları sistem kişisini görmez. Kanal yanıtından ve `PATCH`'ten
  `owner_min_level` kalktı (gönderilirse 400). Önizlemede `owners_summary` → `system_summary`, kaynak türü `owner` →
  `system`, yeni atlama nedeni `no_access`.
- Panel: sunucu sayfasında Ayarlar → Geçerli alert kuralları, Alert kuralları sayfasındaki konulara göre gruplu (CPU ve
  bellek, Disk, Sıcaklık, Servisler, Container, Saat, Sistem bakımı); disk alert seçimi Disk konusunda.
- Panel: sunucu sayfasının Genel sekmesinde ayrı "Aralık" kutusu kaldırıldı; aralık Agent kutusunda çalışma biçimiyle
  birlikte yazıyor ("Push · 30 sn'de bir rapor").
- Alert e-postalarındaki saatler kurulumun saat diliminde, dilimin adı ve o andaki ofsetiyle yazılıyor
  ("11.10.2026 00:57:21 (Europe/Istanbul, UTC+3)"). Saat dilimi ayarlanmamışsa ve server'ın `TZ`'si yoksa eskisi gibi UTC.
- Panel: Ayarlar'da değiştirilmiş bir alanın "değiştirildi" rozeti ve "Varsayılana dön" düğmesi alanın sağında.
- **Panel: yeni düzen.** Sol menü üç gruba ayrıldı: **İzleme** (Özet, Sunucular, Alert'ler), **Alert Yönetimi** (Alert
  kuralları, Bakım pencereleri, Bildirim) ve **Yönetim** (Organizasyonlar, Kullanıcılar); altta Sistem Araçları ve Ayarlar.
  - **Sunucular:** görülebilen tüm sunucuların süzülebilir listesi ve sunucu ekleme tek sayfada; operatörün "Sunucularım"
    sayfası bununla birleşti. **Özet** sayaçlara, sorunlu sunuculara ve açık alert'lere odaklandı; sayaçlar Sunucular'ı
    ilgili süzgeçle açar.
  - **Sunucu sayfası** sabit altı sekme: Genel (açık sorunlar dahil), Performans, Servisler (Docker ve systemd), Envanter
    (eski "Sistem"), Alert'ler, Ayarlar. Kayıtlı IP başlıkta, adın yanında.
  - **Performans** konuya göre: üstte tek satır zaman seçici, solda konu menüsü (Özet, CPU, Bellek, Disk, Ağ, Sıcaklık,
    Sistem sınırları; yanında son rapor değeri, açık alert'i olan konuda seviye renginde nokta). Her konuda şu an kutuları,
    o konunun alert kuralları (Alert kurallarında konuyu açan bağlantıyla), grafikler ve ana grafiğin yanında son rapor
    (süreçler, fiziksel diskler, ağ arayüzleri, sensörler, kapasite, RAID). Ana grafiklerde uyarı/kritik eşikleri kesikli
    çizgi; her grafik büyütülebilir; yan yana en çok iki grafik. Eski "Detay" penceresinin yerine.
  - **Envanter** dört kart: Makine, İşletim sistemi ve ağ, Saat (senkron ayrıntısıyla), Bakım (güncellemeler, yeniden
    başlatma, çalışma süresi); Saat ve Bakım'da alert kuralları. Kaynak kullanımı Performans'tadır.
  - Sayfa başlarındaki açıklama satırları kaldırıldı. Kart ve form alanı açıklamaları başlığın ya da etiketin yanındaki ⓘ
    düğmesinde (Ayarlar'da alanın varsayılanı da orada). Boş durum yazıları, sayılar,
    silme uyarıları ve sunucu ekleme sihirbazının yönlendirmeleri görünür kalır.
  - **Alert kuralları:** sistem, organizasyon ve sunucu eşikleri, durum kuralları ve disk alert seçimi tek sayfada, kapsam
    seçiciyle. Kurallar üç kapsamda da konuya göre gruplu: solda konu menüsü (CPU ve bellek, Disk, Sıcaklık, Servisler,
    Container, Saat, Sistem bakımı, Erişilebilirlik; konu başına etkin/toplam kural sayısı), sağda o konunun eşikleri,
    durum kuralları ve seçimleri; seçili konu adreste (`?konu=`). Satırda Özelleştir / Düzenle / Devral (sistemde Tanımla /
    Kaldır) ve Geri al; disk alert seçimi ve mount, disk, sensör, servis, container başına değerler ilgili satırın altında.
    Değişiklikler konular arasında korunur ve alttaki tek Kaydet çubuğuyla birlikte kaydedilir; kapsam ya da sunucu
    değişince kaydedilmemiş değişiklikler atılır. Devralınan değerin kaynağı yazılır ("Devralındı · Ana Şirket"). Sunucu
    ayarlarında geçerli kurallar ve nereden geldikleri (devralındı / bu sunucuya özel) salt okunur gösterilir. Kuralların ve
    kapsam özetinin açıklaması adın yanındaki ⓘ düğmesinde.
  - **Bildirim:** kanallar, bildirim kuralları (sistem, organizasyon ya da sunucu kapsamı) ve kişiler (sistem kişileri;
    tüm organizasyonların iletişim kişileri salt okunur ve aranabilir) tek sayfada. İletişim kişileri organizasyon
    sayfasında düzenlenir.
  - **Organizasyon ayarları** (ad, adres, üst şirket, silme) organizasyon listesindeki ve organizasyon sayfasındaki çarkla
    açılan pencerede; silme pencerenin içinde ikinci bir onay ister.
  - **Denetim Kaydı** Sistem Araçları'na taşındı; **Ayarlar** yalnızca kurulum yapılandırmasıdır (agent sürümleri, saklama,
    oturum, panel adresi, saat dilimi, loglama).
  - Henüz gelmemiş özelliklerin yerleri (Slack, SMS ve özel webhook kanalları) "Yakında · örnek veri" olarak
    gösterilir; örnek veri gerçek sayaçlara ve özetlere karışmaz.
  - Eski adresler (`/thresholds`, `/audit`, `/settings/system`, `/my-hosts` ve eski sekme/bölüm adresleri) yeni yerlerine
    yönlenir.
- Proje MIT lisansıyla yayınlanıyor (`LICENSE`); Docker imajları `org.opencontainers.image.licenses=MIT` etiketini taşıyor.
- Server ingest protokolü 4 oldu (`/api/v1/meta` → `protocol`). Alert motoru rapor başına iki sorgu daha yapar (durum
  kuralları ve süre koşulu bekleyen alert'ler).

### Düzeltildi
- Panel: push sunucusunun host id'si yalnızca sunucu eklenirken token'la birlikte gösteriliyordu; kaybedilince agent'ı
  yeniden yapılandırırken panelde bulunamıyordu. Artık sunucu Ayarlar → Bağlantı ve kimlik kartında kopyalanabilir
  duruyor (gizli değildir, kimlik bilgisi yenilenince değişmez); ekleme sonrası not da bunu söylüyor.
- Bildirim kuralının alıcısı olan kullanıcı organizasyondan çıkarılsa, rolü düşürülse ya da sunucu ataması kaldırılsa da
  o sunucuların alert e-postalarını (sunucu adı, IP ve organizasyonuyla) almaya devam ediyordu: erişim yalnızca kural
  eklenirken denetleniyordu. Artık her bildirimde de denetleniyor; sunucuyu göremeyen kullanıcıya ileti gitmez, kural
  silinmez, server WARN loglar ve "Bu alert kime gider?" onu "erişimi yok" nedeniyle gösterir.
- Panel: telefonda (≤640 px) sunucu sayfasının üst çubuğunda durum rozeti sunucu adını gizliyor ve alert sayaçlarının
  üstüne taşıyordu. Dar ekranda rozet yalnızca renkli nokta (durum ipucunda); ad görünür, uzunsa kırpılır.
- `SECRETS_ENCRYPTION_KEY` değiştiğinde (ya da veritabanı başka bir anahtarla geri yüklendiğinde) kayıtlı SMTP şifresi
  çözülemediği için server açılmıyordu. Artık açılıyor: e-posta kanalı "şifre yeniden girilmeli" durumuna geçiyor, e-posta
  gönderimi SMTP sunucusuna bağlanmadan başarısız oluyor (bildirimler kuyrukta yeniden deneniyor, e-posta ile şifre
  sıfırlama kapanıyor) ve durum loga yazılıyor. Şifre panelden yeniden girilince ya da silinince kanal çalışıyor.
  Kanal yanıtına `secret_unreadable` alanı eklendi.
- Panel: şifresi çözülemeyen e-posta kanalı alt çubuktaki uyarı şeridinde ve Bildirim → Kanallar'daki kanal kartında
  gösteriliyor.
- Panel: fareli cihazlarda sekme çubuklarının sağ ucunda görünen gereksiz dikey kaydırma çubuğu kaldırıldı.
- Panel: sunucu ayarlarındaki "Kimlik bilgisini yenile" düğmesi onay sormadan eski token/secret'ı geçersiz kılıyordu;
  artık sonucunu (agent'ın `agent.json` güncellenip yeniden başlatılana kadar bağlanamayacağını) anlatan bir onay
  penceresi açılıyor.
- Panel: pencereler, odak pencerenin dışına düştüğünde (ör. odaktaki düğme ekrandan kalktığında) Esc ile kapanmıyordu.
- Bir alert türünün eşiği kaldırılınca (CPU, RAM, disk, docker restart ve yeni türler) o türün açık alert'leri sonsuza dek
  açık kalıyordu; artık sonraki raporda "çözüldü" bildirimiyle kapanıyor. Disk ve docker restart alert'leri rapor disk ya
  da container listesi taşımasa da kapanıyor.
- Bildirimde ve panelde iki ondalıktan küçük bir eşik yuvarlanıp kayboluyordu ("eşik: 0,00 ms"); artık girildiği gibi
  yazılıyor. Normal eşiklerin biçimi değişmedi.
- Panel: Envanter'de eski agent için "agent 1.3.0 ya da üstü gerekir" yazıyordu; sürüm numarası depo yeniden başlatılmadan
  önceki numaralandırmadan kalmaydı. Artık "agent güncellenince görünür" yazıyor.
- Panel: kendi bildirim kuralı olmayan sunucu ya da organizasyonda "bildirimler yalnızca sistem sahiplerine gider"
  yazıyordu; organizasyon ya da üst organizasyon kuralları da geçerli olduğu için yanıltıcıydı. Artık "bu sunucuya /
  organizasyona özel ek alıcı yok" yazıyor.
- Server Go 1.27.2 ile derleniyor: Go 1.27.1 standart kütüphanesindeki `net/http`, HTTP/2, `crypto/tls` ve `net/textproto`
  güvenlik açıkları (GO-2026-6603, 6605, 6607, 6608, 6610, 6611, 6612, 6613, 6617) kapandı.
- Server container'ında her sağlık kontrolünde (15 sn) bir zombi süreç birikiyordu (`docker stats`'ta PIDS sürekli
  artıyordu): kontrolü yapan busybox `wget`'in TLS yardımcısı `ssl_client` toplanmıyordu. Kontrolü artık server binary'si
  yapıyor (`healthbeat-server healthcheck`); alt süreç açılmıyor. Sağlık kontrolü `HTTP_ADDR`'deki portu kullanıyor
  (önceden 8443 sabitti). Güncellemeden önce biriken zombiler container yeniden başlayınca temizlenir.

### İç değişiklikler (davranış değişmedi)
- Panel: geliştirme bağımlılığı güncellendi — `source-map-js` 1.2.2 (CVE-2026-93749; panel çıktısı değişmez).

## [2.0.0] - 2026-10-01

Ayarların ve bildirim kanallarının panele taşındığı, panel gezinmesinin yenilendiği sürüm. Agent sürümü değişmedi: 1.0.0
agent'lar bu server'la olduğu gibi çalışır (ingest protokolü aynı).

### Öne çıkanlar
- Çalışma zamanı ayarları panelde: 19 ortam değişkeni Ayarlar → Sistem Ayarları'na taşındı ve yeniden başlatmadan uygulanıyor.
- SMTP ayarı ve alert'leri alan sistem sahipleri panelden yönetiliyor; "Deneme gönder" ile doğrulanıyor.
- Yeni bildirim modeli: alert'ler sistem sahiplerine, organizasyon zincirinin ve sunucunun kurallarındaki ek alıcılara gidiyor;
  her alıcı ayrı ileti alıyor. Varsayılan alıcılar kaldırıldı.
- Panel gezinmesi yenilendi: sabit üst çubuk (sayfa başlığı, seviye başına açık alert sayıları, hesap menüsü), açılır gruplu
  sol menü, kartlı Ayarlar girişi, sabit alt çubuk (sürüm ve kayan sistem uyarıları).
- Profil sayfası: herkes kendi adını ve telefonunu değiştirebiliyor.
- Alert'ler seviyeye göre süzülüyor; dar ekranda menüler ve tablolar düzeltildi.

### Güncellemeden önce
- **Bu bir major sürümdür (2.0.0):** 19 ortam değişkeni artık okunmuyor ve bildirimlerin kime gittiği değişti. Agent'lar
  etkilenmez: agent 1.x bu server'la olduğu gibi çalışır (ingest protokolü aynı).
- **Yedek al.** Migration `000005` (ayar, kanal ve sistem sahibi tabloları) açılışta uygulanır. Geri dönüş `.down.sql` ya da
  yedekle olur; `.down.sql` panelden girilen ayarları, SMTP ayarını ve sistem sahiplerini siler (`docs/DISTRIBUTION.md` §8.3).
  Migration, `email` dışında bir kanala bağlı bildirim kuralı bulursa açıklayıcı bir hatayla durur (API bunları hiç kabul
  etmediği için beklenmez).
- **Güncellemeden sonra panelde Ayarlar → Sistem Ayarları'nı doldur:** e-posta kanalı (SMTP) **kapalı** başlar ve **sistem
  sahibi yoktur**; bunlar yapılana kadar alert bildirimleri kimseye gitmez (panel bunu alt çubuktaki uyarı şeridiyle söyler).
  Bildirim kanalları'nda
  SMTP ayarını gir, "Deneme gönder" ile doğrula ve kanalı aç; Sistem sahipleri'ni ekle; Panel adresi'ni ve gerekiyorsa agent
  sürüm politikasını, saklama sürelerini, oturum sürelerini, hız sınırlarını ve log ayarlarını gir.
- **`.env`'den taşınan değişkenleri sil:** `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `SMTP_FROM`,
  `PANEL_BASE_URL`, `LATEST_AGENT_VERSION`, `MIN_SUPPORTED_AGENT_VERSION`, `METRICS_RETENTION_DAYS`,
  `AUDIT_RETENTION_DAYS`, `RESOLVED_ALERT_RETENTION_DAYS`, `ACCESS_TOKEN_TTL`, `REFRESH_TOKEN_TTL`,
  `RATE_LIMIT_AUTH_FAILURES_PER_MINUTE`, `RATE_LIMIT_INGEST_PER_MINUTE`, `LOG_LEVEL`, `LOG_ERROR_BODY_BYTES`,
  `LOG_FILE_MAX_AGE_DAYS`, `LOG_FILE_MAX_TOTAL_MB`. Değerleri aktarılmaz; ortamda dolu kalanlar açılışta
  `<AD> is no longer read; manage it from the panel (Settings)` uyarısıyla listelenir. Geçersiz bir değer artık açılışı durdurmaz.
- **Bildirim kurallarını gözden geçir:** kural olmayan kapsamlarda artık süper adminlere ve organizasyon yöneticilerine
  otomatik e-posta gitmiyor; sunucu kuralı da organizasyon kurallarını geçersiz kılmıyor, ikisi birlikte uygulanıyor.

### Eklendi
- **Panel: Ayarlar sayfası** (`settings.view` okur, `settings.manage` değiştirir; varsayılan olarak yalnızca süper admin):
  sistem sahipleri, bildirim kanalları, agent sürüm politikası, veri saklama, oturum ve hız sınırları, panel adresi ve loglama.
  Değişiklikler yeniden başlatmadan uygulanır, varsayılandan farklı ayarlar işaretlenir ve "Varsayılana dön" ile geri alınır.
  API: `GET/PATCH /api/v1/settings`, `POST /api/v1/settings/reset`.
- **Sistem sahipleri:** her alert'in bildirimini alan kişiler ya da ortak adresler (panel kullanıcısı olmaları gerekmez).
  E-posta ve telefon bir kez girilir, sahip kanal başına almak isteyip istemediğini seçer. API: `/api/v1/notification-owners`.
- **Bildirim kanalları panelden yönetiliyor:** e-posta (SMTP) ayarı ve şifresi veritabanında (şifre `SECRETS_ENCRYPTION_KEY`
  ile şifreli, API'den asla okunmaz); ayarı eksik kanal açılamıyor; **Deneme gönder** kayıtlı ayarla, kanal kapalıyken de
  hemen bir e-posta yolluyor; kanal başına sistem sahiplerine hangi seviyeden itibaren gönderileceği seçiliyor (ör. e-posta
  uyarı, SMS yalnızca kritik). API: `GET /api/v1/notification-channels`, `PATCH …/{channel}`, `POST …/{channel}/test` (başarısız
  denemede `502`, `code: channel_test_failed`), kural ekranı için `GET …/options` (`notification.view`).
- **Panel: "bildirimler kimseye gitmiyor" uyarısı:** e-posta kanalı kapalıysa ya da e-posta alan bir sistem sahibi yoksa alt
  çubuktaki uyarı şeridinde görünür.
- **Panel: sabit üst çubuk.** Sayfa başlığı (geri okuyla) üstte sabit duruyor; sağında açık alert'lerin bilgi / uyarı / kritik
  sayıları (tıklanınca o seviyenin açık alert'leri) ve hesap menüsü (şifre değiştir, çıkış yap) var.
- **Panel: sabit alt çubuk.** Solda tek sürüm satırı (`HealthBeat Server X.Y.Z`), yanında kayan sistem uyarıları şeridi
  (üzerine gelince durur; "hareketi azalt" tercihinde kaymaz). Panel ve server sürümü farklıysa uyarı burada çıkıyor.
- **Profil sayfası:** herkes kendi görünen adını ve telefonunu değiştirebiliyor (hesap menüsü → Profil); e-posta ve rolü
  yalnızca bir yönetici değiştirir. API: `PATCH /api/v1/me` (`full_name`, `phone`; izin gerekmez, denetim kaydında
  `user.update_self`).
- **Alert'ler seviyeye göre süzülüyor:** `GET /api/v1/alerts?level=info|warning|critical`; panelde Alert'ler sayfasında seviye
  süzgeci (`?seviye=`). `GET /api/v1/dashboard/summary` yanıtına `open_info_alerts` eklendi.
- **Ayar değişiklikleri loglanıyor ve denetim kaydına yazılıyor:** `settings.update`, `settings.reset`,
  `notification_channel.update`, `notification_channel.test`, `notification_owner.create|update|delete` (eski ve yeni
  değerleriyle; şifre yalnızca "ayarlı mı" olarak). Panel: denetim kaydında "Ayarlar" ve "Bildirim" filtreleri.
- **Doğrulama hataları alan adıyla:** geçersiz bir ayar `400` ve `fields` ile ilgili alanı adlandırıyor; panel hatayı alanın
  altında, alanın biriminde (ör. dakika) gösteriyor.

### Değişti
- **Bildirimler sistem sahiplerine ve ek alıcılara gidiyor.** Alıcılar sistem sahipleri, sunucunun organizasyonunun ve
  bütün üst organizasyonlarının kuralları ve sunucunun kendi kurallarının toplamı; hiçbiri diğerini ezmiyor. **Varsayılan
  alıcılar kaldırıldı:** kural yoksa süper adminlere ve organizasyon yöneticilerine otomatik e-posta gitmiyor. Aynı adres
  tek ileti alıyor.
- **Her alıcı ayrı ileti alıyor:** bir alert e-postasının `To:` satırında artık tek alıcı var, alıcılar birbirini görmüyor.
  Bildirim kuyruğuna alıcı başına bir satır yazılıyor; bir adresin hatası yalnızca onun iletisini yeniden denetiyor.
  Panel: alert ayrıntısında bildirimler olay bazında gruplanıyor, her alıcının durumu ayrı görünüyor.
- **Bildirim kuralları yalnızca açık ve kişiye giden kanallara yazılabiliyor;** kanalı kapatılan kurallar silinmiyor ama
  çalışmıyor (atlanıp loglanıyor). Kural listelerinde `channel_enabled` alanı var; panel "Kanal kapalı — kural çalışmıyor"
  gösteriyor ve seçilemeyen kanalları "(ayar gerekli)" / "(kapalı)" diye işaretliyor.
- **Ayarlar ortamdan değil veritabanından okunuyor:** e-posta (SMTP), panel adresi, agent sürüm politikası, saklama süreleri,
  token süreleri, hız sınırları, log seviyesi, hata gövdesi loglama ve log dosyası sınırları (yukarıdaki 19 değişken).
  Varsayılanlar aynı kaldı; token süreleri artık sınırlı (erişim 1 dk – 24 saat, oturum 1 saat – 90 gün ve erişimden uzun).
- **"En güncel agent" elle yönetiliyor:** server'a gömülü değil; ilk kurulumda `1.0.0`, yeni bir agent yayınlanınca
  Ayarlar → Sistem Ayarları → Agent sürümleri'nden giriliyor. `scripts/release.sh agent` artık server'da bir sürüm kontrolü yapmıyor.
- **Log dosyası açılışta, ayarlar okunana kadar hiçbir dosya silmiyor** (panelde uzatılmış bir log geçmişi yeniden
  başlatmada varsayılan sınırla silinmesin diye). Açılış ve migration logları her zaman `info` seviyesinde.

- **Panel: sol menü yeniden düzenlendi.** Özet ve Alert'ler doğrudan bağlantı; Organizasyonlar ve Kullanıcılar açılır
  "Yönetim" grubunda; Ayarlar en altta sabit. Ayarlar artık bir giriş sayfası: Sistem Eşikleri, Denetim Kaydı ve Sistem
  Ayarları kartları (her biri kendi iznine göre görünür). Sistem ayarlarının adresi `/settings/system` oldu.
- `GET /api/v1/dashboard/summary` yanıtındaki `open_alerts` artık bilgi seviyesindeki açık alert'leri de sayıyor.
- **Panel: dar ekranda yana kayan menüler** (sekmeler, bölüm menüleri, süzgeçler) seçili öğeyi görünür alana getiriyor,
  görünmeyen öğe kalan kenarı solduruyor ve fare tekerleğiyle kayıyor.

### Düzeltildi
- Panel (mobil): bildirim kurallarında uzun e-posta adresi sayfayı yana kaydırmıyor; Sistem sahipleri kartında açıklama ile
  düğme üst üste binmiyor; Özet'teki sunucu araması kartın dışına taşmıyor; çok satırlı metin kutuları diğer alanlarla aynı
  yazı tipini kullanıyor.

### Kaldırıldı
- 19 ortam değişkeni (bkz. "Güncellemeden önce") ve `version.LatestAgent`.

### İç değişiklikler (davranış değişmedi)
- `internal/settings` (ayar ve kanal servisleri: bellekte kilitsiz okuma, abonelerle yeniden başlatmadan uygulama); rate
  limiter, token servisi, saklama işi ve log dosyası çalışırken değiştirilebilir; `notify.Notifier` tek alıcılı; `version.Compare`.
- Panel: geliştirme bağımlılıkları güncellendi — `oxlint` 1.86, `@types/node` 24.19.0.

## [1.1.0] - 2026-09-27

Güvenilirlik, gözlemlenebilirlik ve güvenlik sürümü. Agent sürümü değişmedi: 1.0.0 agent'lar bu server'la olduğu gibi
çalışır (ingest protokolü aynı).

### Öne çıkanlar
- Alert bildirimleri kalıcı kuyruktan, yeniden denemeyle gidiyor; server yeniden başlasa da kaybolmuyor. Panelde alert
  ayrıntısında her bildirimin kime, ne zaman gittiği görünüyor.
- Onaylanan alert "sustur ama izle": aynı olay için tekrar alert ve e-posta açılmıyor, eşik altına inince çözülüyor.
- İstek kimliği, yapılandırılmış log, kalıcı log dosyası; hata yanıtlarında makine-okur `code` ve `request_id`.
- `GET /readyz`, `DB_MAX_CONNS`, audit ve çözülmüş alert saklama süreleri (varsayılan sonsuz).
- Go 1.27 ve güncel bağımlılıklar; `pgx` ve `x/text`'teki iki güvenlik açığı kapandı.
- Panel menü ve düğmeleri izinlere göre gösteriyor; rol değişikliği sayfa yenilenince yansıyor.

### Güncellemeden önce
- **Yedek al.** Bu sürüm üç migration içerir (`000002` tek aktif alert, `000003` bildirim kuyruğu, `000004` indeks);
  varsayılan olarak açılışta uygulanır (`AUTO_MIGRATE`). Eski sürüme yalnızca `HB_VERSION`'ı değiştirerek dönülemez:
  `.down.sql` dosyalarıyla ya da yedekten (`docs/DISTRIBUTION.md` §8.3).
- **Server ile paneli birlikte güncelle.** Yeni panel yalnızca bu server'da olan uçları kullanır (`/metrics/latest`,
  `/alerts/:id/notifications`, `/me` izinleri).
- **Paneli kendi kurulumunla çalıştırıyorsan:** panel container'ı artık düz HTTP `8080` yerine TLS ile `8443` dinler ve
  sertifikayı server'la ortak `certs` volume'ünden okur. Önündeki yük dengeleyici ya da proxy buna göre ayarlanmalı.
  Depodaki `docker-compose.yml` zaten günceldir (`HB_PANEL_PORT` varsayılanı `443`).
- **Log metinlerine göre alarm kurduysan** log biçimi değişti (seviyeli, yapılandırılmış; bazı satırların adı değişti,
  aşağıda "Değişti").
- **API'yi panel dışında kullanıyorsan:** hata mesajlarındaki "çakışma: " / "bulunamadı: " öneki kalktı; `fields`
  anahtarları iç içe map'lerde anahtarı da içeriyor.

### Eklendi
- **`AUDIT_RETENTION_DAYS` ve `RESOLVED_ALERT_RETENTION_DAYS`:** denetim kayıtlarının ve çözülmüş alert'lerin saklanma
  süresi (gün). **Varsayılan `0` = sonsuza kadar sakla**; güncelleme hiçbir kaydı silmez. Ayarlanırsa metrik saklamayla
  aynı saatlik iş parti parti siler; açık ve onaylanmış alert'lere dokunulmaz. Docker Compose `.env`'den aktarıyor.
  Migration `000004` yalnızca bir indeks ekler (`alerts_resolved_at_idx`); geri dönüş: `000004_…down.sql`
  (`docs/DISTRIBUTION.md` §8.3).
- **`GET /readyz`:** veritabanına ping atar; ulaşılabiliyorsa `200`, değilse `503` (`code: database_unavailable`). Yük
  dengeleyici/orkestratör denetimi içindir; `/healthz` yalnızca sürecin ayakta olduğunu söylemeye devam ediyor.
- **`DB_MAX_CONNS`:** veritabanı bağlantı havuzunun üst sınırı (varsayılan değişmedi: 4 ile CPU sayısından büyüğü).
  Açılışta `database pool max_conns=…` loglanıyor. Docker Compose `.env`'den aktarıyor.
- **Alert'in bildirim geçmişi (`GET /alerts/:id/notifications`):** her bildirim olayı (açılma, seviye değişimi, çözülme)
  için kanal, durum (`sent` / `pending` / `failed`), deneme sayısı, oluşturulma ve gönderilme/vazgeçilme zamanı, bir
  sonraki deneme ve gönderilen konu/gövde. Alıcı adresleri ve son hata yalnızca `notification.view` izniyle döner
  (diğerleri `recipient_count` görür). İzin `alert.view`, kapsam alert'in sunucusu. Alert listeleri (`GET /alerts`) artık
  `notification_status` taşıyor: en az bir bildirimi gitmediyse `failed`, bekleyen varsa `pending`, hepsi gittiyse `sent`;
  bildirimi yoksa alan yok.
- **Panel: alert ayrıntısı ve "Bildirim" sütunu.** Alert'ler sayfasında ve sunucunun "Alert'ler" sekmesinde her satırda
  bildirim durumu rozeti ve "Ayrıntı" düğmesi; açılan yan panel alert bilgilerini ve bildirim geçmişini (kimlere, ne zaman
  gitti ya da neden gitmedi; içerik açılıp görülebilir) gösteriyor.
- **`TRUSTED_PROXIES`:** server'ın `X-Forwarded-For` başlığına güvendiği reverse proxy'ler (virgülle ayrılmış IP, CIDR ya da
  docker'daki `panel` gibi bir host adı; host adları 30 sn'de bir, çözülemedikleri sürece 2 sn'de bir ve tanınmayan bir
  eşten `X-Forwarded-For`'lu istek gelince hemen yeniden çözülür). İstemci IP'si yalnızca istek bunlardan
  birinden geldiğinde başlıktan okunur; boşsa (bare-metal varsayılanı) her zaman TCP eşidir. Docker Compose varsayılanı
  `panel`. `0.0.0.0/0` gibi herkese güvenen aralıklar reddedilir. Ayrıntı: `docs/DEPLOYMENT.md`, "Hız sınırları ve istemci IP'si".
- **`GET /me` rolün izinlerini de döndürüyor:** yanıta eklemeli `permissions` alanı (ör. `["alert.acknowledge", "host.view", …]`,
  sıralı); istemci bir işlemi göstermeden önce rol adına değil izne bakabilir. Diğer alanlar değişmedi.
- **`GET /hosts/:id/metrics/latest`:** host'un en son ham metrik örneği (`/metrics` dizisinin bir elemanıyla aynı biçim;
  host hiç rapor vermediyse `204`). Aynı izin (`host.view`) ve erişim kuralı.
- **İstek kimliği (`X-Request-ID`):** her yanıt bir istek kimliği taşır (istekte geçerli bir tane gelirse korunur); o isteğin
  bütün log satırlarında `request_id` olarak yer alır, ayrıca `user_id`/`host_id`/`ip`. Kullanıcının gördüğü bir hata logda
  kimlikle bulunabilir.
- **Hata alan isteklerin ayrıntısı loga yazılıyor:** `4xx`/`5xx` yanıtlarda query, izin listesindeki başlıklar, istek gövdesi ve
  hata yanıtı; en fazla `LOG_ERROR_BODY_BYTES` bayt (varsayılan `4096`, `0` = kapalı). Adında `password`/`token`/`secret`
  geçen alanlar `[REDACTED]` olur, `Authorization`/`Cookie` hiç yazılmaz. Gövdeler e-posta gibi kişisel veri içerebilir.
- **`LOG_LEVEL`** (`debug|info|warn|error`, varsayılan `info`) ve **`LOG_FORMAT`** (`text|json`, varsayılan `text`).
  Docker Compose ikisini ve `LOG_ERROR_BODY_BYTES`'ı `.env`'den aktarır. Ayrıntı: `docs/DEPLOYMENT.md`, "Loglama".
- **Hata yanıtlarında makine-okur `code` ve `request_id`:** her hata yanıtı artık `{"error", "code", "request_id"}` taşıyor
  (`fields` doğrulama hataları için ayrıldı). Kod durum kodundan gelir (`validation_failed`, `unauthorized`, `forbidden`,
  `not_found`, `conflict`, `rate_limited`, `internal`); mevcut özel kodlar (`password_change_required`, `reset_link_invalid`)
  aynen kaldı. Eklemeli: `error` alanı değişmedi. CORS `X-Request-ID`'yi açığa çıkarıyor (ayrı origin'deki panel okuyabilir).
  Biçim: `docs/MIMARI.md` §7, "Hata yanıtları".
- **Panel: sunucu hatalarında (5xx) hata kimliği gösteriliyor:** mesajın sonunda `(hata kimliği: …)`; kullanıcı onu
  yöneticiye iletir, yönetici logda o kimlikle ayrıntıyı bulur. Kullanıcının düzeltebileceği 4xx hatalarında gösterilmez.
- **Kalıcı log dosyası (`LOG_FILE`):** log stdout'a ek olarak günlük dosyalara yazılıyor (`server-YYYY-MM-DD.log`, önceki
  günler `.log.gz`); HTTP istek/yanıt satırları ve uygulama satırları aynı dosyada, `request_id` ile. Bugün dahil son
  `LOG_FILE_MAX_AGE_DAYS` gün (varsayılan 14) tutuluyor, toplam `LOG_FILE_MAX_TOTAL_MB` (varsayılan 1024) aşılırsa en eski
  günler siliniyor. Docker Compose'da varsayılan olarak açık ve yeni `logs` volume'ünde: `down` ve sürüm güncellemelerinden
  sonra kalıyor (önceden log yalnızca container'daydı, her güncellemede sıfırlanıyordu). Bare-metal'de varsayılan kapalı.
  Ayrıntı: `docs/DEPLOYMENT.md`, "Kalıcı log dosyası".
- **Panic kurtarma:** bir istekteki beklenmeyen hata artık bağlantıyı düşürmek yerine `500` ve `request_id`'li JSON yanıt
  döndürüyor, yığın izi loga yazılıyor. Arka plan işleri (pull scheduler, offline izleyici, retention, token temizliği,
  istemci IP çözücüsü) panic'lerse loglanıp 5 sn sonra yeniden başlatılıyor; alert e-postası ya da tek bir host'un poll'u
  panic'lerse yalnızca o iş düşüyor.

### Değişti
- **Panel: menü ve düğmeler rol yerine izinlere göre gösteriliyor.** Panel `GET /me`'deki izin listesini kullanıyor
  (önceden rol adlarıyla server'ın izin tablosunu elle kopyalıyordu); `role_permissions` değişirse panel de uyar. Rol ya
  da izin değişikliği artık yeniden giriş beklemeden sayfa yenilenince yansıyor. Alert "Onayla" düğmesi yalnızca
  `alert.acknowledge` iznine, sunucu ayarlarındaki bölümler kendi izinlerine (`host.update`, `host.delete`,
  `threshold.edit`, `notification.edit`) göre görünüyor.
- **Container taban imajları güncellendi:** server ve certs-init `alpine` 3.21 → 3.24; panel `nginx-unprivileged`
  1.27 → 1.31, panelin derleme aşaması `node` 22 → 24 (LTS). CI'daki panel işi de Node 24 kullanıyor.
- **Kapanışta arka plan işleri bekleniyor:** `SIGTERM`'de HTTP kapandıktan sonra pull zamanlayıcısı, offline izleyici,
  temizlik işleri ve bildirim işçilerinin durması beklenir (en çok 5 sn), veritabanı havuzu ancak sonra kapanır; yarıda
  kalan bir sorgu kapanmış havuza çarpıp hata loglamaz. Yeni log satırı: `background jobs stopped` (süre aşılırsa
  `background jobs did not stop in time` ve bitmeyen işlerin adı).
- **Server Go 1.27 ile derleniyor** (önceden 1.22; desteği bitmişti). Yan etki: istek gövdesi hatalarında `fields`
  anahtarı iç içe map'lerde anahtarı da içeriyor (`thresholds.warning_level` → `thresholds.cpu.warning_level`).
- **Alert değerlendirmesi rapor başına daha az sorgu çalıştırıyor:** sunucunun aktif alert'leri, eşikleri ve disk seçimi
  her kalem (metrik, mount, container) için ayrı ayrı değil, rapor başına bir kez okunuyor. Durum değişmeyen bir rapor
  artık mount ve container sayısından bağımsız olarak 3 sorgu (önceden 4 mount ve 5 container'la 26); alert davranışı aynı.
- **İş kuralı hata mesajlarında "çakışma: " / "bulunamadı: " öneki kalktı:** ör. `çakışma: bu e-posta zaten kullanımda`
  → `bu e-posta zaten kullanımda`. Durum kodları aynı. Bazı 404 metinleri netleşti (`üst organizasyon bulunamadı`,
  bildirim kuralında `organizasyon, sunucu, kullanıcı ya da iletişim kişisi bulunamadı`); sunucu eşiklerindeki İngilizce
  "warning_level and critical_level are both required" mesajı Türkçeleşti.
- **Bildirimler kalıcı kuyruktan, yeniden denemeyle gidiyor.** Alert e-postaları önceden bellekteki bir kuyruktaydı:
  server yeniden başlarsa ya da çökerse bekleyenler kayboluyor, SMTP hatasında yeniden denenmiyor, kuyruk dolunca yeni
  bildirimler atılıyordu. Artık bildirim alert değişikliğiyle aynı transaction'da yeni `notification_outbox` tablosuna
  yazılıyor (kanal başına bir satır; hangi olay için — açılma, seviye değişimi, çözülme — ve hangi seviyede gittiği ayrıca
  tutuluyor); işçi başarısızlıkta 30 sn'den başlayıp en çok 1 saate kadar geri çekilerek en çok
  10 kez deniyor, sonra vazgeçip ERROR logluyor. Bildirim kuyruğa yazılamazsa (veritabanı hatası) alert yine
  kaydediliyor, yalnızca o olayın bildirimi gitmiyor (ERROR loglanıyor); sonraki bildirimler (ör. "ÇÖZÜLDÜ") normal gidiyor. Şifre sıfırlama ve "şifreniz değiştirildi" e-postaları da aynı kuyruktan gidiyor:
  sıfırlama bağlantısı yalnızca şifreli (`SECRETS_ENCRYPTION_KEY`) saklanıyor ve gönderilince silinmiş oluyor, bağlantının
  süresiyle birlikte geçersiz oluyor; henüz gitmemişken yeni bağlantı istenirse eskisi gönderilmiyor. Alert bildirimleri
  alert'leri durdukça gövdesiyle saklanıyor (alert'in bildirim geçmişi); şifre e-postaları ve alert'i silinmiş (sunucusu
  silinen) bildirimler 30 gün sonra siliniyor. Log: `alert engine: send email` ve `password reset: send mail to user failed`
  yerine `notification delivery failed; will retry` (WARN) / `… giving up` (ERROR); `mail queue full` satırı kalktı.
  **Bu sürüm bir migration içerir (`000003`, yeni tablo):** eski sürüme yalnızca `HB_VERSION`'ı değiştirerek dönülemez;
  geri dönüş `000003_notification_outbox.down.sql` + geçmiş satırının silinmesiyle (bekleyen bildirimler de silinir) ya
  da güncelleme öncesi yedekle (`docs/DISTRIBUTION.md` §8.3).
- **Agent raporu alımındaki ikincil hata satırları birleşti:** push ve pull artık aynı satırları yazıyor, `host_id` ve
  `source=push|pull` alanlarıyla: `ingest: store docker containers` (önceden `ingest metrics: insert docker containers` /
  `pull scheduler: store docker containers`) ve `ingest: mark host online` (önceden `ingest metrics: mark online` /
  `pull scheduler: mark host online`). Bu metinleri arayan alarm kuralın varsa güncelle.
- **Çözülemeyen istek gövdesinde hatalı alan adlandırılıyor:** mesaj yine `geçersiz istek gövdesi`, ama sorun bir alana
  bağlanabiliyorsa yanıt artık `fields` taşıyor: yanlış türde değer (`{"interval_seconds": "tam sayı olmalı"}`) ya da
  bilinmeyen alan (`{"colour": "bilinmeyen alan"}`). Eklemeli: `error`, `code` ve durum kodları değişmedi. Şifre ve token
  uçları (`/auth/refresh`, `/auth/logout`, `/me/password`, `/auth/reset-password`, `/users/:id/hosts/by-organization`)
  çözülemeyen gövdeye eskisi gibi kendi "… zorunlu" mesajlarını veriyor. Beklenmeyen hataların log satırlarının bir kısmı
  işlem adıyla yeniden adlandırıldı (ör. `lookup host` → `get disk alerts: lookup host`; `failure` alanı kalktı).
- **Arka plan loglarına seviye ve alan:** alert motoru, pull scheduler, offline izleyici, retention, TLS yenileme ve istemci
  IP çözücüsünün satırları artık hepsi INFO değil: veritabanı hataları ve gönderilemeyen alert e-postaları `ERROR`,
  ulaşılamayan pull agent / dolan e-posta kuyruğu / uygulanmamış kanal `WARN` (önceden `LOG_LEVEL=warn`'da kayboluyordu).
  Metne gömülü değerler alanlara ayrıldı (`host_id`, `alert_id`, `metric`, `subject`, `mount`). Ingest sırasında yazılan
  alert motoru satırları o isteğin `request_id`'sini, pull poll'undakiler `poll-…` kimliğini taşıyor; gönderilemeyen bir
  alert e-postasının satırı alert'i açan isteğin kimliğini taşıyor. Pull agent'ın hata yanıtından loga en fazla 1 KB yazılıyor.
- **İstek satırında `duration` → `duration_ms`:** süre artık milisaniye (üç ondalık) olarak yazılıyor; önceden JSON'da
  nanosaniye tam sayısı, text'te `58.367201ms` gibi bir metindi. Bu alanı okuyan sorgu ya da alarm kuralın varsa güncelle.
- **Docker Compose: `docker compose logs`'un kopyasına boyut sınırı.** Docker'ın varsayılan `json-file` sürücüsü container
  logunu hiç döndürmüyordu; disk zamanla dolabilirdi. Artık `db`, `server`, `panel` ve `mailpit` için servis başına en fazla
  `HB_DOCKER_LOG_MAX_FILE` × `HB_DOCKER_LOG_MAX_SIZE` (varsayılan 3 × 10 MB, eskiler gzip'li) tutuluyor; daha eski satırlar
  `docker compose logs`'ta görünmez. Server'ın kalıcı geçmişi `logs` volume'ündeki dosyalarda (`LOG_FILE`). Yeni sınır
  container yeniden oluşturulunca (`docker compose up -d`) uygulanır.
- **Log biçimi değişti:** satırlar artık seviyeli ve yapılandırılmış (`time=… level=INFO msg="…" key=value`, ya da
  `LOG_FORMAT=json`). İstek satırında durum koduna göre seviye (`5xx` ERROR, `4xx` WARN); başarılı agent raporları
  (`POST /api/v1/metrics`) ve `/healthz` artık yalnızca `LOG_LEVEL=debug`'da görünüyor. Log metinlerini arayan betik ya da
  alarm kuralların varsa güncelle (ör. `WARNING: no super_admin exists` → `level=WARN msg="no super_admin exists …"`).
- **Panel: sunucu detayının "Genel" sekmesi artık yalnızca son okumayı indiriyor** (`/metrics/latest`). Önceden anlık kartlar
  için son 24 saatin bütün ham satırlarını (30 sn aralıkta ~2.900, 10 sn'de ~8.600 satır, her biri disk listesiyle) indirip
  yalnızca sonuncusunu kullanıyordu. Geçmiş grafiği ("Detay") değişmedi.
- **`GET /hosts/:id/metrics` artık hiçbir zaman kovalama/ortalama yapmıyor** — aralıktaki her ham örneği olduğu
  gibi döndürüyor (`max_points` parametresi kaldırıldı). Önceden geniş aralıklarda (varsayılan 24 saat) yanıtı ~1000
  noktaya sığdırmak için zaman kovalarına gruplayıp cpu/ram ortalaması alıyordu; bu, panelin "Genel" sekmesindeki
  anlık kartların bile kısa süreli bir tepe noktasını (ör. bir alert'i tetikleyen okuma) komşu örneklerle ortalanmış
  göstermesine yol açıyordu.
- **Alert çözüldüğünde de e-posta gönderiliyor** (önceden yalnızca açılma/yükselme bildirilirdi); bu, eşik altına dönme,
  seçili/raporlanan mount'tan kaybolma, "disk kayboldu"nun mount geri gelince çözülmesi, container'ın rapordan
  kaybolması ve host'un tekrar çevrimiçi olması dahil **her** çözülme yolunda geçerli. Konu satırı çözülmede
  seviye yerine "ÇÖZÜLDÜ" yazıyor, görsel olarak ayrılsın diye.
- **Alert seviyesi değiştiğinde (uyarı ↔ kritik, iki yönde de) o anki seviyenin TÜM alıcılarına tekrar mail gönderiliyor**,
  daha önce başka seviyede bilgilendirilmiş olsalar bile: uyarı mailini görüp "vaktim var" diyen biri durumun
  kritiğe döndüğünden, ya da tersine gereksiz endişelenmemesi için kritikten uyarıya düştüğünde habersiz kalmıyor.
  Yalnızca aynı seviyede kalmak yeni e-posta üretmiyor.
- **E-posta başlığı ve içeriği yeniden biçimlendirildi:** konu artık `[HealthBeat] -- <SEVİYE/ÇÖZÜLDÜ> / <Organizasyon> /
  <Title>(<IP>) - <açıklama>.` biçiminde; gövdede "Sunucu:" bölümü organizasyon, title, hostname ve IP'yi birlikte veriyor
  (150+ sunucu arasında yalnızca title yeterli tanımlayıcı değildi). Değerler iki ondalık ve virgül ayracıyla, birimiyle
  (yüzde ya da restart sayısı) yazılıyor; zamanlar `DD.MM.YYYY HH:MM:SS (UTC)` biçiminde açık dilim etiketiyle. Çözülme
  e-postaları ayrıca "Çözülme:" ve "Çözüm Süresi:" satırlarını taşıyor. `PanelBaseURL` ayarlıysa e-postaya alert'e
  doğrudan giden bir panel bağlantısı ekleniyor.
- **Panel artık TLS'ini kendisi sonlandırır, server'la AYNI sertifikayı okuyarak** (`certs` volume'ü artık panele de
  mount edilir; `nginx`, server'ın certs-init'inin ürettiği ya da operatörün sağladığı `cert.pem`/`key.pem`'i doğrudan
  okur — düz HTTP hiç sunulmaz). Panel imajı bu yüzden server'ın sertifika grubuna (GID 10001) eklendi. `HB_PANEL_PORT`
  varsayılanı `8080` → `443`; `HB_PANEL_BIND` yine `0.0.0.0` (artık güvenli, çünkü panel her zaman HTTPS). Ayrıntı:
  `docs/DEPLOYMENT.md`, "Gerçek sertifika kullanmak".

### Düzeltildi
- **Bağımlılıklardaki iki güvenlik açığı kapandı:** `pgx` v5.7.0 → v5.11.0 (GO-2026-5004, dolar tırnaklı metinlerde yer
  tutucu karışması) ve `golang.org/x/text` v0.22.0 → v0.42.0 (GO-2026-5970, bozuk girdide sonsuz döngü). Diğer Go
  bağımlılıkları da güncellendi (`x/crypto` v0.57.0, `golang-jwt` v5.3.1, `x/sync`, `puddle`).
- **Aramada `%` ve `_` artık joker değil:** sunucu, alert ve kullanıcı aramalarında (`?q=`) `web_1` yalnızca içinde
  `web_1` geçenleri buluyor (önceden `webx1` de eşleşiyordu), `%` her şeyi getirmiyor.
- **Eşleşmesiz kullanıcı araması `null` yerine `[]` döndürüyor** (`GET /users?q=…`).
- **Onaylanan alert artık "sustur ama izle":** önceden onaylanan bir alert hiç çözülmüyor, metrik hâlâ eşiğin üstündeyse bir
  sonraki raporda (≈30 sn içinde) aynı olay için yeni bir alert ve yeni bir e-posta açılıyordu. Artık onaylanan alert çözülene
  kadar aktif kalıyor: yeni alert/e-posta açılmıyor; eşik altına inince (ya da mount/container kaybolunca, sunucu tekrar rapor
  verince) çözülüyor ve "ÇÖZÜLDÜ" e-postası gidiyor. Seviye **yükselirse** (uyarı → kritik) e-posta gidiyor ve onay kalkıyor
  (alert yeniden açık); düşerse onay korunuyor. Migration `000002`, "tek aktif alert" kuralını onaylanmışları da kapsayacak
  şekilde değiştiriyor ve eski davranışın bıraktığı kopyalarda (aynı sunucu + tür + konu için onaylanmış eski olay + yeniden
  açılmış olay) en yenisi dışındakileri çözülmüş sayıyor (e-posta gönderilmez). Özet ekranındaki "açık alert" sayısı yine
  yalnızca onaylanmamışları sayıyor. **Bu sürüm bir migration içerir:** 1.0.x'e yalnızca `HB_VERSION`'ı değiştirerek
  dönülemez (eski server bilmediği migration'ı görünce açılmaz); geri dönüş `000002_alert_acknowledged_active.down.sql` +
  geçmiş satırının silinmesiyle ya da güncelleme öncesi yedekle (`docs/DISTRIBUTION.md` §8.3).
- **Belgeler: geri alma adımları düzeltildi.** `docs/DISTRIBUTION.md` §8.3 ve `docs/COMPATIBILITY.md` kural 6, eski
  server'ın yeni şemayla açılabileceğini söylüyordu; migration aracı bunu bilerek reddediyor. Artık iki doğru yol
  (`.down.sql` ile veriyi koruyarak ya da yedekten) anlatılıyor.
- **Panel üzerinden gelen bütün kullanıcılar tek IP görünüyordu:** Docker Compose'da panel `/api/`'yi server'a proxy'lediği
  için server her isteği panel container'ının IP'sinden geliyor sanıyordu. Sonuçları: tek bir kişinin hatalı girişleri
  (dakikada ~10) **herkesin** girişini ve oturum yenilemesini 429 ile engelleyebiliyordu (yenileme düşünce oturumlar
  kapanıyordu), şifre sıfırlama sınırı herkes için ortaktı ve denetim kaydındaki IP her zaman container'ın adresiydi.
  Artık panel güvenilir proxy (`TRUSTED_PROXIES=panel`) olarak tanımlı ve gerçek istemci IP'si kullanılıyor; server'a
  doğrudan bağlanan birinin gönderdiği sahte `X-Forwarded-For` yok sayılıyor.

### İç değişiklikler (davranış değişmedi)
- Panel: geliştirme bağımlılıkları güncellendi — TypeScript 6 → 7, `vite` 8.3.1, `lucide-react` 1.48, `oxlint` 1.85,
  `@types/node` 24.13.6.
- Arka plan döngüleri `internal/jobs` çalıştırıcısında toplandı; süresi dolmuş token temizliği `httpapi`'den
  `retention.TokenPurger`'a taşındı.
- `staticcheck`'in bulduğu kullanılmayan kod (`routeScope` tipi, bir test yardımcısı) silindi.
- Store'daki satır okuma döngüleri `pgx.CollectRows` üstündeki ortak `collect` / `collectIDs` yardımcılarına taşındı; SQL'e
  gömülü rol adları parametre oldu. Çözülemeyen sunucu envanteri artık sessizce yutulmuyor, `hosts: decode inventory`
  uyarısıyla loglanıyor.
- Kullanıcı okumaları şifre hash'ini seçmiyor; hash yalnızca giriş ve şifre değiştirmede ayrı metotlarla
  (`GetByEmailWithHash`, `GetByIDWithHash`) okunuyor. Organizasyonun erişim bilgisi modelden `organizationResponse`'a taşındı.
- Store iş kuralı hataları adlandırılmış nedenler oldu (`store.ErrEmailTaken`, `ErrHostTitleTaken`…; `ErrNotFound` ya da
  `ErrConflict`'i sarar); Türkçe metinler ve durum kodları `httpapi/store_errors.go`'da tek tabloda.
- Alert motoru bölündü (`engine.go` değerlendirme, `dispatch.go` kuyruk ve teslim, `message.go` bildirim metni) ve depolara
  dar arayüzlerle bağlandı; bildirimler kanal arayüzünden (`notify.Notifier`, e-posta için `notify.EmailChannel`) gidiyor.
  Yeni bir kanal (SMS, Slack…) yeni bir `Notifier`'dır. E-posta metni ve kuyruk davranışı aynı.
- Push ve pull alımı ortak `internal/ingest` servisine taşındı: `Decode` (çözme + doğrulama) ve `Service.Record` (metrik,
  container'lar, çevrimiçi işareti, alert motoru) iki yolun da tek kopyası.
- Erişim kapsamı `internal/access` paketinde toplandı: istek başına bir `Scope`, organizasyon/sunucu atamalarını istek içinde
  bir kez okur (önceden aynı istekte denetim başına bir sorgu); handler'lardaki kapsam fonksiyonları ve rol `switch`'leri
  onu kullanıyor. Rol izinleri 60 sn bellekte tutuluyor (`role_permissions`'ı elle değiştirmek en geç bu süre sonra etkili).
- Handler'lar ortak hata akışına taşındı: her handler hatasını döndürüyor (`handle`), yoldaki kimlik (`pathID`), 404/403/409
  yanıtları ve 500'ün loglanması tek yerde; istek gövdeleri `bind[T]` ile çözülüp tipin `Validate()` kuralıyla doğrulanıyor.
  Sunucu/organizasyon/eşik/kişi/kural için "yükle + yetki denetle" blokları yardımcılara (`viewableHost`, `managedHost`,
  `managedOrg`…) toplandı. Yanıt mesajları ve durum kodları aynı.
- Kod yorumlarındaki eskimiş atıflar düzeltildi: artık var olmayan migration'lar (`000013`, `000016`) ve `PROGRESS.md`
  kararları yerine gerekçe yorumun kendisine yazıldı; pull secret'ın "düz metin saklanır" ve docker_restart'ın "alert'e
  bağlanmadı" ifadeleri güncel davranışa göre düzeltildi.

## [1.0.0] - 2026-09-22

İlk kararlı sürüm. Şema tek bir baseline migration'dır (`000001_baseline`); tasarımı `docs/VERITABANI.md`'de.

### Eklendi
- **Organizasyon ağacı:** organizasyonlar üst şirket → alt şirketler diye iç içe olur (`parent_organization_id`, `address`).
  Bir yöneticiyi organizasyona atamak o organizasyonu ve altındaki tüm dalı verir; üst zinciri yalnızca adıyla (bağlam) görür,
  kardeş dalları göremez. Ağacı yalnızca süper admin değiştirir; döngü engellenir.
- **İletişim kişileri:** organizasyonun başvurulacak kişileri (departman, unvan, yönetici, telefon/e-posta); panel kullanıcısı olmaları gerekmez.
- **Bildirim kuralları:** alert'in kime, hangi kanaldan ve en az hangi seviyeden gideceği; kapsam organizasyon ya da sunucu,
  alıcı panel kullanıcısı ya da iletişim kişisi. Kapsamda kural varsa yalnızca kurallar, yoksa varsayılan alıcılar (süper adminler +
  ilgili organizasyon yöneticileri, e-posta, `warning` ve üstü). Alert yükselince yalnızca yeni seviyeyle kural eşiği aşılan alıcılar
  ilk kez bilgilendirilir. Kanal olarak şimdilik e-posta uygulanmıştır (şema SMS/Slack/Discord/Telegram'a hazır).
- **Hiyerarşik eşikler:** sunucuya özel → organizasyon → üst şirketler (en yakın) → genel varsayılan; mount ve container başına eşikler.
- **Alert'ler:** tetiklendiği andaki ölçüm ve eşiği, onaylayan kullanıcıyı saklar; `info` seviyesi; "disk kayboldu" ve "sunucu çevrimdışı" olayları.
- **Kullanıcı profili:** ad soyad, telefon, iki faktörlü doğrulama alanları (henüz uygulanmadı, yalnızca saklanır); giriş e-postayla.
- **Sunucu:** panelde görünen ad (`title`, organizasyon içinde benzersiz) ile makinenin bildirdiği hostname ayrı; aynı makine kimliğini
  bildiren sunucular için çift kayıt uyarısı.
- **Roller ve izinler veritabanında:** `roles`, `permissions`, `role_permissions`.
- Push (`X-Host-ID` + token) ve pull (TLS, paylaşılan secret, özel CA) modları; sürüm/protokol uyumluluğu (`docs/COMPATIBILITY.md`).
- E-posta ile şifre sıfırlama, yönetici tarafından açılan hesaplar için zorunlu ilk şifre değişimi, refresh token rotasyonu, hız sınırları, denetim kaydı (IP dahil).
- Metrik saklama süresi (`METRICS_RETENTION_DAYS`), açılışta otomatik migration, TLS sertifikası yeniden yükleme.
- Panel: organizasyon ağacı, iletişim kişileri, bildirim kuralları, eşik mirası, kullanıcı profili, sunucu ekleme sihirbazı,
  özet süzgeçleri, sunucu detay sayfası (genel, sistem, Docker, alert'ler, ayarlar), agent sürüm durumu.
- Docker Compose dağıtımı (`server`, `panel`, `db`, sertifika üretici; geliştirme için Mailpit profili).
