#!/usr/bin/env bash
# install.sh testleri. Ana makineye hiçbir şey kurulmaz: her çalıştırma atılabilir bir
# dizinle --root kullanır. Üretilen yapılandırma sonra GERÇEK agent binary'sine
# (../cmd/agent'tan derlenir) verilir; onu kabul etmeli ve pull modunda üretilen
# sertifikayla gerçekten TLS üzerinden servis vermelidir.
#
#   ./install_test.sh          (needs: go, openssl, curl, python3)
set -uo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")"

WORK="$(mktemp -d)"
trap 'kill $(jobs -p) 2>/dev/null; rm -rf "$WORK"' EXIT
FAILS=0 PASSES=0

pass() { PASSES=$((PASSES + 1)); }
fail() { FAILS=$((FAILS + 1)); echo "FAIL: $*"; }
check() { local desc="$1"; shift; if "$@" >/dev/null 2>&1; then pass; else fail "$desc"; fi; }
mode_of() { stat -c '%a' "$1"; }
# free_port: şu anda açılabilen bir port yazar. Giden bağlantıların yerel portlarıyla çakışmamak için geçici port
# aralığının (32768+) altından seçilir.
free_port() {
  python3 - <<'PY'
import random, socket
for port in random.sample(range(20000, 32768), 200):
    with socket.socket() as s:
        try:
            s.bind(("127.0.0.1", port))
        except OSError:
            continue
    print(port)
    break
else:
    raise SystemExit("no free port found")
PY
}

echo "building the agent..."
( cd .. && go build -o "$WORK/healthbeat-agent" ./cmd/agent ) || { echo "cannot build the agent"; exit 2; }
BIN="$WORK/healthbeat-agent"

TOKEN="AbCdEfGhIjKlMnOpQrStUvWxYz0123456789_-abcd"
SECRET="Zy9XwVuTsRqPoNmLkJiHgFeDcBa_-0987654321zzzz"
UUID="123e4567-e89b-12d3-a456-426614174000"

# run_install ARGS... -> OUT'u (stdout+stderr) ve RC'yi ayarlar; ROOT önceden ayarlanmadıkça her çağrı taze bir kök alır.
# mktemp: $RANDOM ile adlandırılan kökler ~45 senaryoda arada çakışıp önceki senaryonun dosyalarını taşıyordu.
new_root() { ROOT="$(mktemp -d "$WORK/root.XXXXXX")"; }
run_install() {
  OUT="$(./install.sh install --root "$ROOT" --binary "$BIN" --no-start "$@" </dev/null 2>&1)"
  RC=$?
}
expect_rejected() { # expect_rejected "açıklama" "beklenen mesaj parçası" ARGS...
  local desc="$1" frag="$2"; shift 2
  new_root; run_install "$@"
  if [[ $RC -ne 0 && "$OUT" == *"$frag"* && ! -e "$ROOT/etc/healthbeat/agent.json" ]]; then pass
  else fail "$desc (rc=$RC, config written: $([[ -e $ROOT/etc/healthbeat/agent.json ]] && echo yes || echo no), output: $OUT)"; fi
}

# ------------------------------------------------------------------ push: sorunsuz yol
new_root
HEALTHBEAT_API_TOKEN="$TOKEN" run_install --mode push --server-url https://api.example.com/ --host-id "$UUID" --interval 15 --disk-mounts /,/data --insecure-skip-verify
[[ $RC -eq 0 ]] && pass || fail "push install failed: $OUT"
CONF="$ROOT/etc/healthbeat/agent.json"
check "config is valid JSON" python3 -c "import json,sys; json.load(open('$CONF'))"
check "config has the expected fields" python3 - <<PY
import json
c = json.load(open("$CONF"))
assert c["mode"] == "push" and c["server_url"] == "https://api.example.com"  # sondaki eğik çizgi kırpıldı
assert c["host_id"] == "$UUID" and c["api_token"].startswith("enc:v1:") and c["interval_seconds"] == 15  # bu makineye bağlı şifreli
assert c["disk_mounts"] == ["/", "/data"] and c["insecure_skip_verify"] is True
PY
[[ "$(mode_of "$CONF")" == 640 ]] && pass || fail "config mode is $(mode_of "$CONF"), want 640 (it holds a credential)"
[[ "$(mode_of "$ROOT/etc/healthbeat")" == 750 ]] && pass || fail "config dir mode is $(mode_of "$ROOT/etc/healthbeat"), want 750"
[[ "$(mode_of "$ROOT/usr/local/bin/healthbeat-agent")" == 755 ]] && pass || fail "binary mode"
[[ "$(mode_of "$ROOT/etc/systemd/system/healthbeat-agent.service")" == 644 ]] && pass || fail "unit mode"
[[ "$OUT" != *"$TOKEN"* ]] && pass || fail "the API token was printed by the installer"
! grep -q "$TOKEN" "$CONF" && pass || fail "the API token was written to the config in plain text"
[[ ! -e "$ROOT/etc/systemd/system/healthbeat-agent.service.d" ]] && pass || fail "docker drop-in present without --docker"

# Gerçek agent bu yapılandırmayı kabul etmeli ve çalışmaya devam etmeli (yalnızca server'a ulaşamayacak).
timeout 2 "$BIN" -config "$CONF" >"$WORK/push.log" 2>&1; rc=$?
[[ $rc -eq 124 ]] && pass || fail "the real agent rejected the generated push config (rc=$rc): $(head -3 "$WORK/push.log")"

# ------------------------------------------------------------------ girdiler ve seçenek biçimleri
new_root; printf '%s\n' "$TOKEN" >"$WORK/token"
run_install --mode push --server-url https://h.example.com:8443 --host-id "$UUID" --token-file "$WORK/token"
[[ $RC -eq 0 ]] && grep -q '"api_token": "enc:v1:' "$ROOT/etc/healthbeat/agent.json" && pass || fail "--token-file: $OUT"
python3 -c "import json;c=json.load(open('$ROOT/etc/healthbeat/agent.json'));assert c['interval_seconds']==30 and c['disk_mounts']==['/'] and c['insecure_skip_verify'] is False" && pass || fail "defaults (interval 30, mount /, verify on)"

new_root; run_install --mode push --server-url https://h.example.com --host-id "$UUID" --docker <<<"" 2>/dev/null
HEALTHBEAT_API_TOKEN="$TOKEN" run_install --mode push --server-url https://h.example.com --host-id "$UUID" --docker
[[ $RC -ne 0 && "$OUT" == *"'docker' grubu yok"* || -f "$ROOT/etc/systemd/system/healthbeat-agent.service.d/docker.conf" ]] && pass || fail "--docker: $OUT"

# disk_mounts: "auto" (her gerçek dosya sistemi) tek başına ve açık yollarla karışık; gerçek agent bunları kabul eder
for mounts in auto /,auto; do
  new_root; HEALTHBEAT_API_TOKEN="$TOKEN" run_install --mode push --server-url https://a.example.com --host-id "$UUID" --disk-mounts "$mounts"
  exp="$(python3 -c "print(repr('$mounts'.split(',')))")"
  python3 -c "import json;assert json.load(open('$ROOT/etc/healthbeat/agent.json'))['disk_mounts']==$exp" && pass || fail "--disk-mounts $mounts not written as $exp: $OUT"
  timeout 2 "$BIN" -config "$ROOT/etc/healthbeat/agent.json" >"$WORK/auto.log" 2>&1; rc=$?
  [[ $rc -eq 124 ]] && pass || fail "the real agent rejected disk_mounts $mounts (rc=$rc): $(head -2 "$WORK/auto.log")"
done

