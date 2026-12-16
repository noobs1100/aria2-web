#!/bin/sh
set -eu
umask 077
version=${AW_VERSION:-latest}
base=https://github.com/noobs1100/aria2-web/releases/download/$version
if [ "$version" = latest ]; then base=https://github.com/noobs1100/aria2-web/releases/latest/download; fi
update=${AW_UPDATE:-0}
if [ "${1:-}" = update ]; then update=1; fi
if [ "$update" = 1 ]; then AW_NONINTERACTIVE=1; fi
mode=${AW_MODE:-auto}
port=${AW_PORT:-8181}
bind=${AW_BIND:-127.0.0.1}
state=$HOME/.local/share/aria2-web
fail(){ echo "$*" >&2; exit 1; }
case "$port" in ''|*[!0-9]*) fail "Invalid port";; esac
[ "$port" -ge 1 ] && [ "$port" -le 65535 ] || fail "Invalid port"
case "$bind" in ''|*[!0-9.]*) fail "Use an IPv4 address for AW_BIND";; esac
if [ "$mode" = auto ] && [ "$update" = 1 ] && [ -s "$state/mode" ]; then mode=$(cat "$state/mode"); fi
if [ "$mode" = auto ]; then
  if [ -d "$HOME/../alpine" ] && command -v proot >/dev/null; then mode=homedroid
  elif [ -n "${TERMUX_VERSION:-}" ] || [ -x "${PREFIX:-}/bin/pkg" ] && [ -e /system/bin/linker64 ]; then mode=termux
  elif docker info >/dev/null 2>&1; then mode=docker
  else mode=systemd
  fi
