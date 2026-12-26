---
name: easy-vdl-cli
description: Auto-install and use the evdl CLI to control a self-hosted Easy-VDL media server: parse/download short videos, inspect download tasks, pull completed media locally, check creator subscriptions, and view live stream monitoring status.
---

# Easy-VDL CLI (`evdl`) Skill

Use the `evdl` command-line tool whenever the user asks to parse, download, inspect, or manage videos, subscriptions, or live recordings on their Easy-VDL NAS instance.

## Step 0: Deploy Easy-VDL Server (If Not Installed Yet)
If the user does **not** yet have a running Easy-VDL server (requires an **x86_64 / amd64** Docker host such as Synology, QNAP, Unraid, TrueNAS, or Linux), guide them or deploy the official image `easynashub/easy-vdl:latest` in **Bridge mode** (never `network_mode: host`, to avoid port `80` / `5432` conflicts; if you change `EASY_VDL_PORT`, keep the container port mapping identical, e.g. `-p 5858:5858 -e EASY_VDL_PORT=5858`):

- **Docs & `docker-compose.yml`**: https://github.com/wlaosj/easy-vdl-docker
- **Docker Hub**: https://hub.docker.com/r/easynashub/easy-vdl
- **Intel / AMD iGPU (`docker run`; omit `--device=/dev/dri:/dev/dri` on CPU-only hosts)**:
  ```bash
  docker run -d --name easy-vdl -p 888:80 -p 8001:8001 \
    --memory=4g --shm-size=1g \
    --device=/dev/dri:/dev/dri \
    --cap-add PERFMON \
    -v $(pwd)/downloads:/app/downloads \
    -v $(pwd)/logs:/app/logs \
    -v $(pwd)/database:/app/database \
    -e EASY_VDL_PORT=80 -e PUID=1000 -e PGID=100 -e TZ=Asia/Shanghai \
    -e HF_HOME=/app/database/huggingface \
    -e EASY_VDL_ADMIN_USERNAME=admin -e EASY_VDL_ADMIN_PASSWORD=admin123456 \
    --restart unless-stopped \
    easynashub/easy-vdl:latest
  ```
- **NVIDIA GPU** (requires `nvidia-container-toolkit`): replace `--device=/dev/dri:/dev/dri` above with `--gpus all`.
- **Storage recommendation**: Mount `/app/database` and `/app/logs` on **SSD** (keeps PostgreSQL responsive and avoids waking HDDs); mount `/app/downloads` on a large HDD / NAS pool.
- **Optional pre-activation env**: `-e SNIFFER_LICENSE_KEY=<LICENSE_KEY>` activates Pro/Lifetime features automatically on boot.
- **Wait until ready (first boot takes ~30–60s)**:
  ```bash
  docker inspect -f '{{.State.Health.Status}}' easy-vdl   # wait for: healthy
  curl -fsS http://<SERVER_IP>:888/api/system/health
  ```
- **First login**: Open `http://<SERVER_IP>:888` with `admin` / `admin123456` (change password promptly). You can either create a token in **Settings → API Token**, or let `evdl login --user ... --password ...` mint a revocable device token directly (Step 2).
- **Editions & Licensing (3 tiers — do not mistake license errors for bugs)**:
  - **Free / Base**: Single-link parsing, preview & download for 5 core platforms (Douyin, Xiaohongshu, Bilibili, YouTube ≤4K, NetEase single tracks), task history queries, local media pulls (`evdl pull`), API Token & `evdl` CLI/AI access.
  - **Pro (Term License, 1 instance)**: Full-platform downloads (TikTok, Kuaishou, Instagram, X, NetEase playlists, galleries, ZIP archives, YouTube 8K, universal sniffer, 0-second fast delivery), automated background creator subscriptions (`subs`), standard live stream monitoring & recording (`live`), automatic YouTube Cookie refresh (`cookie.youtube_auto_update`), backup/restore, mobile app & 1-on-1 support.
  - **Lifetime (Permanent License, 2 instances)**: Everything in Pro plus danmu highlight clipping (`evdl highlights`), Telegram Bot 2GB media transfer (whitelist Chat IDs), and `pandatv` & `sooplive` live platforms (priority access).
  - Activated without restart in WebUI **Settings → License** (or via `SNIFFER_LICENSE_KEY`). If any command returns HTTP 403 mentioning license or lifetime priority access, tell the user instead of retrying.
