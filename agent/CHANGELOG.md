# Agent değişiklik günlüğü

Biçim [Keep a Changelog](https://keepachangelog.com/) ilkelerini izler; sürümler [SemVer](https://semver.org/)'dir.
Agent'ın **kendi sürüm hattı** vardır: `agent/vX.Y.Z` etiketiyle yayınlanır (server ve panelden bağımsız; bkz.
`docs/DISTRIBUTION.md`). Her sürümün başlığı `## [X.Y.Z] - YYYY-AA-GG` biçimindedir: `scripts/release-notes.sh agent X.Y.Z`
release notlarını buradan çıkarır. Server ve panel: `server/CHANGELOG.md`. Uyumluluk kuralları: `docs/COMPATIBILITY.md`.
Davranışı değiştirmeyen iç düzenlemeler, bölümün sonundaki "İç değişiklikler (davranış değişmedi)" başlığında listelenir
(bkz. `CONTRIBUTING.md` §3).

## [Yayınlanmamış]

## [1.1.2] - 2026-12-28

Düzeltme sürümü: yeni özellik yok, protokol 4 aynı; server uyumluluğu 1.1.1 ile aynıdır.

### Düzeltildi
- Agent Go 1.27.5 ile derleniyor: Go 1.27.4 standart kütüphanesinde, agent'ın çağırdığı kodu etkileyen dört güvenlik
  açığı kapandı (`govulncheck` temiz).

### İç değişiklikler (davranış değişmedi)
- Kurulum betiği testi yavaş makinelerde kalmıyor (agent'a ilk rapor için daha uzun süre tanınıyor).
- Kurulum betiği testi dolu porttan ve sabit bekleme süresinden etkilenmiyor; test server'ı açılamazsa nedenini yazıyor.
- Paket testi gereksiz depo indirmesi yapmıyor, imaj indirmeyi yeniden deniyor ve düşen denetimin nedenini yazıyor.

## [1.1.1] - 2026-11-29

Düzeltme sürümü: yeni özellik yok, protokol 4 aynı; server uyumluluğu 1.1.0 ile aynıdır.

### Düzeltildi
- Paket yükseltmesi (deb/rpm) Türkçe locale'de (`tr_TR.UTF-8`) `agent.json`'daki düz token'ı algılamıyor ve
  `healthbeat-agent-setup encrypt` uyarısını basmıyordu (`[a-z]` aralığı bu locale'de `i`'yi kapsamaz). Kurulum betiği
  (`install.sh`) etkilenmiyordu.
- Agent Go 1.27.4 ile derleniyor: Go standart kütüphanesindeki `crypto/x509` güvenlik açığı (GO-2026-6809,
  ele geçirilmiş ara sertifikalara güvenilmesi) kapandı; bağlantı denetimi (`-check-connection`) ve server'a TLS
  bağlantısı bu kodu kullanıyor. Aynı sürümle `net/http` açığı (GO-2026-6859) da kapandı.

## [1.1.0] - 2026-10-14

Sistem sağlığı ve performans verilerinin (protokol 4) geldiği sürüm. Yeni verileri panelde görmek ve alert almak için
server 2.1.0 gerekir; server 2.0.0 yeni alanları yok sayar, mevcut metrikler aynen gelmeye devam eder.

### Öne çıkanlar
- Protokol 4: CPU ve bellek ayrıntısı, kaynak baskısı, disk ve ağ G/Ç'si, systemd servisleri, sıcaklık, RAID, kapasite
  sınırları, süreçler, bekleyen güncellemeler, saat senkronu ayrıntısı ve DNS yapılandırması.
- Yavaş kaynaklar (Docker, komut gerektiren envanter) arka planda toplanıyor: çok container'lı makinelerde rapor artık
  kaybolmuyor.
- Token `agent.json`'da makineye bağlı şifreli saklanıyor; `token` ve `encrypt` komutları.
- Kurulum sihirbazı yenilendi ve kaydetmeden önce bağlantıyı deniyor; `-check-connection` ile bağlantı sorunu adım adım
  bulunuyor.
- Kurulum betiği ve agent'ın kullanıcıya yazdıkları Türkçe; Go 1.27.2 ile derleniyor (Go 1.22'nin güvenlik açıkları
  kapandı).

