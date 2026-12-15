<img src="assets/icon.svg" width="48" height="48" alt="">

# aria2-web

A small web queue for direct HTTP and HTTPS downloads. Paste a link, pause or resume individual downloads or the whole queue, move queued items to the top, retry failures, and clear finished entries. Removing a download leaves files on disk.

## Docker

```sh
docker build -t aria2-web .
docker run -d --name aria2-web -p 127.0.0.1:8080:8080 -v aria2-data:/downloads aria2-web
```

Open [localhost:8080](http://localhost:8080). The image includes aria2. To use a host folder, replace `aria2-data` with its absolute path and ensure UID 1000 can write there.

## Linux binary

Install `aria2c` (Debian or Ubuntu package `aria2`). The binary embeds the entire UI and starts a private aria2 process. No separate daemon or Node installation is needed.

```sh
./aria2-web -dir ./downloads -listen 127.0.0.1:8080
```

Build from source with Go 1.24.4 or newer.

```sh
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o aria2-web .
```

Keep the download directory and its hidden session and control files to restore unfinished jobs. Resume depends on server support for HTTP range requests. Finished history lasts until restart.

Use only on a trusted machine. The UI and API can fetch URLs reachable from the server. Keep it on localhost or behind an HTTPS proxy. Download links may contain secrets and are stored in the session file.

Magnet links and .torrent URL paths are rejected. Automatic torrent and Metalink handling is disabled. If a server returns torrent metadata behind another URL, it stays an ordinary file.

## Login and API

Sign in as `admin`. By default a temporary password is printed at startup (use `docker logs aria2-web` for Docker). For a stable password set the `ARIA2_WEB_PASSWORD` environment variable before starting the binary, or pass it through with `docker run -e ARIA2_WEB_PASSWORD ...`.

Open [API & keys](http://localhost:8080/docs) to create or revoke keys and see all actions and curl examples. Copy each key when created. Only hashes and names persist in the download volume. Keys grant full queue access, including download URLs.

```sh
curl -H "Authorization: Bearer $ARIA_KEY" -H 'Content-Type: application/json' \
  -d '{"action":"list"}' http://localhost:8080/api
```

## Prebuilt downloads

[GitHub Releases](https://github.com/noobs1100/aria2-web/releases/latest) provides Linux AMD64, Linux ARM64 and Android ARM64 executables and SHA-256 checksums. The container image is `ghcr.io/noobs1100/aria2-web:latest`.

### Termux on ARM64 Android

Run in the Termux home directory. Android shared storage usually blocks executable files.

```sh
cd "$HOME"
pkg install aria2 curl
curl -fL https://github.com/noobs1100/aria2-web/releases/latest/download/aria2-web-android-arm64 -o aria2-web
chmod +x aria2-web
./aria2-web
```

Open http://127.0.0.1:8080 on the phone. For shared downloads, run `termux-setup-storage` once and start with `./aria2-web -dir "$HOME/storage/downloads"`.

### HomeDroid

For Android app sandboxes with a relocated Termux runtime, set `ARIA2_ANDROID_PREFIX` to the absolute directory containing `bin/aria2c`, its shared libraries in `lib`, OpenSSL providers in `lib/ossl-modules` and `etc/tls/cert.pem`. Launch with `/system/bin/linker64 "$PWD/aria2-web-android-arm64"`. Regular Termux users can use the simpler instructions above.