- **WebUI-only features (not yet in `evdl` CLI)**: noVNC visual login / Cookie QR scanning, proxy configuration, license activation/query, live bilingual subtitles, notification channels (WeCom / Telegram / Bark / ServerChan³), backup/restore, and one-click hotpatch upgrade.
- **AI Highlight Clipping workflow (Lifetime)**:
  ```bash
  evdl highlights streamers --sort danmu --json
  evdl highlights records "<anchor_name_or_sub_id>" --sort danmu --json
  evdl highlights analyze <record_id> --type high_energy --strategy hybrid --max 5 --max-sec 35 --watch
  evdl highlights segments <record_id> --json
  evdl highlights pull <record_id> --top 3 --max-sec 35 --extract --out ~/Desktop --json
  evdl highlights pull <record_id> --top 1 --max-sec 35 --burn --extract --out ~/Desktop --json
  evdl highlights pull <record_id> --ids <seg_id> --range 930:960 --extract --out ~/Desktop --json
  ```
- **Compliance note**: Easy-VDL is a neutral self-hosted media archiving tool; advise users to use a secondary account when configuring site cookies.

## Step 1: Auto-Install (Zero-sudo, Cross-Platform)
Before running `evdl`, check whether it is installed (`command -v evdl || test -x "$HOME/.local/bin/evdl"`). If missing, install it automatically without `sudo`:

- **macOS / Linux**:
  ```bash
  curl -fsSL https://easy.921217.xyz/downloads/easy_vdl/cli/install.sh | sh
  export PATH="$HOME/.local/bin:$PATH"
  ```
- **Windows (PowerShell)**:
  ```powershell
  irm https://easy.921217.xyz/downloads/easy_vdl/cli/install.ps1 | iex
  ```

## Step 2: Bind / Authenticate (One-Time Setup)
Replace `888` with your actual mapped host port (default Docker Compose/Run uses `888`).

- **Preferred (API Token from Easy-VDL WebUI → Settings → API Token)**:
  ```bash
  evdl login --server http://<SERVER_IP>:888 --token <API_TOKEN> --json
  ```
- **Non-interactive Username + Password (recommended for headless AI agents — automatically mints a revocable device API Token without storing the password)**:
  ```bash
  evdl login --server http://<SERVER_IP>:888 --user <USERNAME> --password '<PASSWORD>' --json
  ```
  (Omit `--password` only in an interactive terminal to prompt securely.)
- **Stateless / Sandbox override**:
  `EVDL_SERVER=http://<SERVER_IP>:888 EVDL_TOKEN=<API_TOKEN> evdl status --json`

## Step 3: Core Commands (Always pass `--json` for structured parsing)
1. **Verify connection, identity & system health**:
   ```bash
   evdl whoami --json
   evdl status --json
   ```
2. **Parse media metadata without downloading**:
   ```bash
   evdl parse "<URL>" --json
   ```
3. **Download media from any platform (accepts raw share text or URL; `--pull` waits and downloads locally)**:
   ```bash
   evdl download "<URL_OR_SHARE_TEXT>" --watch --json
   evdl download "<URL_OR_SHARE_TEXT>" --pull --out ./downloads --json
   ```
4. **Query history & pull any completed media (video/audio/gallery ZIP) locally (supports 8-char short ID)**:
   ```bash
   evdl tasks --limit 20 --status completed --json
   evdl tasks --search "<keyword>" --json
   evdl pull <task_id_or_short_id> --out ./downloads --json
   evdl tasks cancel <task_id> --json
   evdl tasks retry <task_id> --json
   ```