### Güncellemeden önce
- Kurulum mesajlarını metin olarak arayan betikler varsa güncellenmeli (mesajlar Türkçe oldu; çalışma logları değişmedi).
- Yükseltme var olan düz token'ı şifrelemez (uyarı yazar; `encrypt` ile şifrelenir). Token şifrelendikten sonra 1.0.0'a
  geri dönülürse token `agent.json`'a düz yazılmalı: 1.0.0 şifreli değeri okuyamaz (`docs/DISTRIBUTION.md` §5.3).

### Eklendi
- **Protokol 4: sistem sağlığı ve performans verileri.** Hepsi yetkisiz okunur; okunamayan alan gönderilmez. Agent ingest
  protokolü 4 oldu. Panelde görmek ve alert almak için server'ın protokol 4'ü anlayan sürümü gerekir; yayımlanmış server'lar
  yeni alanları yok sayar (metrik kaybolmaz, panel "Server güncellenmeli" der), bilinmeyen alanı reddeden çok eski
  server'lara yeni alanlar çekirdek alanlarla yeniden denemede gönderilmez (`docs/COMPATIBILITY.md` §4).
  - CPU'da iowait ve steal payı, G/Ç'de takılı süreç sayısı (`cpu_detail`).
  - Bellek ayrıntısı: kullanılabilir bellek, önbellek, swap'a yazma/okuma hızı ve OOM (bellek yetmediği için öldürülen
    süreç) sayacı (`memory_detail`).
  - Kaynak baskısı (PSI): CPU, bellek ve G/Ç'de bekleme yüzdesi (`pressure`; PSI'ı kapalı çekirdeklerde gönderilmez).
  - Yazılım RAID dizilerinin durumu (`raid`: temiz, bozuk, yeniden kuruluyor, eşitleniyor).
  - Disk girdilerinde salt okunur bağlı olup olmadığı (`read_only`).
  - Container'ların Docker healthcheck sonucu ve üst üste başarısız deneme sayısı; durmuş container'ların çıkış kodu ve
    bellek yetmediği için öldürülüp öldürülmediği.
  - systemd servislerinin durumu (`services`): ad, açıklama, durum, ne zamandan beri, yeniden başlatma sayısı, açılışta
    etkin mi. Tam liste açılışta ve 5 dakikada bir; aradaki raporlarda yalnızca sorunlu (çökmüş, başlatılıyor, yeniden
    başlatma döngüsünde) ve son rapordan beri durumu değişen servisler. Kurulu olmayan (`not-found`) ve `masked` servisler
    raporlanmaz.
  - Fiziksel disk başına G/Ç (`disk_io`): okuma/yazma IOPS ve bayt/sn, ortalama gecikme, meşguliyet yüzdesi, kuyruk
    derinliği (`/proc/diskstats`, iostat'ın formülleri).
  - Ağ arayüzü başına trafik (`net_io`): gelen/giden bit/sn, hata ve düşen paket sayısı; `lo`, `docker0`, `veth*`,
    `br-*` (container iç trafiği) hariç. TCP yeniden gönderim oranı, kurulu bağlantı ve TIME_WAIT sayısı (`tcp`).
  - Oranlar iki rapor arasındaki farktır: agent'ın ilk raporunda ve sayaç geri gittiğinde (yeniden açılış) gönderilmez.
  - Sıcaklık sensörleri (`temperatures`; yalnızca fiziksel makinede): CPU paketi, en sıcak çekirdek (çekirdekler tek
    satırda), NVMe/SATA diskler ve diğerleri; donanımın bildirdiği üst ve kritik sınırlarla.
  - En çok CPU ve RAM kullanan 5 süreç grubu, toplam ve zombi süreç sayısı (`processes`, 60 sn'de bir). Yalnızca süreç
    adı gönderilir; komut satırı ve kullanıcı gönderilmez. CPU yüzdesi makinenin toplam kapasitesine göredir.
  - Bekleyen paket güncellemeleri ve güvenlik güncellemeleri (`updates`, saatte bir; yalnızca apt ailesi) ile paket
    listelerinin en son güncellendiği an.
  - Kapasite sınırları (`capacity`): açık dosya tanıtıcısı, bağlantı izleme tablosu ve görev sayısının sınırlarına göre
    doluluğu.
  - Saat senkronunun ayrıntısı (`time_sync`, 5 dakikada bir): hangi daemon (systemd-timesyncd, chrony, ntpd), NTP
    sunucusu, stratum, saat farkı, gecikme, jitter, kök mesafesi, son senkron zamanı, leap durumu ve kaynakların durumu
    (seçili, aday, yanlış zaman veriyor, ulaşılamıyor, kullanılamaz). timesyncd ayrıntısı systemd 240+ gerektirir.
  - DNS yapılandırması (`dns`, 5 dakikada bir; yalnızca bilgi, ad çözme denemesi yok): systemd-resolved mi doğrudan
    `resolv.conf` mu kullanıldığı, arayüz başına ve genel DNS sunucuları, o an kullanılan sunucu, yedek sunucular, arama
    ve yalnızca yönlendirme alanları, DNSSEC ve DNS-over-TLS ayarı; resolved'sız makinede `resolv.conf` seçenekleri.
- `--print-report`: agent'ın göndereceği tam raporu (protokol 4 alanları dahil) JSON olarak yazdırır; oranlar için iki
  ölçüm alır (~4 sn).
- **Token `agent.json`'da şifreli:** kurulum API token'ı (pull'da secret'ı) bu makinenin kimliğine bağlı şifreli yazar
  (`"enc:v1:…"`, anahtar `/etc/machine-id`'den türetilir); agent açılışta çözer. Kopyalanan dosyadan token okunamaz,
  başka makinede çözülmez. Düz değer çalışmaya devam eder (açılışta uyarı loglanır). Eklenen komutlar:
  `healthbeat-agent-setup token` (`install.sh token`) panelde yenilenen değeri verir; `healthbeat-agent-setup encrypt`
  (`install.sh encrypt`) config'te düz duranı aynen şifreler (hiçbir şey sormaz, zaten şifreliyse bir şey yapmaz); `-encrypt-token` bayrağı sırrı stdin'den okuyup şifreli hâlini yazar. Paket ve tarball
  yükseltmesi düz token'ı algılayınca config'e dokunmadan `encrypt` komutunu gösteren bir uyarı yazar. Bu özellikten önceki bir sürüme geri dönülürse token düz
  yazılmalı (`docs/DISTRIBUTION.md` §5.3).
- **Kurulum sihirbazı yenilendi** (`install.sh wizard`, seçeneksiz `healthbeat-agent-setup`): 6 adım (mod, server
  bağlantısı, bağlantı denemesi, izlenecekler, gelişmiş ayarlar, özet). Kaydetmeden önce girilen değerlerle server'a bir
  rapor gönderilir; adres çözülemez, porta ulaşılamaz, sertifikaya güvenilmez, sertifika adı uymaz ya da token reddedilirse
  ne yapılacağı sorulur (CA dosyası ver, adresi ya da token'ı yeniden gir, yine de kaydet). Diskler gerçek boyut ve
  dolulukla listelenip ok tuşları ve Boşluk ile seçiliyor; Docker yalnızca kuruluysa soruluyor. Geçersiz girişte aynı soru
  yeniden soruluyor. Var olan yapılandırmada mevcut değerler varsayılan; Enter token dahil değeri koruyor. Kurulumdan
  sonra ilk raporun gönderildiği journal'dan bekleniyor (~40 sn). Host id sorusu ve 401 mesajı host id'nin panelde nerede
  olduğunu (sunucunun Ayarlar → Bağlantı ve kimlik kartı) söylüyor.
- `-check-connection`: push yapılandırmasıyla adres çözme, port, TLS ve tek rapor gönderimini sırayla dener, ilk sorunu
  açıklar; çıkış kodu sorunun sınıfıdır. `-list-mounts`: raporlanabilecek diskleri (yol, dosya sistemi, boyut, doluluk)
  listeler.

### Değişti
- **Yavaş kaynaklar arka planda toplanıyor:** Docker ve envanterin komut gerektiren alanları (saat senkronu, başarısız
  servisler, Docker sürümü) kendi aralıklarıyla arka planda toplanıyor; rapor onları beklemiyor. Önceden toplama ve
  gönderim tek bir 15 sn'lik süreyi paylaşıyordu: çok container'lı makinelerde Docker toplaması süreyi doldurunca raporun
  tamamı (CPU, RAM, disk dahil) kayboluyordu. Gönderimin artık kendi 10 sn'lik süresi var. Pull modunda yanıt da yavaş
  kaynakları beklemeden dönüyor; agent sorgu aralığını gelen isteklerden öğreniyor (bkz. `docs/AGENT.md` §11).
- **Docker istatistikleri hızlandı:** daha önce görülmüş container'ların istatistiği tek örnekle (`one-shot`, Docker API
  1.41+) alınıyor ve CPU yüzdesi agent'ta hesaplanıyor; container başına ~2 sn'lik bekleme yalnızca ilk kez yapılıyor.
  Container inspect bilgisi durumu değişmedikçe önbellekten geliyor. Docker toplama hatası her döngüde değil, yalnızca
  durum değiştiğinde loglanıyor.

- **Kurulum betiği ve agent'ın kullanıcıya yazdıkları Türkçe:** `install.sh` (`--help`, hata, uyarı ve bilgi mesajları),
  paket kurulumunun uyarıları, `healthbeat-agent-setup`, agent `-help`, yapılandırma hataları ve `-check-config` çıktısı.
  Çalışma logları İngilizce kaldı. Bu mesajları metin olarak arayan betikler güncellenmeli.

### Düzeltildi
- Kurulum servisi `enable` + `restart` ile başlatıyor: servis zaten çalışıyorsa yeni yapılandırma ancak yeniden
  başlatmayla okunuyordu (`enable --now` çalışan servisi yeniden başlatmaz).
- `--ca-cert` ile kurulumda `agent.json`'da `ca_cert_file` ile sonraki alan aynı satıra yazılıyordu (JSON geçerliydi,
  yalnızca okunuşu bozuktu).
- Pull modunda aynı anda gelen iki istek CPU ölçümünün önceki örneğini birlikte değiştirebiliyordu; CPU toplayıcısı artık
  eşzamanlı çağrılara karşı korumalı.
- Proje MIT lisansıyla yayınlanıyor: `.deb`/`.rpm` paketlerinin lisans alanı `MIT` oldu, `LICENSE` dosyası paketlere
  (`/usr/share/doc/healthbeat/LICENSE`) ve tarball'a eklendi.
- Agent Go 1.27.2 ile derleniyor (önceden Go 1.22): Go 1.22'nin standart kütüphanesinde kalan güvenlik açıkları
  (`net/http`, HTTP/2, `crypto/tls`, `crypto/x509`, `net/textproto` ve diğerleri) kapandı. Davranış ve rapor alanları
  değişmedi; binary ~2 MB büyüdü. Kaynaktan derlemek için Go 1.27 gerekir.

### İç değişiklikler (davranış değişmedi)
- CI agent kodunu da staticcheck ve govulncheck ile denetliyor (önceden yalnızca server).
- `install_test.sh`: sihirbaz senaryoları `script` ile sahte terminalde çalışıyor (push ve pull, hatalı girişte yeniden
  sorma, yeniden yapılandırmada Enter, vazgeçme).
- `install_test.sh`: senaryoların kök dizinleri `mktemp` ile açılıyor; `$RANDOM` adları arada çakışıp testi dengesizleştiriyordu.

## [1.0.0] - 2026-09-22

İlk kararlı sürüm.

### Eklendi
- **Metrik toplama:** CPU, RAM ve mount başına disk (kullanım yüzdesi, toplam/boş, inode doluluğu); isteğe bağlı Docker
  container durumu (CPU, RAM, restart sayısı, çalışma süresi). Karar vermez: eşik ve alert server'dadır.
- **Push ve pull modu:** push'ta agent server'a `X-Host-ID` + Bearer token ile HTTPS üzerinden gönderir; pull'da agent
  yalnızca izin verilen server IP'lerinden, paylaşılan secret ile ve TLS üzerinden sorgulanır.
- **Donanım özeti ve makine envanteri (protokol 3):** CPU çekirdeği, toplam RAM, fiziksel diskler ve mount'ları, işletim sistemi,
  kernel, hostname, IP adresleri, sanallaştırma, uptime, yük, swap, saat senkronu, başarısız servisler, güvenlik modülü, Docker
  sürümü. Yalnızca yetkisiz okunabilen bilgiler; `/etc/machine-id` yalnızca uygulamaya özgü özet olarak gider. `--print-inventory`
  bu envanteri yapılandırmasız JSON olarak yazdırır.
- **Sürüm uyumluluğu:** her istekte agent sürümü ve protokolü bildirilir; server bilinmeyen alanı reddetmez, agent eski bir
  server'da çekirdek alanlara geri döner (bkz. `docs/COMPATIBILITY.md`).
- **Kurulum ve dağıtım:** `.deb` / `.rpm` paketleri (amd64, arm64) ve tarball + `install.sh`; `install`, `upgrade` (otomatik
  geri alma korumalı), `rollback`, `uninstall`, `configure`; systemd unit'i sertleştirilmiş; imzalı (`SHA256SUMS.asc`) release.
- `--check-config`, `--version`.