# ------------------------------------------------------------------ reddedilenler
export HEALTHBEAT_API_TOKEN="$TOKEN"
expect_rejected "plain http server url"      "geçersiz --server-url"  --mode push --server-url http://api.example.com --host-id "$UUID"
expect_rejected "url with a path"            "geçersiz --server-url"  --mode push --server-url https://api.example.com/v1 --host-id "$UUID"
expect_rejected "url injecting JSON"         "geçersiz --server-url"  --mode push --server-url 'https://a.com","x":"' --host-id "$UUID"
expect_rejected "malformed host id"        "geçersiz --host-id"    --mode push --server-url https://a.example.com --host-id not-a-uuid
expect_rejected "interval 0"                 "--interval"            --mode push --server-url https://a.example.com --host-id "$UUID" --interval 0
expect_rejected "interval text"              "--interval"            --mode push --server-url https://a.example.com --host-id "$UUID" --interval fast
expect_rejected "mount with a quote"         "geçersiz disk"    --mode push --server-url https://a.example.com --host-id "$UUID" --disk-mounts '/data"x'
expect_rejected "relative mount"             "geçersiz disk"    --mode push --server-url https://a.example.com --host-id "$UUID" --disk-mounts data
expect_rejected "AUTO in capitals is not auto" "geçersiz disk"    --mode push --server-url https://a.example.com --host-id "$UUID" --disk-mounts AUTO
expect_rejected "invalid mode"               "push ya da pull olmalı" --mode carrier-pigeon
expect_rejected "unknown option"             "bilinmeyen seçenek"    --mode push --frobnicate
expect_rejected "option without value"       "bir değer ister"       --mode push --server-url
HEALTHBEAT_API_TOKEN='short' expect_rejected "short token"   "geçersiz API token"  --mode push --server-url https://a.example.com --host-id "$UUID"
HEALTHBEAT_API_TOKEN='aaaaaaaaaaaaaaaaaaaaaaaa"; rm -rf /; "' expect_rejected "token with shell/JSON metacharacters" "geçersiz API token" --mode push --server-url https://a.example.com --host-id "$UUID"
( unset HEALTHBEAT_API_TOKEN; expect_rejected "no token, not interactive" "API token eksik" --mode push --server-url https://a.example.com --host-id "$UUID" )
new_root; OUT="$(./install.sh install --root "$ROOT" --binary "$WORK/nope" --mode push --server-url https://a.example.com --host-id "$UUID" </dev/null 2>&1)"; RC=$?
[[ $RC -ne 0 && "$OUT" == *"binary'si bulunamadı"* ]] && pass || fail "missing binary: $OUT"
OUT="$(./install.sh install --root "$WORK" 2>&1 </dev/null)"; [[ "$OUT" == *"Mod"* || "$OUT" == *"eksik"* ]] && pass || fail "no mode, non-interactive: $OUT"
OUT="$(./install.sh explode 2>&1)"; [[ "$OUT" == *"bilinmeyen eylem"* ]] && pass || fail "unknown action: $OUT"
[[ "$(id -u)" -eq 0 ]] || { OUT="$(./install.sh install --mode push 2>&1 </dev/null)"; [[ "$OUT" == *"root olarak çalıştırın"* ]] && pass || fail "non-root without --root should refuse: $OUT"; }

# mevcut yapılandırma: reddet, sonra --force ile yedekle
new_root; run_install --mode push --server-url https://a.example.com --host-id "$UUID"
first_ok=$RC
run_install --mode push --server-url https://b.example.com --host-id "$UUID"
[[ $first_ok -eq 0 && $RC -ne 0 && "$OUT" == *"zaten var"* ]] && grep -q a.example.com "$ROOT/etc/healthbeat/agent.json" && pass || fail "existing config must not be overwritten silently: $OUT"
run_install --mode push --server-url https://b.example.com --host-id "$UUID" --force
[[ $RC -eq 0 ]] && grep -q b.example.com "$ROOT/etc/healthbeat/agent.json" && ls "$ROOT"/etc/healthbeat/agent.json.bak.* >/dev/null 2>&1 && pass || fail "--force should replace the config and keep a backup: $OUT"

# ------------------------------------------------------------------ pull: üretilen sertifika + GERÇEK agent TLS üzerinden
PORT="$(free_port)" || exit 2
new_root
HEALTHBEAT_PULL_SECRET="$SECRET" run_install --mode pull --listen "127.0.0.1:$PORT" --allowed-ips 127.0.0.1,::1,10.0.0.0/8
[[ $RC -eq 0 ]] && pass || fail "pull install failed: $OUT"
PCONF="$ROOT/etc/healthbeat/agent.json"
python3 - <<PY && pass || fail "pull config contents"
import json
c = json.load(open("$PCONF"))
assert c["mode"] == "pull" and c["listen_addr"] == "127.0.0.1:$PORT" and c["pull_endpoint"] == "/api/v1/status"
assert c["pull_secret"].startswith("enc:v1:") and c["allowed_server_ips"] == ["127.0.0.1", "::1", "10.0.0.0/8"]
assert c["tls_cert_file"] == "/etc/healthbeat/tls/cert.pem" and c["tls_key_file"] == "/etc/healthbeat/tls/key.pem"
PY
[[ "$(mode_of "$ROOT/etc/healthbeat/tls/key.pem")" == 640 ]] && pass || fail "private key mode is $(mode_of "$ROOT/etc/healthbeat/tls/key.pem"), want 640"
check "generated certificate parses" openssl x509 -in "$ROOT/etc/healthbeat/tls/cert.pem" -noout
[[ "$OUT" != *"$SECRET"* ]] && pass || fail "the pull secret was printed by the installer"

# Yapılandırma gerçek /etc yollarına işaret eder; test çalıştırması için onları hazırlık köküne yönlendir.
sed "s#/etc/healthbeat#$ROOT/etc/healthbeat#g" "$PCONF" >"$WORK/pull-test.json"
"$BIN" -config "$WORK/pull-test.json" >"$WORK/pull.log" 2>&1 &
AGENT=$!
up=0; for _ in $(seq 1 50); do curl -sk -o /dev/null "https://127.0.0.1:$PORT/api/v1/status" 2>/dev/null && { up=1; break; }; sleep 0.1; done
[[ $up -eq 1 ]] && pass || fail "the real agent did not come up with the generated config/certificate: $(head -3 "$WORK/pull.log")"
code=$(curl -sk -o "$WORK/status.json" -w '%{http_code}' -H "Authorization: Bearer $SECRET" "https://127.0.0.1:$PORT/api/v1/status")
[[ "$code" == 200 ]] && python3 -c "import json;d=json.load(open('$WORK/status.json'));assert 0<=d['cpu_usage_pct']<=100 and 'disk' in d" && pass || fail "status with the right secret: HTTP $code"
code=$(curl -sk -o /dev/null -w '%{http_code}' -H "Authorization: Bearer wrong-wrong-wrong-wrong" "https://127.0.0.1:$PORT/api/v1/status")
[[ "$code" == 401 ]] && pass || fail "wrong secret should be 401, got $code"
# Go, TLS portuna gelen düz HTTP'ye istemciye HTTPS kullanmasını söyleyen bir 400 ile yanıt verir; önemli olan hiçbir metriğin dönmemesidir.
code=$(curl -s -o "$WORK/plain.txt" -w '%{http_code}' --max-time 2 -H "Authorization: Bearer $SECRET" "http://127.0.0.1:$PORT/api/v1/status")
[[ "$code" != 200 ]] && ! grep -q cpu_usage_pct "$WORK/plain.txt" && pass || fail "metrics were served over plain HTTP (HTTP $code)"
kill "$AGENT" 2>/dev/null; wait "$AGENT" 2>/dev/null

# pull ret durumları ve özel sertifika
unset HEALTHBEAT_API_TOKEN; export HEALTHBEAT_PULL_SECRET="$SECRET"
expect_rejected "pull without allowed ips"   "eksik"            --mode pull --listen 127.0.0.1:9443
expect_rejected "privileged port"            "1024"             --mode pull --allowed-ips 10.0.0.1 --listen 0.0.0.0:443
expect_rejected "garbage allowed ip"         "izin verilen IP"  --mode pull --allowed-ips '10.0.0.1"x'
expect_rejected "bad listen"                 "adres:port"       --mode pull --allowed-ips 10.0.0.1 --listen 9443
expect_rejected "bad endpoint"               "geçersiz --endpoint" --mode pull --allowed-ips 10.0.0.1 --endpoint 'status?x'
expect_rejected "cert without key"           "okunabilir dosya" --mode pull --allowed-ips 10.0.0.1 --tls-cert "$WORK/none.pem"
HEALTHBEAT_PULL_SECRET="tooshort" expect_rejected "short pull secret" "geçersiz pull secret" --mode pull --allowed-ips 10.0.0.1

openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 -subj /CN=mine -keyout "$WORK/my.key" -out "$WORK/my.crt" 2>/dev/null
new_root; run_install --mode pull --allowed-ips 10.0.0.1 --tls-cert "$WORK/my.crt" --tls-key "$WORK/my.key"
cmp -s "$WORK/my.crt" "$ROOT/etc/healthbeat/tls/cert.pem" && cmp -s "$WORK/my.key" "$ROOT/etc/healthbeat/tls/key.pem" && [[ "$(mode_of "$ROOT/etc/healthbeat/tls/key.pem")" == 640 ]] && pass || fail "supplied certificate was not installed as-is with a private key mode: $OUT"

# ------------------------------------------------------------------ özel CA ile push (gerçek agent, gerçek TLS server'ı)
new_root
run_install_env() { HEALTHBEAT_API_TOKEN="$TOKEN" run_install "$@"; }
unset HEALTHBEAT_PULL_SECRET; export HEALTHBEAT_API_TOKEN="$TOKEN"

# openssl ile yapılmış, 127.0.0.1 için geçerli bir CA ve server sertifikası.
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 -subj /CN=Test-CA -keyout "$WORK/ca.key" -out "$WORK/ca.crt" 2>/dev/null
openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -subj /CN=server -keyout "$WORK/srv.key" -out "$WORK/srv.csr" 2>/dev/null
openssl x509 -req -in "$WORK/srv.csr" -CA "$WORK/ca.crt" -CAkey "$WORK/ca.key" -CAcreateserial -days 1 -out "$WORK/srv.crt" \
  -extfile <(printf 'subjectAltName=IP:127.0.0.1\nextendedKeyUsage=serverAuth\n') 2>/dev/null

cat >"$WORK/tls_server.py" <<PY
import http.server, os, ssl
class H(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        self.rfile.read(int(self.headers.get("Content-Length", 0)))
        open("$WORK/pushes.log", "a").write("%s %s\n" % (self.path, self.headers.get("Authorization")))
        self.send_response(204); self.end_headers()
    def log_message(self, *a): pass
ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); ctx.load_cert_chain("$WORK/srv.crt", "$WORK/srv.key")
srv = http.server.HTTPServer(("127.0.0.1", 0), H); srv.socket = ctx.wrap_socket(srv.socket, server_side=True)
with open("$WORK/tls_server.port.tmp", "w") as f: f.write(str(srv.server_address[1]))
os.rename("$WORK/tls_server.port.tmp", "$WORK/tls_server.port")
srv.serve_forever()
PY
# start_tls_server: test server'ını başlatır; TLSSRV'yi ve işletim sisteminin verdiği portla CAPORT'u ayarlar.
# Server açılamazsa sonraki hatalar agent'ın hatası gibi görüneceği için test burada durur.
start_tls_server() {
  rm -f "$WORK/tls_server.port"
  python3 "$WORK/tls_server.py" >"$WORK/tls_server.log" 2>&1 &
  TLSSRV=$!
  for _ in $(seq 1 100); do [[ -s "$WORK/tls_server.port" ]] && break; kill -0 "$TLSSRV" 2>/dev/null || break; sleep 0.1; done
  [[ -s "$WORK/tls_server.port" ]] || { echo "the TLS test server did not start: $(tail -3 "$WORK/tls_server.log")"; exit 2; }
  CAPORT="$(cat "$WORK/tls_server.port")"
}
start_tls_server

run_install --mode push --server-url "https://127.0.0.1:$CAPORT" --host-id "$UUID" --interval 1 --ca-cert "$WORK/ca.crt"
[[ $RC -eq 0 ]] && pass || fail "--ca-cert install failed: $OUT"
CACONF="$ROOT/etc/healthbeat/agent.json"
python3 -c "import json;c=json.load(open('$CACONF'));assert c['ca_cert_file']=='/etc/healthbeat/ca.pem' and c['insecure_skip_verify'] is False" && pass || fail "config does not reference the CA file"
grep -q '^  "insecure_skip_verify": false,$' "$CACONF" && pass || fail "ca_cert_file and insecure_skip_verify share a line: $(cat "$CACONF")"
cmp -s "$WORK/ca.crt" "$ROOT/etc/healthbeat/ca.pem" && [[ "$(mode_of "$ROOT/etc/healthbeat/ca.pem")" == 644 ]] && pass || fail "CA certificate not installed as-is (mode $(mode_of "$ROOT/etc/healthbeat/ca.pem" 2>/dev/null))"

# run_agent_until CONFIG LOG COUNT PATTERN FILE: gerçek agent'ı, FILE'da PATTERN'e uyan COUNT satır görülünce durdurur.
# Sonucu denetlemez. En çok 20 sn bekler: agent ilk raporda yavaş kaynakları 3 sn'ye kadar bekleyebilir.
run_agent_until() {
  local config="$1" log="$2" count="$3" pattern="$4" file="$5" deadline=$((SECONDS + 20)) seen
  "$BIN" -config "$config" >"$log" 2>&1 &
  AGENT=$!
  while [[ $SECONDS -lt $deadline ]]; do
    seen="$(grep -c -- "$pattern" "$file" 2>/dev/null)"
    [[ "${seen:-0}" -ge "$count" ]] && break
    kill -0 "$AGENT" 2>/dev/null || break
    sleep 0.1
  done
  kill "$AGENT" 2>/dev/null; wait "$AGENT" 2>/dev/null
}

# Kurucunun yapılandırdığı gerçek agent, CA imzalı server'a doğrulama AÇIKKEN push eder.
sed "s#/etc/healthbeat#$ROOT/etc/healthbeat#g" "$CACONF" >"$WORK/ca-test.json"
rm -f "$WORK/pushes.log"; run_agent_until "$WORK/ca-test.json" "$WORK/ca-agent.log" 1 "Bearer $TOKEN" "$WORK/pushes.log"
grep -q "Bearer $TOKEN" "$WORK/pushes.log" 2>/dev/null && pass || fail "the agent did not push to a server whose certificate is signed by the installed CA: $(head -3 "$WORK/ca-agent.log")"

# Aynı server, ama agent'a CA verilmez: doğrulama başarısız olmalı ve hiçbir şey (token dahil) gönderilmemeli.
# İkinci ret beklenir: agent ilk retten sonraki denemede de göndermemeli.
python3 - <<PY
import json
c = json.load(open("$WORK/ca-test.json")); c.pop("ca_cert_file"); json.dump(c, open("$WORK/noca-test.json", "w"))
PY
rm -f "$WORK/pushes.log"; run_agent_until "$WORK/noca-test.json" "$WORK/noca-agent.log" 2 "push metrics:.*x509" "$WORK/noca-agent.log"
[[ ! -s "$WORK/pushes.log" ]] && grep -qi "certificate\|x509" "$WORK/noca-agent.log" && pass || fail "without the CA the agent should refuse the server (pushes: $(cat "$WORK/pushes.log" 2>/dev/null); log: $(head -2 "$WORK/noca-agent.log"))"
kill "$TLSSRV" 2>/dev/null

expect_rejected "ca-cert with insecure-skip-verify" "çelişiyor"    --mode push --server-url https://a.example.com --host-id "$UUID" --ca-cert "$WORK/ca.crt" --insecure-skip-verify
expect_rejected "ca-cert in pull mode"              "yalnızca push modunda" --mode pull --allowed-ips 10.0.0.1 --ca-cert "$WORK/ca.crt"
expect_rejected "unreadable ca-cert"                "--ca-cert okunamıyor" --mode push --server-url https://a.example.com --host-id "$UUID" --ca-cert "$WORK/none.crt"
printf 'not a certificate\n' >"$WORK/junk.crt"
expect_rejected "ca-cert that is not a certificate" "PEM sertifika içermiyor" --mode push --server-url https://a.example.com --host-id "$UUID" --ca-cert "$WORK/junk.crt"
unset HEALTHBEAT_API_TOKEN
export HEALTHBEAT_PULL_SECRET="$SECRET" # aşağıdaki bölümlerin ona yeniden ihtiyacı var

# ------------------------------------------------------------------ kaldırma
new_root; run_install --mode pull --allowed-ips 10.0.0.1 >/dev/null
./install.sh uninstall --root "$ROOT" >/dev/null 2>&1
[[ ! -e "$ROOT/usr/local/bin/healthbeat-agent" && ! -e "$ROOT/etc/systemd/system/healthbeat-agent.service" && -f "$ROOT/etc/healthbeat/agent.json" ]] && pass || fail "uninstall should remove the binary and unit but keep the config"
./install.sh uninstall --root "$ROOT" --purge >/dev/null 2>&1
[[ ! -e "$ROOT/etc/healthbeat" ]] && pass || fail "--purge should delete the configuration and certificates"

# ------------------------------------------------------------------ systemd unit'in kendisi
if command -v systemd-analyze >/dev/null; then
  cp healthbeat-agent.service "$WORK/unit.service"
  sed -i "s#^ExecStart=/usr/local/bin/healthbeat-agent#ExecStart=$BIN#; s#^User=.*#User=root#; s#^Group=.*#Group=root#" "$WORK/unit.service"
  out="$(systemd-analyze verify "$WORK/unit.service" 2>&1)"
  [[ -z "$out" ]] && pass || fail "systemd-analyze verify complained: $out"
fi

# ------------------------------------------------------------------ --print-inventory
# Operatör "bu agent ne raporlayacak?" diye bakabilir; yapılandırma gerekmez ve çıktı geçerli JSON olmalı.
inv="$("$BIN" --print-inventory 2>/dev/null)"; rc=$?
[[ $rc -eq 0 ]] && pass || fail "--print-inventory failed (rc=$rc)"
python3 - "$inv" <<'PY' && pass || fail "--print-inventory did not print a sane inventory"
import json, sys
d = json.loads(sys.argv[1])
assert d["kernel"]["release"] and d["uptime_seconds"] > 0 and len(d["load_avg"]) == 3
# gizli/yetkili hiçbir alan yok
text = sys.argv[1].lower()
for banned in ('"serial', '"uuid', '"mac"', 'password', 'token'):
    assert banned not in text, banned
PY

# ------------------------------------------------------------------ yükseltme ve geri alma
# Sürümleri ayırt etmek için aynı kaynaktan farklı Version ile derlenmiş binary'ler.
build_version() { ( cd .. && go build -ldflags "-X healthbeat-agent/internal/version.Version=$1" -o "$2" ./cmd/agent ); }
BIN_OLD="$WORK/hb-0.9.0"
build_version 0.9.0 "$BIN_OLD" || { echo "cannot build the older agent"; exit 2; }
BIN_BROKEN="$WORK/hb-broken"; printf '#!/bin/sh\nexit 1\n' >"$BIN_BROKEN"; chmod +x "$BIN_BROKEN"

ver_of() { "$1" --version 2>/dev/null | awk 'NR==1{print $2}'; }
sha_of() { sha256sum "$1" | cut -d' ' -f1; }
INSTALLED() { echo "$ROOT/usr/local/bin/healthbeat-agent"; }
# fresh_install BINARY: BINARY kurulu, push modu, taze kök.
fresh_install() {
  new_root
  HEALTHBEAT_API_TOKEN="$TOKEN" run_install --binary "$1" --mode push --server-url https://api.example.com --host-id "$UUID"
  [[ $RC -eq 0 ]] || { fail "setup: install failed: $OUT"; return 1; }
}
run_upgrade() { # run_upgrade YENI_BINARY [seçenekler] -> OUT, RC
  local b="$1"; shift
  OUT="$(./install.sh upgrade --root "$ROOT" --binary "$b" "$@" </dev/null 2>&1)"; RC=$?
}
run_rollback() { OUT="$(./install.sh rollback --root "$ROOT" "$@" </dev/null 2>&1)"; RC=$?; }
snapshot_conf() { sha_of "$ROOT/etc/healthbeat/agent.json"; }

# --- kurulum yokken
new_root; run_upgrade "$BIN"
[[ $RC -ne 0 && "$OUT" == *"kurulum bulunamadı"* ]] && pass || fail "upgrade without an install should be refused (rc=$RC): $OUT"

# --- mutlu yol: 0.9.0 -> güncel; yapılandırma ve unit'e dokunulmaz, eski binary .prev olur
fresh_install "$BIN_OLD"
conf_before="$(snapshot_conf)"; unit_before="$(sha_of "$ROOT/etc/systemd/system/healthbeat-agent.service")"; confmode="$(mode_of "$ROOT/etc/healthbeat/agent.json")"
run_upgrade "$BIN"
[[ $RC -eq 0 ]] && pass || fail "upgrade failed: $OUT"
[[ "$(ver_of "$(INSTALLED)")" == "$(ver_of "$BIN")" ]] && pass || fail "installed binary is $(ver_of "$(INSTALLED)"), want $(ver_of "$BIN")"
[[ "$(ver_of "$(INSTALLED).prev")" == 0.9.0 ]] && pass || fail "previous binary not kept as .prev (got '$(ver_of "$(INSTALLED).prev")')"
[[ "$(snapshot_conf)" == "$conf_before" && "$(mode_of "$ROOT/etc/healthbeat/agent.json")" == "$confmode" ]] && pass || fail "upgrade touched the config"
[[ "$(sha_of "$ROOT/etc/systemd/system/healthbeat-agent.service")" == "$unit_before" ]] && pass || fail "upgrade touched the unit"
[[ "$(mode_of "$(INSTALLED)")" == 755 && "$(mode_of "$(INSTALLED).prev")" == 755 ]] && pass || fail "binary modes"
[[ -z "$(ls "$ROOT"/usr/local/bin | grep -E '\.(new|swap)$')" ]] && pass || fail "temporary files left behind: $(ls "$ROOT"/usr/local/bin)"
[[ "$OUT" == *"0.9.0 -> $(ver_of "$BIN")"* && "$OUT" == *"rollback"* && "$OUT" != *"$TOKEN"* && "$OUT" != *"düz metin"* ]] && pass || fail "unexpected upgrade output: $OUT"

# --- düz token'lı eski kurulum: yükseltme config'e dokunmaz, nasıl şifreleneceğini söyler
fresh_install "$BIN_OLD"
sed -i "s|\"api_token\": \"[^\"]*\"|\"api_token\": \"$TOKEN\"|" "$ROOT/etc/healthbeat/agent.json"; conf_before="$(snapshot_conf)"
run_upgrade "$BIN"
[[ $RC -eq 0 && "$OUT" == *"/etc/healthbeat/agent.json içindeki api_token düz metin olarak duruyor"* && "$OUT" == *"sudo ./install.sh encrypt"* && "$OUT" != *"$TOKEN"* && "$(snapshot_conf)" == "$conf_before" ]] && pass || fail "upgrade of a plain-text install should keep the config and say how to encrypt it (rc=$RC): $OUT"

# --- aynı sürüm: bir şey yapma, .prev'i koru
run_upgrade "$BIN"
[[ $RC -eq 0 && "$OUT" == *"Zaten güncel"* && "$(ver_of "$(INSTALLED).prev")" == 0.9.0 ]] && pass || fail "same-version upgrade should be a no-op (rc=$RC): $OUT"

# --- düşürme reddedilir; --allow-downgrade ile olur
run_upgrade "$BIN_OLD"
[[ $RC -ne 0 && "$OUT" == *"sürüm düşürülmedi"* && "$(ver_of "$(INSTALLED)")" == "$(ver_of "$BIN")" ]] && pass || fail "downgrade should be refused and change nothing (rc=$RC): $OUT"
run_upgrade "$BIN_OLD" --allow-downgrade
[[ $RC -eq 0 && "$(ver_of "$(INSTALLED)")" == 0.9.0 ]] && pass || fail "--allow-downgrade should downgrade (rc=$RC): $OUT"

# --- dry-run hiçbir şeyi değiştirmez
fresh_install "$BIN_OLD"; bin_before="$(sha_of "$(INSTALLED)")"
run_upgrade "$BIN" --dry-run
[[ $RC -eq 0 && "$OUT" == *"--dry-run"* && "$(sha_of "$(INSTALLED)")" == "$bin_before" && ! -e "$(INSTALLED).prev" ]] && pass || fail "--dry-run must not change anything (rc=$RC): $OUT"

# --- yeni binary doğrulanamıyorsa hiçbir şey değişmez
fresh_install "$BIN_OLD"; bin_before="$(sha_of "$(INSTALLED)")"
run_upgrade "$BIN_BROKEN"
[[ $RC -ne 0 && "$OUT" == *"sürüm bildirmiyor"* && "$(sha_of "$(INSTALLED)")" == "$bin_before" && ! -e "$(INSTALLED).prev" ]] && pass || fail "a binary that cannot report its version must be refused (rc=$RC): $OUT"

# --- yeni binary MEVCUT yapılandırmayı kabul etmiyorsa hiçbir şey değişmez
fresh_install "$BIN_OLD"; bin_before="$(sha_of "$(INSTALLED)")"
sed -i 's/"mode": "push"/"mode": "bogus"/' "$ROOT/etc/healthbeat/agent.json"; conf_before="$(snapshot_conf)"
run_upgrade "$BIN"
[[ $RC -ne 0 && "$OUT" == *"MEVCUT yapılandırmayı"* && "$(sha_of "$(INSTALLED)")" == "$bin_before" && ! -e "$(INSTALLED).prev" && "$(snapshot_conf)" == "$conf_before" ]] && pass || fail "a config the new binary rejects must block the upgrade (rc=$RC): $OUT"

# --- geri alma ve geri almanın geri alınması
fresh_install "$BIN_OLD"; run_upgrade "$BIN" >/dev/null
run_rollback
[[ $RC -eq 0 && "$(ver_of "$(INSTALLED)")" == 0.9.0 && "$(ver_of "$(INSTALLED).prev")" == "$(ver_of "$BIN")" ]] && pass || fail "rollback should swap the binaries (rc=$RC): $OUT"
run_rollback
[[ $RC -eq 0 && "$(ver_of "$(INSTALLED)")" == "$(ver_of "$BIN")" ]] && pass || fail "a second rollback should swap back (rc=$RC): $OUT"
fresh_install "$BIN_OLD"; run_rollback
[[ $RC -ne 0 && "$OUT" == *"geri dönülecek bir şey yok"* ]] && pass || fail "rollback without a previous binary should be refused (rc=$RC): $OUT"

# --- unit: farklıysa yalnızca haber verilir; --update-unit ile değiştirilir (ve yedeklenir)
fresh_install "$BIN_OLD"; printf '\n# local edit\n' >>"$ROOT/etc/systemd/system/healthbeat-agent.service"; unit_before="$(sha_of "$ROOT/etc/systemd/system/healthbeat-agent.service")"
run_upgrade "$BIN"
[[ $RC -eq 0 && "$OUT" == *"farklı"* && "$(sha_of "$ROOT/etc/systemd/system/healthbeat-agent.service")" == "$unit_before" ]] && pass || fail "a locally edited unit must be left alone (rc=$RC): $OUT"
fresh_install "$BIN_OLD"; printf '\n# local edit\n' >>"$ROOT/etc/systemd/system/healthbeat-agent.service"
run_upgrade "$BIN" --update-unit
[[ $RC -eq 0 ]] && cmp -s healthbeat-agent.service "$ROOT/etc/systemd/system/healthbeat-agent.service" && [[ -f "$ROOT/etc/systemd/system/healthbeat-agent.service.prev" ]] && pass || fail "--update-unit should replace the unit and keep a backup (rc=$RC): $OUT"

# --- servis yönetimi: sahte bir systemctl ile yeniden başlatma, doğrulama ve otomatik geri alma
FAKE="$WORK/fake-systemctl"; FS="$WORK/fakestate"
cat >"$FAKE" <<'FAKE_EOF'
#!/usr/bin/env bash
# Test için sahte systemctl. Durum $FAKE_SYS_STATE altında; kurulu binary $FAKE_SYS_BIN.
S="$FAKE_SYS_STATE"; echo "$*" >>"$S/calls"
case "$1" in
  is-active) [[ "$(cat "$S/active" 2>/dev/null)" == yes ]] ;;
  show) cat "$S/nrestarts" 2>/dev/null || echo 0 ;;
  restart)
    v="$("$FAKE_SYS_BIN" --version 2>/dev/null | awk 'NR==1{print $2}')"
    if [[ "$v" == "$(cat "$S/crash_version" 2>/dev/null)" ]]; then echo no >"$S/active"; else echo yes >"$S/active"; fi
    if [[ "$v" == "$(cat "$S/loop_version" 2>/dev/null)" ]]; then echo $(( $(cat "$S/nrestarts" 2>/dev/null || echo 0) + 1 )) >"$S/nrestarts"; fi ;;
  *) : ;;