5. **Creator video subscriptions (all support 8-char short ID or nickname)**:
   ```bash
   evdl subs list [--platform x] [--type user|favorite] --search "<name>" --json
   evdl subs add "<PROFILE_URL>" [--type user|favorite] --auto --interval 28800 --json
   evdl subs config <id_or_name> [--auto=true] [--interval 28800] [--quality best] [--nfo=true] [--status active|paused] --json
   evdl subs delete <id_or_name> --json
   evdl subs check <id_or_name> --json
   evdl subs sync <id_or_name> --json
   evdl subs batch-download <id_or_name> [--count 20 | --all | --days 30] [--media-type all|video|image] [--concurrency 1] [--watch] --json
   evdl subs batch-status [id_or_name] --json
   evdl subs batch-cancel <id_or_name> --json
   evdl subs retry <id_or_name> [--concurrency 1] --json
   evdl subs videos <id_or_name> --status downloaded --limit 20 --json
   evdl subs download [sub_id_or_name] <video_id_or_short_id> --json
   evdl subs pull <sub_id_or_name> <video_id_or_short_id> --out ./downloads --json
   ```
   - X/Twitter subscription auto-routing: `https://x.com/<handle>` defaults to `--type user` (creator media videos & GIFs); `https://x.com/<handle>/likes` auto-routes to `--type favorite` (likes). Use `--type` to override explicitly.
6. **Live stream monitoring, settings & recordings (all support 8-char short ID or anchor name)**:
   ```bash
   evdl live status --online --json
   evdl live list --platform douyin --json
   evdl live add "<ROOM_URL>" --auto-record --danmu --retention-days 7 --mp4 --date-folder --json
   evdl live config <id_or_name> [--danmu=true] [--danmu-export=true] [--retention-days 7] [--auto-record=true] [--mp4=true] [--split=true --split-duration 3600] [--date-folder=true] [--notify=true] [--quality 原画] --json
   evdl live delete <id_or_name> --json
   evdl live start <id_or_name> --json
   evdl live stop <id_or_name> --json
   evdl live records --limit 20 --json
   evdl live records delete <record_id_or_short_id> [--delete-file] --json
   evdl live pull <record_id_or_short_id> [--danmu | --srt | --ass | --xml | --companions | --list-files] --out ./downloads --json
   ```
7. **Server-side video frame snapshots (zero full-video download — ideal for AI visual analysis)**:
   ```bash
   evdl snapshot <task_or_live_short_id> --count 6 --grid --out ./snaps --json
   evdl snapshot <task_or_live_short_id> --at 00:01:20 --out ./snaps --json
   evdl snapshot <task_or_live_short_id> --count 4 --out ./snaps --json
   evdl stream-url <task_or_live_short_id> --quality 720p --json
   ```
8. **Self-discovery & CLI upgrade**:
   ```bash
   evdl --help                     # Top-level overview
   evdl subs --help                # Full video subscription subcommand guide
   evdl live --help                # Full live monitoring & recording guide
   evdl tasks --help               # Full download center subcommand guide
   evdl <cmd> <subcmd> --help      # Exact flags for any subcommand
   evdl skill                      # Print this embedded AI manual directly from the binary
   evdl upgrade --check --json
   evdl upgrade --json
   ```

## Step 4: Version Update Notice Policy (Important for AI Agents)
- `evdl` checks for updates at most once every 24 hours and **never** auto-upgrades silently.
- When a newer version is available, `evdl` prints a single notice line to `stderr` (leaving `stdout` JSON completely clean) and includes `cli_update` in `evdl status --json`.
- **Agent Rule**: Whenever you see a newer `evdl` version notice in `stderr` or `cli_update`, briefly notify the user at the end of your reply and ask if they would like you to run `evdl upgrade`. Never run `evdl upgrade` silently without user confirmation.