fi
echo "Selected $mode"
start_dir=$PWD
mkdir -p "$state"
existing=no
default_dir=$start_dir/downloads
if [ "$mode" = docker ] && docker container inspect aria2-web >/dev/null 2>&1; then
  existing=yes
  default_dir=$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/downloads"}}{{if eq .Type "volume"}}{{.Name}}{{else}}{{.Source}}{{end}}{{end}}{{end}}' aria2-web)
  [ -n "$default_dir" ] || fail "Existing container lacks a /downloads mount"
  mapping=$(docker port aria2-web 8080/tcp | head -1)
  port=${AW_PORT:-${mapping##*:}}
  bind=${AW_BIND:-${mapping%:*}}
elif [ "$mode" != docker ] && [ -s "$state/directory" ]; then
  default_dir=$(cat "$state/directory")
fi
password=${ARIA2_WEB_PASSWORD:-}
dir=${AW_DIR:-}
if [ "${AW_NONINTERACTIVE:-0}" != 1 ] && ( : </dev/tty ) 2>/dev/null; then
  if [ -z "$password" ]; then
    printf 'Admin password (blank keeps existing or generates one): ' >/dev/tty
    saved=$(stty -g </dev/tty)
    trap 'stty "$saved" </dev/tty' EXIT
    trap 'exit 1' INT TERM HUP
    stty -echo </dev/tty
    IFS= read -r password </dev/tty || exit 1
    stty "$saved" </dev/tty
    trap - EXIT INT TERM HUP
    printf '\n' >/dev/tty
  fi
  if [ -z "$dir" ]; then
    printf 'Download folder [%s]: ' "$default_dir" >/dev/tty
    IFS= read -r dir </dev/tty || exit 1
  fi
fi
if [ "$update" != 1 ] && [ "$existing" = yes ] && [ -z "$password$dir${AW_PORT:-}${AW_BIND:-}" ]; then
  docker update --restart unless-stopped aria2-web >/dev/null
  docker start aria2-web >/dev/null
  docker port aria2-web
  exit 0
fi
if [ -n "$dir" ]; then
  case "$dir" in /*) ;; *) dir=$start_dir/$dir;; esac
else
  dir=$default_dir
fi
case "$dir" in /*) mkdir -p "$dir"; dir=$(cd "$dir" && pwd);; esac
cd "$state"
if [ -z "$password" ] && [ "$existing" = yes ]; then
  password=$(docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' aria2-web | sed -n 's/^ARIA2_WEB_PASSWORD=//p')
fi
if [ -z "$password" ] && [ -s password ]; then password=$(cat password); fi
if [ -z "$password" ]; then password=$(head -c 24 /dev/urandom | base64); fi
export ARIA2_WEB_PASSWORD="$password"
[ -n "$password" ] || fail "Empty password"
backup=
if [ "$mode" = docker ]; then
  image=ghcr.io/noobs1100/aria2-web:$version
  if [ "$existing" = yes ]; then
    if [ "$update" = 1 ]; then docker pull "$image"; else image=$(docker inspect -f '{{.Image}}' aria2-web); fi
    config_mount=$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/config"}}{{if eq .Type "volume"}}{{.Name}}{{else}}{{.Source}}{{end}}{{end}}{{end}}' aria2-web)
    backup=aria2-web-previous-$$
    docker stop aria2-web >/dev/null
    docker rename aria2-web "$backup"
    rollback(){
      docker rm -f aria2-web >/dev/null 2>&1 || :
      docker rename "$backup" aria2-web
      docker start aria2-web >/dev/null
    }
    trap rollback EXIT
  fi
  docker run -d --name aria2-web --restart unless-stopped -e ARIA2_WEB_PASSWORD \
    -p "$bind:$port:8080" -v "$dir:/downloads" -v "${config_mount:-aria2-web-config}:/config" "$image"
else
  printf '%s\n' "$password" > password
  chmod 600 password
  os=linux
  case "$mode" in
    homedroid)
      if [ ! -x "$HOME/../alpine/usr/bin/aria2c" ]; then
        export PROOT_LOADER="$(dirname "$(readlink -f "$(command -v proot)")")/libproot-loader.so"
        export PROOT_TMP_DIR="$HOME/../../cache"
        proot -0 -r "$HOME/../alpine" -b /dev -b /proc -b /sys -w /root /usr/bin/env PATH=/bin:/usr/bin:/sbin:/usr/sbin /sbin/apk add aria2 ca-certificates
      fi
      ;;
    termux)
      os=android
      pkg install -y aria2 termux-services </dev/null
      ;;
    systemd)
      systemctl --user show-environment >/dev/null || fail "A systemd user session is required."
      if ! command -v aria2c >/dev/null; then
        if command -v apt-get >/dev/null; then sudo apt-get install -y aria2
        elif command -v dnf >/dev/null; then sudo dnf install -y aria2
        elif command -v pacman >/dev/null; then sudo pacman -S --needed --noconfirm aria2
        else fail "Install aria2c and rerun."
        fi
      fi
      ;;
    *) fail "AW_MODE must be docker, systemd, termux or homedroid";;
  esac
  case "$os-$(uname -m)" in
    linux-x86_64) arch=amd64;;
    linux-aarch64|linux-arm64) arch=arm64;;
    android-aarch64|android-arm64) arch=arm64;;
    *) fail "Unsupported CPU for $os";;
  esac
  curl -fsSL --retry 3 --connect-timeout 15 "$base/SHA256SUMS" -o sums.tmp
  hash=$(awk -v asset="aria2-web-$os-$arch" '$2==asset {print $1}' sums.tmp)
  [ "${#hash}" = 64 ] || fail "Missing release checksum"
  if ! echo "$hash  aria2-web" | sha256sum -c - >/dev/null 2>&1; then
    curl -fLsS --retry 3 --connect-timeout 15 "$base/aria2-web-$os-$arch" -o binary.tmp
    echo "$hash  binary.tmp" | sha256sum -c -
    chmod 700 binary.tmp
    mv binary.tmp aria2-web
  fi
  if [ "$mode" = homedroid ]; then
      if [ -s listen ] && [ -f service ] && [ ! -f stopped ]; then
        sh service stop
        i=0
        while ! flock -n 0 <lock 2>/dev/null; do
          sleep 1
          i=$((i+1))
          [ "$i" -lt 20 ] || fail "Could not stop previous supervisor"
        done
      fi
  fi
  if [ -s listen ]; then
    old=$(cat listen)
    bind=${AW_BIND:-${old%:*}}
    port=${AW_PORT:-${old##*:}}
  fi
  printf '%s\n' "$bind:$port" > listen
  printf '%s\n' "$dir" > directory
  cat > run <<'RUN'
cd "$HOME/.local/share/aria2-web" || exit 1
export ARIA2_WEB_PASSWORD="$(cat password)"
exec ./aria2-web -config "$PWD/config" -listen "$(cat listen)" -dir "$(cat directory)"
RUN
  case "$mode" in
    systemd)
      mkdir -p "$HOME/.config/systemd/user"
      cat > "$HOME/.config/systemd/user/aria2-web.service" <<'UNIT'
[Unit]
Description=aria2-web download manager
[Service]
ExecStart=/bin/sh %h/.local/share/aria2-web/run
Restart=always
RestartSec=5
[Install]
WantedBy=default.target
UNIT
      systemctl --user daemon-reload
      systemctl --user enable aria2-web.service
      systemctl --user restart aria2-web.service
      loginctl enable-linger "$(id -un)" || echo "Start on login only. Linger permission unavailable."
      ;;
    termux)
      svc=$PREFIX/var/service/aria2-web
      mkdir -p "$svc" "$HOME/.termux/boot"
      printf '#!%s/bin/sh\nexec sh "$HOME/.local/share/aria2-web/run" >>"$HOME/.local/share/aria2-web/log" 2>&1\n' "$PREFIX" > "$svc/run"
      chmod 700 "$svc/run"
      printf '#!%s/bin/sh\n. "$PREFIX/etc/profile.d/start-services.sh"\n' "$PREFIX" > "$HOME/.termux/boot/aria2-web"
      chmod 700 "$HOME/.termux/boot/aria2-web"
      export SVDIR="$PREFIX/var/service"
      sh "$PREFIX/etc/profile.d/start-services.sh"
      sleep 2
      sv up "$svc"
      sv restart "$svc"
      ;;
    homedroid)
      cat > service <<'SERVICE'
cd "$HOME/.local/share/aria2-web" || exit 1
case "$1" in
  start) nohup sh ./service supervise </dev/null >>log 2>&1 & ;;
  stop) touch stopped ;;
  supervise)
    touch lock
    exec <lock
    flock -n 0 || exit 0
    rm -f stopped
    export PROOT_LOADER="$(dirname "$(readlink -f "$(command -v proot)")")/libproot-loader.so"
    export PROOT_TMP_DIR="$HOME/../../cache"
    while [ ! -f stopped ]; do
      export ARIA2_WEB_PASSWORD="$(cat password)"
      target=/mnt/aw-downloads
      if [ "$(cat directory)" = "$(cd "$HOME/../alpine" && pwd -P)/media" ]; then target=/media; fi
      proot -0 --kill-on-exit -r "$HOME/../alpine" -b /dev -b /proc -b /sys \
        -b "$PWD:/mnt/homedroid" -b "$(cat directory):/mnt/aw-downloads" \
        -w /mnt/homedroid /usr/bin/env PATH=/bin:/usr/bin /bin/sh -c 'echo $$ > app.pid; exec ./aria2-web -listen "$1" -config /mnt/homedroid/config -dir "$2"' sh "$(cat listen)" "$target" </dev/null &
      child=$!
      while kill -0 "$child" 2>/dev/null; do
        if [ -f stopped ]; then
          kill -TERM "$(cat app.pid)" 2>/dev/null
          sleep 3
          kill -TERM "$child" 2>/dev/null
          break
        fi
        sleep 3
      done
      wait "$child"
      [ -f stopped ] || sleep 4
    done
    ;;
esac
SERVICE
      hook='[ -f "$HOME/.local/share/aria2-web/stopped" ] || sh "$HOME/.local/share/aria2-web/service" start'
      grep -Fqx "$hook" "$HOME/.mkshrc" 2>/dev/null || printf '\n%s\n' "$hook" >> "$HOME/.mkshrc"
      sh service start
      ;;
  esac
fi
host=$bind
[ "$host" != 0.0.0.0 ] || host=127.0.0.1
i=0
while [ "$i" -lt 15 ]; do
  if printf 'user = "admin:%s"\n' "$(printf '%s' "$ARIA2_WEB_PASSWORD" | sed 's/[\\"]/\\&/g')" | curl -q -K - --noproxy '*' -fsS --max-time 3 -H 'X-Aria-Web: 1' -d '{"action":"list"}' "http://$host:$port/ui" >/dev/null 2>&1; then
    if [ "$mode" = docker ]; then
      trap - EXIT
      printf '%s\n' "$password" > password
      chmod 600 password
      if [ -n "$backup" ]; then docker rm "$backup" >/dev/null; fi
    fi
    echo "$mode" > mode
    echo "Ready on $bind:$port. Login admin. Read password with cat $state/password"
    exit 0
  fi
  sleep 1
  i=$((i+1))
done
fail "Startup check failed. Check $mode logs and port $port."
