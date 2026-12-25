# Güvenlik

## Açık bildirme

Bir güvenlik açığı bulduysan **herkese açık issue ya da PR açma.** GitHub'da bu deponun **Security → Report a
vulnerability** sayfasından özel olarak bildir. Şunları yaz:

- etkilenen parça (server, panel, agent, kurulum) ve sürüm,
- adım adım nasıl yeniden üretildiği,
- saldırganın ne elde ettiği ve bunun için neye ihtiyacı olduğu (ör. operatör hesabı, ağ erişimi).

Yalnızca kendi kurulumunda dene; başkasına ait bir kurulumu test etme. Gerçek token, şifre ya da müşteri verisi gönderme.

## Desteklenen sürümler

Güvenlik düzeltmeleri server + panel ve agent hatlarının **son sürümüne** gelir. İki hat ayrı yayınlanır; düzeltmeler
`server/CHANGELOG.md` ve `agent/CHANGELOG.md`'de yazar.

## Güven sınırları

Server'a gelen her şey denetlenir; hangi parçanın neye güvendiği:

```mermaid
flowchart LR
    B[Tarayıcı] -- "1 · e-posta + şifre, access token" --> P[Panel<br/>nginx]
    P -- "/api/" --> S[Server]
    A1[Push agent] -- "2 · sunucu kimliği + token" --> S
    S -- "3 · pull secret" --> A2[Pull agent]
    S --> D[(PostgreSQL)]
    S -- "4 · alert e-postası" --> M[SMTP]
```

| Sınır | Nasıl korunur |
| --- | --- |
| 1 · Kullanıcı → server | Her istekte güncel rol, izin ve kapsam denetimi; başarısız girişte IP ve hesap başına sınır |
| 2 · Push agent → server | Sunucu başına rastgele token (server'da yalnızca özeti); rapordaki değerler ve liste boyları sınırlı |
| 3 · Server → pull agent | Yalnızca sunucunun kayıtlı IP'sine bağlanılır, yönlendirme izlenmez; sertifika doğrulaması `PULL_CA_CERT_FILE` ile açılır |
| 4 · Server → e-posta | SMTP şifresi ve pull secret'lar veritabanında şifreli; sıfırlama bağlantısı tek kullanımlık |

İzlenen bir makinenin ele geçirilebileceği varsayılır: agent kendi sunucusu dışında hiçbir şeyi okuyamaz ya da
değiştiremez. Ayrıntılar: `docs/MIMARI.md` bölüm 4 ve 5, `docs/DEPLOYMENT.md` bölüm 2 ve 3.