esac
FAKE_EOF
chmod +x "$FAKE"
svc_setup() { # svc_setup active(yes|no) BINARY
  rm -rf "$FS"; mkdir -p "$FS"; echo "$1" >"$FS/active"
  fresh_install "$2" || return 1
  export HB_SYSTEMCTL="$FAKE" FAKE_SYS_STATE="$FS" FAKE_SYS_BIN="$(INSTALLED)"
}
restarts() { grep -c '^restart' "$FS/calls" 2>/dev/null || true; }
svc_upgrade() { run_upgrade "$@" --verify-seconds 1; }

# çalışan sağlıklı servis: bir kez yeniden başlatılır
svc_setup yes "$BIN_OLD"; svc_upgrade "$BIN"
[[ $RC -eq 0 && "$(restarts)" == 1 && "$(ver_of "$(INSTALLED)")" == "$(ver_of "$BIN")" ]] && pass || fail "healthy upgrade should restart the service once (rc=$RC, restarts=$(restarts)): $OUT"

# yeni sürüm çöküyor: otomatik geri alma, yapılandırmaya dokunulmaz, çıkış kodu != 0
svc_setup yes "$BIN_OLD"; echo "$(ver_of "$BIN")" >"$FS/crash_version"; conf_before="$(snapshot_conf)"
svc_upgrade "$BIN"
[[ $RC -ne 0 && "$OUT" == *"kendiliğinden geri alındı"* ]] && pass || fail "a crashing new version must fail the upgrade (rc=$RC): $OUT"
[[ "$(ver_of "$(INSTALLED)")" == 0.9.0 && "$(snapshot_conf)" == "$conf_before" ]] && pass || fail "the old binary was not restored / config touched (installed=$(ver_of "$(INSTALLED)"))"
[[ "$(restarts)" == 2 && "$(cat "$FS/active")" == yes ]] && pass || fail "after the automatic rollback the service should be restarted on the old binary (restarts=$(restarts), active=$(cat "$FS/active"))"

