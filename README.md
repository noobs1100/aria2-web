<img src="assets/icon.svg" width="52" alt="">

# aria2-web

A lightweight web interface and API for direct HTTP and HTTPS downloads. The Go binary embeds the UI and starts its own aria2 process. No Node.js, database or separate RPC setup is required.

[Container image](https://github.com/noobs1100/aria2-web/pkgs/container/aria2-web) · [Download binaries](https://github.com/noobs1100/aria2-web/releases/latest) · [API](#api)

- Pause and resume individual jobs or the whole queue.
- Filter by status, move queued jobs to the top, retry failures and clear history.
- Track progress, speed and estimated time remaining.
- Create and revoke API keys in the browser.

Magnet links and URLs ending in `.torrent` are rejected. Automatic torrent and Metalink handling is disabled. A server that returns torrent metadata behind another URL can only deliver it as a regular file.

## One-command setup

Setup asks for an **admin password** and a **download folder**. Press Enter for a generated password and `./downloads` inside the directory where you ran setup. Blank answers on a rerun keep your existing settings. To skip either prompt, set `ARIA2_WEB_PASSWORD` or `AW_DIR` before running setup. Set `AW_NONINTERACTIVE=1` to skip both prompts.

Rerun the installer with a new password to change it. Changing the download root leaves existing files in place. Finish or clear pending jobs first. Changing settings on a Docker installation recreates the container. The installer preserves the image, mapped web port and download mount unless overridden. Use your own deployment configuration for containers with custom options.

### Windows PowerShell

Run this in PowerShell on Windows x64. [Review the installer](install.ps1) before running it.

```powershell
irm https://raw.githubusercontent.com/noobs1100/aria2-web/main/install.ps1 | iex
```

The installer uses Docker Desktop when its Linux engine is running. Otherwise it downloads and verifies the Windows binaries, starts a scheduled task named `aria2-web` and runs it at each sign-in. The scheduled task runs as your user and requires a signed-in session.

Open [localhost:8181](http://127.0.0.1:8181) as **admin**. Read the generated password in PowerShell with

```powershell
Get-Content "$env:LOCALAPPDATA\aria2-web\password"
```

To force native Windows mode and allow LAN access on a trusted network, use

```powershell
$env:AW_MODE='windows'; $env:AW_BIND='0.0.0.0'; irm https://raw.githubusercontent.com/noobs1100/aria2-web/main/install.ps1 | iex
```

Windows Firewall may require an inbound rule for LAN access. Set `$env:ARIA2_WEB_PASSWORD`, `$env:AW_DIR` or `$env:AW_PORT` before installation to customize the password, folder or port.

### Linux and Android

Run this in a Linux shell, Termux or the HomeDroid SSH shell. It requires curl. [Review the installer](install.sh) before running it.

```sh
curl -fsSL https://raw.githubusercontent.com/noobs1100/aria2-web/main/install.sh | sh
```

Open [localhost:8181](http://127.0.0.1:8181) and sign in as **admin**. For a new install, read the generated password with `cat ~/.local/share/aria2-web/password`. To choose your own, export `ARIA2_WEB_PASSWORD` before installing.

| Environment | What runs | Restart behavior |
| --- | --- | --- |
| Linux with a working Docker daemon | GHCR container | Docker restarts it unless manually stopped |
| Linux without Docker | systemd user service | Restarts on failure and starts at boot if linger is allowed, otherwise at login |
| ARM64 Termux | termux-services (runit) | Starts with Termux services. Install and open Termux:Boot once for reboot startup |
| ARM64 HomeDroid | Supervised Linux binary inside the existing Alpine environment | Restarts after a crash. After reboot or Android killing the supervisor, open a HomeDroid SSH shell to start it again |

To allow LAN access on a trusted network, use the following command. The service listens on all IPv4 interfaces. Use HTTPS for remote access.

```sh
curl -fsSL https://raw.githubusercontent.com/noobs1100/aria2-web/main/install.sh | AW_BIND=0.0.0.0 AW_PORT=8181 sh
```

- Set `AW_MODE` to `docker`, `systemd`, `termux` or `homedroid` to force a mode. The systemd mode needs a working user session and may use sudo to install aria2.
- Set `AW_DIR` to a writable directory, for example `/hdd/hdd3/media`. Relative paths start at the directory where you run setup. The container uses UID 1000.
- With no overrides the installer starts an existing `aria2-web` container and sets its restart policy. The manual commands below are alternatives to the installer.
- Manage the service with `docker restart aria2-web`, `systemctl --user restart aria2-web`, or `sv restart aria2-web` on Termux. For HomeDroid use `sh ~/.local/share/aria2-web/service stop` or `sh ~/.local/share/aria2-web/service start`. The HomeDroid installer adds a startup line to `~/.mkshrc`. Its log is at `~/.local/share/aria2-web/log`.

## Update an installed service

Run the installer in update mode with the same account as the original setup. It downloads the latest release, verifies native executables against SHA256SUMS, and reuses the existing password, port, directory and application settings. Back up both volumes before upgrading. Custom Docker deployments should pull the new image and recreate the container with their own run options.

Linux, Termux and HomeDroid

```sh
curl -fsSL https://raw.githubusercontent.com/noobs1100/aria2-web/main/install.sh | sh -s -- update
```

Windows PowerShell

```powershell
$env:AW_UPDATE='1'; try { irm https://raw.githubusercontent.com/noobs1100/aria2-web/main/install.ps1 | iex } finally { Remove-Item Env:AW_UPDATE }
```

## Docker

The public GitHub Container Registry image includes aria2 and supports Linux AMD64 and ARM64. No registry login is required.

```sh
docker pull ghcr.io/noobs1100/aria2-web:latest
docker run -d --name aria2-web \
  --restart unless-stopped \
  -p 127.0.0.1:8081:8080 \
  -v aria2-web-config:/config \
  -v aria2-data:/downloads \
  ghcr.io/noobs1100/aria2-web:latest
docker logs aria2-web
```

Open [Downloads](http://127.0.0.1:8081) or [API & keys](http://127.0.0.1:8081/docs). Sign in as **admin** with the temporary password from the logs. It changes on each restart unless you set `ARIA2_WEB_PASSWORD`.

### LAN access with a host directory and fixed password

Use this example instead of the command above for a new installation on a trusted network. In Bash, enter a password when prompted. The directory must be writable by UID 1000, GID 1000.

```bash
read -rsp 'Admin password: ' ARIA2_WEB_PASSWORD
echo
export ARIA2_WEB_PASSWORD
docker run -d --name aria2-web \
  --restart unless-stopped \
  -p 8081:8080 \
  -e ARIA2_WEB_PASSWORD \
  -v aria2-web-config:/config \
  -v /hdd/hdd3/media:/downloads \
  ghcr.io/noobs1100/aria2-web:latest
unset ARIA2_WEB_PASSWORD
```

Visit `http://<host-ip>:8081`. This publishes port 8081 on all interfaces. HTTP sends credentials without encryption. Use HTTPS through a reverse proxy for remote access and restrict who can reach the service. Anyone with queue access can fetch URLs reachable from the server.

## Linux

Install `aria2c` (package `aria2` on Debian and Ubuntu). Download the executable for your CPU and verify it against [SHA256SUMS](https://github.com/noobs1100/aria2-web/releases/latest/download/SHA256SUMS).

| Platform | Binary |
| --- | --- |
| Windows x64 | [aria2-web-windows-amd64.exe](https://github.com/noobs1100/aria2-web/releases/latest/download/aria2-web-windows-amd64.exe) |
| Linux x86-64 | [aria2-web-linux-amd64](https://github.com/noobs1100/aria2-web/releases/latest/download/aria2-web-linux-amd64) |
| Linux ARM64 | [aria2-web-linux-arm64](https://github.com/noobs1100/aria2-web/releases/latest/download/aria2-web-linux-arm64) |
| Android ARM64 | [aria2-web-android-arm64](https://github.com/noobs1100/aria2-web/releases/latest/download/aria2-web-android-arm64) |

For example, on Linux x86-64 run

```sh
chmod +x aria2-web-linux-amd64
./aria2-web-linux-amd64 -listen 127.0.0.1:8080 -dir ./downloads
```

The binary defaults to [localhost:8080](http://127.0.0.1:8080) and `./downloads`. The same admin login and password environment variable work on all platforms.

## Termux on ARM64 Android

Run from the Termux home directory. Android shared storage usually blocks executable files.

```sh
cd "$HOME"
pkg install aria2 curl
curl -fL https://github.com/noobs1100/aria2-web/releases/latest/download/aria2-web-android-arm64 -o aria2-web
chmod +x aria2-web
./aria2-web
```

Open [localhost:8080](http://127.0.0.1:8080) on the phone. To save files in shared Downloads, run `termux-setup-storage` once, grant permission and start with `./aria2-web -dir "$HOME/storage/downloads"`.

### HomeDroid

HomeDroid needs a separate ARM64 Android aria2 runtime. The tested layout uses the Termux aria2 executable under `term/bin/aria2c`, its shared libraries under `term/lib`, OpenSSL providers under `term/lib/ossl-modules` and the CA bundle at `term/etc/tls/cert.pem`. With the downloaded Android binary saved as `aria2-web` beside the `term` directory, run

```sh
export ARIA2_ANDROID_PREFIX="$PWD/term"
/system/bin/linker64 "$PWD/aria2-web" -listen 127.0.0.1:8080
```

## Queue controls

Paste one URL per line and press **Add**. Use **Filename and speed** to rename one file or set a per-file rate for a batch. **Speed** changes the limit on an unfinished job. Rates are in KiB/s and zero means unlimited.

**Download limits and categories** saves a global speed cap, a concurrency limit (1–100) and extension rules such as `mp4,mkv = Movies`. Routing uses the chosen filename or URL path. A manual folder overrides rules. Unmatched files use the saved default.

Select individual rows or **Select visible** to pause, resume or remove queue entries. Removing entries keeps files. **Delete failed files** asks for confirmation before deleting eligible partial files. When a source rejects resume, **Start fresh** creates a new download with a unique name and keeps the old partial file. The UI follows the system dark mode setting.

## Choose a download folder

In **Save to**, enter a relative folder such as `Videos/Series` and click **Add** for a one-off download. Click **Save as default** to use that folder for future downloads. Leave the field empty when adding a link to use the saved default. Save `.` to reset the default to the configured root.

Select **Save location** to keep a reusable shortcut for the folder you entered. Tap a shortcut to use it for the next download. Select **Save as default** to make it the default instead. Shortcuts are shared across browsers on the same server. Removing a shortcut with **×** leaves its files intact.

The server creates missing subfolders under the setup directory. Absolute paths, parent traversal and symbolic links are rejected. Inside Docker the root appears as `/downloads`. Existing jobs keep their original destinations.

Use **Copy link** to copy a download’s source URL. Treat signed links as private. **Move** lets you choose a saved location, a new subfolder or the root for an unfinished job. Active downloads pause during the move and resume automatically. Paused downloads stay paused. The destination must be on the same filesystem and must not already contain the file or its resume data. Resume requires server support for HTTP range requests.

Use **Extract ZIP** on a completed ZIP download to preview its contents and unpack it on the server. The default creates a folder named after the archive beside it. You can choose a saved location or enter a new folder relative to the download root. The parent must already exist. The app keeps the ZIP and refuses to overwrite an existing folder. You can close the dialog while extraction runs and reopen it to check progress or cancel. If the app stops abruptly during extraction, check the output folder for incomplete files before retrying.

**Extracted** stays visible across restarts. Use **Delete ZIP** on an extracted download to remove the original archive and keep the extracted files.

ZIP extraction handles one archive at a time, up to 100,000 entries and 256 GiB unpacked. It rejects encrypted archives, symbolic links and paths outside the output folder. Nested archives are extracted as files.

For a failed download, **Clear** removes the history entry and keeps the files. **Delete files** permanently removes the partial file and its matching `.aria2` resume data after confirmation. The web UI refuses deletion if it cannot verify the partial file or another unfinished job may be using it. The API cannot delete files.

## API

Open **API & keys** at `/docs`, give the key a name and select **Create key**. Copy it immediately. Only the name and hash are stored. Keys can read download URLs and control every job. Only the admin login can create or revoke keys.

Set `ARIA_KEY` to your key. These examples use the Docker port. For the binary, change 8081 to 8080.

```sh
curl -fsS -H "Authorization: Bearer $ARIA_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"action":"add","url":"https://example.org/file.zip","folder":"Archives"}' \
  http://127.0.0.1:8081/api

curl -fsS -H "Authorization: Bearer $ARIA_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"action":"list"}' http://127.0.0.1:8081/api
```

The optional `folder` field overrides the default for one job. The list response contains three arrays in order — active, waiting (including paused), and stopped. Use a job's `gid` as the `id` for actions such as `{"action":"pause","id":"YOUR_GID"}`. See `/docs` for all actions and responses.

## Storage and restarts

Keep both Docker volumes mounted. Media and its .aria2 control files live in /downloads. The /config volume stores API key hashes, folder shortcuts, limits, routing rules and session state. Native services use a separate state directory. Standalone binaries default to a per-download-root directory under the user configuration directory. Override with `-config` or `ARIA2_WEB_CONFIG`. On first startup the application migrates legacy hidden state from the media folder. The unauthenticated `/healthz` endpoint returns 204 when aria2 responds. Protect it because saved URLs may contain credentials. Resume depends on HTTP range support. Completed ZIP entries survive restarts so you can extract them later. Other completed entries reset on restart. Removing a job leaves files on disk.

## Build from source

Use Go 1.24.4 or newer for a Linux build, or build the Docker image locally.

```sh
go test ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o aria2-web .
docker build -t aria2-web .
```


## Test and release

`./release.sh` runs Go tests and vet, then builds all four binaries and SHA256SUMS. For the browser suite install Playwright and Chromium and run `AW_BINARY=./dist/aria2-web-linux-amd64 node tests/e2e.cjs` on Linux with aria2 installed. Pushing a version tag runs the test suite, publishes the multi-platform GHCR image, and creates the GitHub release from the tested binaries.
