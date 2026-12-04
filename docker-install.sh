#!/usr/bin/env bash
# Watchtower installer: Docker and Compose must already be installed and running.
set -euo pipefail
fail() { printf '\n[HATA] %s\n' "$*" >&2; exit 1; }
command -v docker >/dev/null 2>&1 || fail 'Once Docker kurun ve acin: https://docs.docker.com/get-docker/desktop/  Linux sunucu: https://docs.docker.com/engine/install/'
docker compose version >/dev/null 2>&1 || fail 'Docker Compose eklentisi eksik: https://docs.docker.com/compose/install/'
docker info >/dev/null 2>&1 || fail 'Docker calismiyor veya bu kullanicinin erisim izni yok. Docker uygulamasini/servisini acip komutu tekrar calistirin.'
[ "$(docker info --format '{{.OSType}}')" = linux ] || fail 'Docker Linux konteyner modunda calismali.'
command -v curl >/dev/null 2>&1 || fail 'curl bulunamadi.'
command -v tar >/dev/null 2>&1 || fail 'tar bulunamadi.'
INSTALL_DIR=${WATCHTOWER_INSTALL_DIR:-$HOME/gnnwatchtower}
PORT=${WATCHTOWER_PORT:-3800}
BIND=${WATCHTOWER_BIND_ADDRESS:-127.0.0.1}
DEFAULT_TLS_HOSTS=localhost,127.0.0.1
case "$BIND" in 127.0.0.1|0.0.0.0|::|::1) ;; *) DEFAULT_TLS_HOSTS="$DEFAULT_TLS_HOSTS,$BIND";; esac
TLS_HOSTS=${WATCHTOWER_TLS_HOSTS:-$DEFAULT_TLS_HOSTS}
[[ "$PORT" =~ ^[0-9]{1,5}$ ]] && [ "$PORT" -ge 1 ] && [ "$PORT" -le 65535 ] || fail 'Port 1-65535 arasinda olmali.'
[[ "$BIND" =~ ^[a-zA-Z0-9.:-]+$ ]] || fail 'Yayin adresi gecersiz.'
[[ "$TLS_HOSTS" =~ ^[a-zA-Z0-9.,:-]+$ ]] || fail 'Sertifika adresleri gecersiz; URL degil IP/DNS girin.'
if [ -e "$INSTALL_DIR" ] && [ ! -d "$INSTALL_DIR" ]; then fail 'Kurulum yolu bir klasor olmali.'; fi
if [ -d "$INSTALL_DIR" ] && [ -n "$(ls -A "$INSTALL_DIR")" ] && [ ! -f "$INSTALL_DIR/.watchtower-docker-install" ]; then
    fail "Klasor zaten dolu: $INSTALL_DIR. WATCHTOWER_INSTALL_DIR ile bos bir klasor secin; mevcut dosyalar degistirilmedi."
fi
# Refuse concurrent use of the same application database by another deployment.
for container in $(docker ps -aq --filter volume=gnnwatchtower_data); do
    project=$(docker inspect "$container" --format '{{index .Config.Labels "com.docker.compose.project"}}')
    [ "$project" = gnnwatchtower ] || fail 'Bu Docker ortaminda baska bir Watchtower kurulumu var. Mevcut kurulum klasorunden guncelleyin; veriler degistirilmedi.'
done
WORK_DIR=$(mktemp -d)
trap 'rm -rf "$WORK_DIR"' EXIT
printf '[1/4] Watchtower dosyalari indiriliyor...\n'
curl --proto '=https' --proto-redir '=https' -fsSL --retry 3 https://codeload.github.com/BigDesigner/project-gnnwatchtower/tar.gz/refs/heads/main -o "$WORK_DIR/source.tar.gz"
mkdir "$WORK_DIR/source"
tar -xzf "$WORK_DIR/source.tar.gz" -C "$WORK_DIR/source" --strip-components=1
[ -f "$WORK_DIR/source/docker-compose.yml" ] && [ -f "$WORK_DIR/source/Dockerfile" ] || fail 'Kurulum arsivi gecersiz.'
mkdir -p "$INSTALL_DIR"
cp -R "$WORK_DIR/source/." "$INSTALL_DIR/"
(umask 077; printf 'Watchtower Docker installation\n' > "$INSTALL_DIR/.watchtower-docker-install")
if [ ! -f "$INSTALL_DIR/.env" ]; then
    (umask 077; printf 'WATCHTOWER_BIND_ADDRESS=%s\nWATCHTOWER_PORT=%s\nWATCHTOWER_TLS_HOSTS=%s\n' "$BIND" "$PORT" "$TLS_HOSTS" > "$INSTALL_DIR/.env")
fi
# The environment file wins over incidental caller variables on repeated installations.
unset WATCHTOWER_BIND_ADDRESS WATCHTOWER_PORT WATCHTOWER_TLS_HOSTS
compose() { docker compose --project-name gnnwatchtower --project-directory "$INSTALL_DIR" -f "$INSTALL_DIR/docker-compose.yml" "$@"; }
compose config --quiet
printf '[2/4] Imaj hazirlaniyor. Ilk kurulum internet hizina gore birkac dakika surebilir.\n'
compose build
printf '[3/4] Watchtower baslatiliyor...\n'
compose up -d --no-build
printf '[4/4] HTTPS hazirligi kontrol ediliyor...\n'
READY=0
for attempt in $(seq 1 30); do
    if compose exec -T watchtower sh -c 'curl --noproxy "*" --cacert data/cert.pem --max-time 3 -fsS https://localhost:3800/api/health >/dev/null' 2>/dev/null; then READY=1;break;fi
    sleep 1
done
[ "$READY" = 1 ] || fail "Uygulama henuz hazir degil. Klasor: $INSTALL_DIR. Bu klasorde docker compose -p gnnwatchtower logs --tail=30 calistirin."
read_value() { sed -n "s/^$1=//p" "$INSTALL_DIR/.env" | tail -1 | tr -d '\r'; }
BIND=$(read_value WATCHTOWER_BIND_ADDRESS); BIND=${BIND:-127.0.0.1}
PORT=$(read_value WATCHTOWER_PORT); PORT=${PORT:-3800}
case "$BIND" in 127.0.0.1) PANEL=localhost;; 0.0.0.0|::) PANEL=localhost;; *:*) PANEL="[$BIND]";; *) PANEL=$BIND;; esac
printf '\nWATCHTOWER HAZIR\nPanel: https://%s:%s\nKullanici adi: admin\n' "$PANEL" "$PORT"
if compose exec -T watchtower curl --noproxy '*' --cacert data/cert.pem -fsS https://localhost:3800/api/health | grep -q '"setup_required":true'; then
    printf 'Ilk parola: admin\nIlk giriste kendi parolanizi belirleyin.\n'
else
    printf 'Parola: daha once belirlediginiz parola (degistirilmedi).\n'
fi
printf 'Kurulum klasoru: %s\nSertifika uyarisi gorurseniz sunucunun sertifika parmak izini dogrulayin.\n' "$INSTALL_DIR"
printf 'Bu komutu tekrar calistirmak uygulamayi gunceller; veriler silinmez.\n'