# çökme döngüsü (ayakta görünüyor ama NRestarts artıyor)
svc_setup yes "$BIN_OLD"; echo "$(ver_of "$BIN")" >"$FS/loop_version"
svc_upgrade "$BIN"
[[ $RC -ne 0 && "$OUT" == *"kendiliğinden geri alındı"* && "$(ver_of "$(INSTALLED)")" == 0.9.0 ]] && pass || fail "a crash loop must trigger the rollback (rc=$RC): $OUT"

# durmuş servis başlatılmaz
svc_setup no "$BIN_OLD"; svc_upgrade "$BIN"
[[ $RC -eq 0 && "$(restarts)" == 0 && "$OUT" == *"çalışmıyordu"* && "$(ver_of "$(INSTALLED)")" == "$(ver_of "$BIN")" ]] && pass || fail "a stopped service must not be started (rc=$RC, restarts=$(restarts)): $OUT"

# --no-restart yeniden başlatmaz
svc_setup yes "$BIN_OLD"; svc_upgrade "$BIN" --no-restart
[[ $RC -eq 0 && "$(restarts)" == 0 && "$OUT" == *"servisi yeniden başlatın"* ]] && pass || fail "--no-restart must not restart (rc=$RC, restarts=$(restarts)): $OUT"

# geri alma: sağlıklı ise bir yeniden başlatma; geri alınan sürüm çöküyorsa eski durum geri gelir
svc_setup yes "$BIN_OLD"; svc_upgrade "$BIN" >/dev/null; : >"$FS/calls"
run_rollback --verify-seconds 1
[[ $RC -eq 0 && "$(restarts)" == 1 && "$(ver_of "$(INSTALLED)")" == 0.9.0 ]] && pass || fail "rollback of a healthy service (rc=$RC, restarts=$(restarts)): $OUT"
svc_setup yes "$BIN_OLD"; svc_upgrade "$BIN" >/dev/null; echo 0.9.0 >"$FS/crash_version"
run_rollback --verify-seconds 1
[[ $RC -ne 0 && "$OUT" == *"geri almadan sonra sağlıklı kalmadı"* && "$(ver_of "$(INSTALLED)")" == "$(ver_of "$BIN")" ]] && pass || fail "a rollback target that crashes must restore the previous state (rc=$RC, installed=$(ver_of "$(INSTALLED)")): $OUT"
unset HB_SYSTEMCTL FAKE_SYS_STATE FAKE_SYS_BIN

# ------------------------------------------------------------------ configure (paketle kurulu agent) ve paket koruması
# Paket, binary'yi /usr/bin'e koyar; configure yalnızca yapılandırmayı yazar.
pkg_root() { # pkg_root: binary'si paketle konmuş gibi taze bir kök
  new_root; mkdir -p "$ROOT/usr/bin" "$ROOT/usr/share/healthbeat"; cp "$BIN" "$ROOT/usr/bin/healthbeat-agent"
}
run_configure() { OUT="$(./install.sh configure --root "$ROOT" --no-start "$@" </dev/null 2>&1)"; RC=$?; }

pkg_root
HEALTHBEAT_API_TOKEN="$TOKEN" run_configure --mode push --server-url https://api.example.com --host-id "$UUID" --interval 20 --disk-mounts /,/data
CONF="$ROOT/etc/healthbeat/agent.json"
[[ $RC -eq 0 ]] && pass || fail "configure failed: $OUT"
python3 - <<PY && pass || fail "configure wrote a wrong config"
import json
c = json.load(open("$CONF"))
assert c["mode"] == "push" and c["server_url"] == "https://api.example.com" and c["host_id"] == "$UUID"
assert c["api_token"].startswith("enc:v1:") and c["interval_seconds"] == 20 and c["disk_mounts"] == ["/", "/data"]
PY
[[ "$(mode_of "$CONF")" == 640 && "$(mode_of "$ROOT/etc/healthbeat")" == 750 ]] && pass || fail "configure: config/dir modes"
[[ ! -e "$ROOT/usr/local/bin/healthbeat-agent" && ! -e "$ROOT/etc/systemd/system/healthbeat-agent.service" ]] && pass || fail "configure must not install a binary or a unit"
[[ "$OUT" != *"$TOKEN"* ]] && pass || fail "configure printed the API token"
timeout 2 "$ROOT/usr/bin/healthbeat-agent" -config "$CONF" -check-config >/dev/null 2>&1 && pass || fail "the real agent rejected the configure-written config"

# pull modu: sertifika üretilir; docker drop-in
pkg_root
HEALTHBEAT_PULL_SECRET="$SECRET" run_configure --mode pull --allowed-ips 10.0.0.1 --docker
[[ $RC -eq 0 && -f "$ROOT/etc/healthbeat/tls/cert.pem" && -f "$ROOT/etc/systemd/system/healthbeat-agent.service.d/docker.conf" ]] && pass || fail "configure pull + docker: $OUT"

# var olan config --force olmadan değiştirilmez; --force ile yedeği alınarak değiştirilir
conf_before="$(sha_of "$ROOT/etc/healthbeat/agent.json")"
HEALTHBEAT_PULL_SECRET="$SECRET" run_configure --mode pull --allowed-ips 10.0.0.2
[[ $RC -ne 0 && "$OUT" == *"--force"* && "$(sha_of "$ROOT/etc/healthbeat/agent.json")" == "$conf_before" ]] && pass || fail "configure must not overwrite an existing config without --force (rc=$RC): $OUT"
HEALTHBEAT_PULL_SECRET="$SECRET" run_configure --force --mode pull --allowed-ips 10.0.0.2
[[ $RC -eq 0 && -n "$(ls "$ROOT"/etc/healthbeat/agent.json.bak.* 2>/dev/null)" && "$(sha_of "$ROOT/etc/healthbeat/agent.json")" != "$conf_before" ]] && pass || fail "configure --force should replace the config and keep a backup (rc=$RC): $OUT"

# binary kurulu değilse ya da --binary verilirse reddedilir
new_root
HEALTHBEAT_API_TOKEN="$TOKEN" run_configure --mode push --server-url https://a.example.com --host-id "$UUID"
[[ $RC -ne 0 && "$OUT" == *"kurulu agent binary'si yok"* && ! -e "$ROOT/etc/healthbeat/agent.json" ]] && pass || fail "configure without an installed binary must be refused (rc=$RC): $OUT"
pkg_root
HEALTHBEAT_API_TOKEN="$TOKEN" run_configure --binary "$BIN" --mode push --server-url https://a.example.com --host-id "$UUID"
[[ $RC -ne 0 && "$OUT" == *"--binary configure'da kullanılmaz"* ]] && pass || fail "configure --binary must be refused (rc=$RC): $OUT"

# paket işaretçisi: install/upgrade/rollback/uninstall reddedilir, configure çalışır
pkg_root; : >"$ROOT/usr/share/healthbeat/installed-from-package"
for action in install upgrade rollback uninstall; do
  OUT="$(./install.sh $action --root "$ROOT" --binary "$BIN" </dev/null 2>&1)"; RC=$?
  [[ $RC -ne 0 && "$OUT" == *"paketle (.deb/.rpm) kurulmuş"* ]] && pass || fail "'$action' on a package-managed host must be refused (rc=$RC): $OUT"
done
[[ -x "$ROOT/usr/bin/healthbeat-agent" ]] && pass || fail "a refused action removed the packaged binary"
HEALTHBEAT_API_TOKEN="$TOKEN" run_configure --mode push --server-url https://a.example.com --host-id "$UUID"
[[ $RC -eq 0 && -f "$ROOT/etc/healthbeat/agent.json" ]] && pass || fail "configure must work on a package-managed host: $OUT"

# ------------------------------------------------------------------ token: yalnızca sırrı değiştirir (healthbeat-agent-setup token)
run_token() { OUT="$(./install.sh token --root "$ROOT" "$@" </dev/null 2>&1)"; RC=$?; }
field_of() { python3 -c "import json,sys;print(json.load(open(sys.argv[1]))[sys.argv[2]])" "$1" "$2"; }
NEW_TOKEN="NeWtOkEn0123456789_-NeWtOkEn0123456789xyz"

# paketle kurulu makinede çalışır; öteki ayarlara dokunmaz, yedek bırakmaz
pkg_root; : >"$ROOT/usr/share/healthbeat/installed-from-package"
HEALTHBEAT_API_TOKEN="$TOKEN" run_configure --mode push --server-url https://api.example.com --host-id "$UUID" --interval 20
CONF="$ROOT/etc/healthbeat/agent.json"
old_value="$(field_of "$CONF" api_token)"; others_before="$(grep -v '"api_token"' "$CONF")"
HEALTHBEAT_API_TOKEN="$NEW_TOKEN" run_token
new_value="$(field_of "$CONF" api_token)"
[[ $RC -eq 0 && "$new_value" == enc:v1:* && "$new_value" != "$old_value" ]] && pass || fail "token did not replace the API token (rc=$RC): $OUT"
[[ "$(grep -v '"api_token"' "$CONF")" == "$others_before" ]] && pass || fail "token changed other settings"
! grep -q "$NEW_TOKEN" "$CONF" && [[ "$OUT" != *"$NEW_TOKEN"* ]] && pass || fail "token wrote or printed the new token in plain text"
[[ "$(mode_of "$CONF")" == 640 && -z "$(ls -A "$ROOT"/etc/healthbeat | grep -v '^agent.json$')" ]] && pass || fail "token must keep mode 640 and leave no backup or temp file: $(ls -A "$ROOT/etc/healthbeat")"
"$ROOT/usr/bin/healthbeat-agent" -config "$CONF" -check-config >/dev/null 2>&1 && pass || fail "the real agent rejected the token-updated config"

# elle düz yazılmış token'ı şifreler (dosyadan okunur); agent artık uyarmaz
sed -i "s|\"api_token\": \"[^\"]*\"|\"api_token\": \"$TOKEN\"|" "$CONF"
"$ROOT/usr/bin/healthbeat-agent" -config "$CONF" -check-config 2>&1 | grep -q "plain text" && pass || fail "the agent did not warn about a plain-text token"
printf '%s\n' "$TOKEN" >"$WORK/token"; run_token --token-file "$WORK/token"
[[ $RC -eq 0 && "$(field_of "$CONF" api_token)" == enc:v1:* ]] && ! grep -q "$TOKEN" "$CONF" && pass || fail "token did not encrypt a plain-text token: $OUT"
! "$ROOT/usr/bin/healthbeat-agent" -config "$CONF" -check-config 2>&1 | grep -q "plain text" && pass || fail "the agent still warns after token"

# geçersiz token reddedilir, dosya değişmez; token verilmezse (etkileşimsiz) reddedilir
conf_before="$(sha_of "$CONF")"
HEALTHBEAT_API_TOKEN='short' run_token
[[ $RC -ne 0 && "$OUT" == *"geçersiz API token"* && "$(sha_of "$CONF")" == "$conf_before" ]] && pass || fail "token must reject an invalid token and keep the config (rc=$RC): $OUT"
( unset HEALTHBEAT_API_TOKEN; run_token; [[ $RC -ne 0 && "$OUT" == *"API token eksik"* ]] ) && pass || fail "token without a value, not interactive, must be refused"

# pull modunda pull secret'ı değiştirir
pkg_root
HEALTHBEAT_PULL_SECRET="$SECRET" run_configure --mode pull --allowed-ips 10.0.0.1
CONF="$ROOT/etc/healthbeat/agent.json"; old_value="$(field_of "$CONF" pull_secret)"
HEALTHBEAT_PULL_SECRET="$NEW_TOKEN" run_token
[[ $RC -eq 0 && "$(field_of "$CONF" pull_secret)" == enc:v1:* && "$(field_of "$CONF" pull_secret)" != "$old_value" && "$OUT" == *"pull_secret güncellendi"* ]] && pass || fail "token in pull mode (rc=$RC): $OUT"

# yapılandırma yoksa reddedilir
pkg_root
HEALTHBEAT_API_TOKEN="$TOKEN" run_token
[[ $RC -ne 0 && "$OUT" == *"yapılandırma yok"* ]] && pass || fail "token without a config must be refused (rc=$RC): $OUT"

# ------------------------------------------------------------------ encrypt: düz duranı aynen şifreler (healthbeat-agent-setup encrypt)
run_encrypt() { OUT="$(./install.sh encrypt --root "$ROOT" "$@" </dev/null 2>&1)"; RC=$?; }
make_plain() { sed -i "s|\"$1\": \"[^\"]*\"|\"$1\": \"$2\"|" "$ROOT/etc/healthbeat/agent.json"; }

# paketle kurulu makinede çalışır; öteki ayarlara dokunmaz, yedek bırakmaz; ikinci çalıştırma bir şey yapmaz
pkg_root; : >"$ROOT/usr/share/healthbeat/installed-from-package"
HEALTHBEAT_API_TOKEN="$TOKEN" run_configure --mode push --server-url https://api.example.com --host-id "$UUID" --interval 20
CONF="$ROOT/etc/healthbeat/agent.json"; make_plain api_token "$TOKEN"; others_before="$(grep -v '"api_token"' "$CONF")"
run_encrypt
[[ $RC -eq 0 && "$(field_of "$CONF" api_token)" == enc:v1:* && "$OUT" == *"api_token şifrelendi"* ]] && pass || fail "encrypt did not encrypt a plain-text token (rc=$RC): $OUT"
[[ "$(grep -v '"api_token"' "$CONF")" == "$others_before" ]] && pass || fail "encrypt changed other settings"
! grep -q "$TOKEN" "$CONF" && [[ "$OUT" != *"$TOKEN"* ]] && pass || fail "encrypt left or printed the token in plain text"
[[ "$(mode_of "$CONF")" == 640 && -z "$(ls -A "$ROOT"/etc/healthbeat | grep -v '^agent.json$')" ]] && pass || fail "encrypt must keep mode 640 and leave no backup or temp file: $(ls -A "$ROOT/etc/healthbeat")"
! "$ROOT/usr/bin/healthbeat-agent" -config "$CONF" -check-config 2>&1 | grep -q "plain text" && pass || fail "the agent still warns after encrypt"
conf_before="$(sha_of "$CONF")"
run_encrypt
[[ $RC -eq 0 && "$OUT" == *"zaten şifreli"* && "$(sha_of "$CONF")" == "$conf_before" ]] && pass || fail "encrypt of an encrypted token must change nothing (rc=$RC): $OUT"

# geçersiz değer reddedilir, dosya değişmez
make_plain api_token "not-a-token"; conf_before="$(sha_of "$CONF")"
run_encrypt
[[ $RC -ne 0 && "$OUT" == *"geçerli bir API token değil"* && "$OUT" == *"healthbeat-agent-setup token"* && "$(sha_of "$CONF")" == "$conf_before" ]] && pass || fail "encrypt must reject an invalid value and keep the config (rc=$RC): $OUT"

# pull modu: şifrelenen secret, gerçek agent'ta aynı secret olarak çalışır
PORT="$(free_port)" || exit 2
pkg_root
HEALTHBEAT_PULL_SECRET="$SECRET" run_configure --mode pull --listen "127.0.0.1:$PORT" --allowed-ips 127.0.0.1
CONF="$ROOT/etc/healthbeat/agent.json"; make_plain pull_secret "$SECRET"
run_encrypt
[[ $RC -eq 0 && "$(field_of "$CONF" pull_secret)" == enc:v1:* && "$OUT" == *"pull_secret şifrelendi"* ]] && pass || fail "encrypt in pull mode (rc=$RC): $OUT"
sed "s#/etc/healthbeat#$ROOT/etc/healthbeat#g" "$CONF" >"$WORK/enc-pull.json"
"$BIN" -config "$WORK/enc-pull.json" >"$WORK/enc-pull.log" 2>&1 &
AGENT=$!
for _ in $(seq 1 50); do curl -sk -o /dev/null "https://127.0.0.1:$PORT/api/v1/status" 2>/dev/null && break; sleep 0.1; done
code=$(curl -sk -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $SECRET" "https://127.0.0.1:$PORT/api/v1/status")
[[ "$code" == 200 ]] && pass || fail "the encrypted pull secret does not work as the original secret: HTTP $code $(head -2 "$WORK/enc-pull.log")"
kill "$AGENT" 2>/dev/null; wait "$AGENT" 2>/dev/null

# yapılandırma yoksa reddedilir
pkg_root
run_encrypt
[[ $RC -ne 0 && "$OUT" == *"yapılandırma yok"* ]] && pass || fail "encrypt without a config must be refused (rc=$RC): $OUT"

# ------------------------------------------------------------------ sihirbaz (script ile sahte terminal)
# Girdiler satır satır önceden yazılır; TERM=dumb disk listesini numaralı yapar, HB_DOCKER_SOCK Docker sorusunu kapatır.
# stty -echo: önceden yazılan girdi terminalde yankılanmaz (çıktıda yalnızca betiğin yazdıkları kalır); girdi stty'den
# sonra gelsin diye kısa bir bekleme var.
run_wizard() { # run_wizard "girdi satırları" ARGS...
  local input="$1"; shift
  OUT="$({ sleep 0.5; printf '%b' "$input"; } | TERM=dumb NO_COLOR=1 HB_DOCKER_SOCK=/nonexistent timeout 60 \
    script -qec "stty -echo; $(printf '%q ' ./install.sh wizard --root "$ROOT" --binary "$BIN" --no-start "$@")" /dev/null 2>&1)"
  RC=$?
}
OUT="$(./install.sh wizard --root "$WORK/nowiz" --binary "$BIN" </dev/null 2>&1)"
[[ $? -ne 0 && "$OUT" == *"terminal gerektirir"* && ! -e "$WORK/nowiz/etc/healthbeat/agent.json" ]] && pass || fail "wizard without a terminal must be refused: $OUT"

if command -v script >/dev/null; then
  unset HEALTHBEAT_API_TOKEN HEALTHBEAT_PULL_SECRET
  start_tls_server

  # push, sıfırdan: hatalı host id ve token yeniden sorulur; CA verilmeden sertifikaya güvenilmez, menüden CA verilir.
  new_root
  run_wizard "\n127.0.0.1:$CAPORT\nnot-a-uuid\n$UUID\nshort\n$TOKEN\n1\n$WORK/ca.crt\n\n\n15\ne\n"
  CONF="$ROOT/etc/healthbeat/agent.json"
  [[ $RC -eq 0 && -f "$CONF" ]] && pass || fail "push wizard failed (rc=$RC): $OUT"
  python3 - <<PY && pass || fail "push wizard wrote a wrong config: $(cat "$CONF" 2>/dev/null)"
import json
c = json.load(open("$CONF"))
assert c["mode"] == "push" and c["server_url"] == "https://127.0.0.1:$CAPORT" and c["host_id"] == "$UUID"
assert c["api_token"].startswith("enc:v1:") and c["interval_seconds"] == 15 and c["insecure_skip_verify"] is False
assert c["ca_cert_file"] == "/etc/healthbeat/ca.pem"
PY
  [[ "$OUT" == *"https://127.0.0.1:$CAPORT olarak kullanılacak"* && "$OUT" == *"Host ID bir UUID olmalı"* && "$OUT" == *"Geçersiz değer"* ]] && pass || fail "push wizard did not ask again after invalid input: $OUT"
  [[ "$OUT" == *"Sertifikaya güvenilmiyor"* && "$OUT" == *"Rapor kabul edildi"* ]] && pass || fail "push wizard connection check: $OUT"
  [[ "$OUT" != *"$TOKEN"* ]] && ! grep -q "$TOKEN" "$CONF" && pass || fail "push wizard printed or wrote the token in plain text"
  cmp -s "$WORK/ca.crt" "$ROOT/etc/healthbeat/ca.pem" && pass || fail "push wizard did not install the CA certificate"
  tail_ok=1
  while IFS= read -r line; do [[ $(printf '%s' "$line" | LC_ALL=C.UTF-8 wc -m) -le 72 ]] || { tail_ok=0; fail "wizard line longer than 72 characters: $line"; }; done < <(printf '%s\n' "$OUT" | tr -d '\r' | sed "s/basın\.── /basın.\n── /" | grep -v 'Agent kuruldu\|yazıldı\|kuruldu:')
  [[ $tail_ok -eq 1 ]] && pass

  # yeniden yapılandırma: her soruda Enter mevcut değeri korur (token dahil); eski dosya yedeklenir.
  token_before="$(python3 -c "import json;print(json.load(open('$CONF'))['api_token'])")"
  run_wizard "\n\n\n\n\n\n\ne\n"
  python3 - <<PY && pass || fail "reconfiguring with Enter changed the config (rc=$RC): $OUT"
import json
c = json.load(open("$CONF"))
assert c["api_token"] == "$token_before" and c["interval_seconds"] == 15 and c["ca_cert_file"] == "/etc/healthbeat/ca.pem"
assert c["server_url"] == "https://127.0.0.1:$CAPORT" and c["host_id"] == "$UUID"
PY
  [[ "$OUT" == *"mevcut değer korunuyor"* && -n "$(ls "$ROOT"/etc/healthbeat/agent.json.bak.* 2>/dev/null)" ]] && pass || fail "reconfigure: summary or backup missing: $OUT"

  # özette vazgeçilirse hiçbir şey yazılmaz
  new_root
  run_wizard "\n127.0.0.1:$CAPORT\n$UUID\n$TOKEN\n1\n$WORK/ca.crt\n\n\n\nh\n"
  [[ $RC -eq 0 && "$OUT" == *"İptal edildi"* && ! -e "$ROOT/etc/healthbeat/agent.json" && ! -e "$ROOT/usr/local/bin/healthbeat-agent" ]] && pass || fail "cancelling the wizard must change nothing (rc=$RC): $OUT"

  # token dosyadan verilir, sorulmaz; server'a ulaşılamazsa "yine de kaydet"
  new_root
  printf '%s\n' "$TOKEN" >"$WORK/wiz-token"
  run_wizard "\nhttps://127.0.0.1:1\n$UUID\n2\n\n\ne\n" --token-file "$WORK/wiz-token"
  [[ $RC -eq 0 && "$OUT" == *"API token dosyadan alındı"* && "$OUT" == *"Porta ulaşılamıyor"* ]] \
    && python3 -c "import json;c=json.load(open('$ROOT/etc/healthbeat/agent.json'));assert c['api_token'].startswith('enc:v1:') and c['server_url']=='https://127.0.0.1:1'" \
    && pass || fail "wizard with --token-file and an unreachable server (rc=$RC): $OUT"
  kill "$TLSSRV" 2>/dev/null

  # pull, sıfırdan: hatalı IP yeniden sorulur; kendinden imzalı sertifika üretilir.
  new_root
  run_wizard "2\n10.0.0.1\"x\n10.0.0.1,10.0.1.0/24\n$SECRET\n\n\n127.0.0.1:19443\n\n\ne\n"
  CONF="$ROOT/etc/healthbeat/agent.json"
  python3 - <<PY && pass || fail "pull wizard wrote a wrong config (rc=$RC): $OUT"
import json
c = json.load(open("$CONF"))
assert c["mode"] == "pull" and c["allowed_server_ips"] == ["10.0.0.1", "10.0.1.0/24"]
assert c["pull_secret"].startswith("enc:v1:") and c["listen_addr"] == "127.0.0.1:19443"
PY
  [[ "$OUT" == *"IP ya da CIDR yazın"* && -f "$ROOT/etc/healthbeat/tls/cert.pem" && "$OUT" != *"$SECRET"* ]] && pass || fail "pull wizard: retry, certificate or secret leak: $OUT"
else
  echo "note: 'script' not found; wizard scenarios skipped"
fi

echo
echo "install_test.sh: $PASSES passed, $FAILS failed"
[[ $FAILS -eq 0 ]]
