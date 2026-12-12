# Clutter

A lightweight, self-hosted, filesystem-first media viewer and file manager for the messy folders that don't belong in Jellyfin or Immich—random screenshots, clips, audio snippets, PDFs, notes, archives, and mixed dumps.

Packaged as a **single container** (pure Go standard-library backend + embedded React/TypeScript/Tailwind frontend) with **zero database ingest** and first-class support for **spindown HDDs and mergerfs pools**.

---

## Highlights

### Browsing & Navigation
- **Filesystem-First**: Reads directly from your mounted volumes with zero database lock-in.
- **Multi-Mount & Spindown-Safe**: Mount multiple independent drives or pools via `MOUNTS` (e.g. `SSD1`, `HDD Pool`, `HDD1:ro`) with custom renamable display labels (`mounts.json`). Sleeping drives are **never pinged** until you explicitly open them—top-level outer folder names are cached in `mount-tree-cache.json` and refreshed only when a mount is used.
- **Layered (BFS) Paginated Recursive View**: Toggle **Recursive** on any folder to flatten nested subfolders into one browsable stream—traversing horizontally layer-by-layer with pause-and-resume pagination (500 items per page, auto-load on scroll, **Load more**, or **Load all**) so even multi-terabyte folders open instantly with no hard cap.
- **Folder Shortcuts**: Right-click any folder (in the sidebar or grid/list) to pin a **Shortcut** to the top of the left sidebar (supports drag-to-move, custom alias renaming, per-user persistence, and permission filtering).
- **Multi-Select Type Filters & Smart Sorting**: Combine filters (`Folders`, `Images`, `Video`, `Audio`, `Docs`, `Other`) with stem-first natural + Unicode/Japanese Gojūon sorting (`01`, `1`, `1,2`, `1.2`, `1.10`, `1v2`, `2`, `10`, Hiragana/Katakana, Latin accents).
- **Virtualized Grid & List Views**: Smooth scrolling across thousands of items, resizable sidebar, visualizer follow & last-viewed highlight, and full right-click context menus everywhere.

### Unified Media, Document & Archive Viewer
- **Images**: Zoomable (`Fit` / `%` / drag-pan / `Ctrl+Wheel`), EXIF-aware SSD-cached thumbnails, and automatic `ffmpeg` JPEG previews for HEIC/TIFF/RAW.
- **Video**: Native playback with HTTP `Range` seeking, optional **Autoplay**, `ffmpeg` poster thumbnails, and live `ffmpeg` transcoding fallback for `.mkv`/`.avi`/`.wmv`/`.flv`.
- **Audio**: Inline player with auto-advance.
- **Documents**: Inline PDF viewer with first-page thumbnails (`poppler-utils`), sanitized Markdown renderer, and inline text/Markdown editor (`Ctrl+S`).
- **Archives**: Inspect `.zip`, `.tar`, `.tar.gz`, `.tgz`, `.cbz` contents with search, inline file peek, and single-entry download without extracting.
- **Slideshow, Mobile & Info Drawer (`I`)**: Slideshow mode, touch swipe, PWA manifest, and on-demand metadata drawer (resolution, `ffprobe` codec/bitrate/FPS/duration, EXIF camera/date, SHA-256).

### Organizing, Uploads, Sharing & Auth
- **Viewer Edit Mode (`E`)**: Quick triage directly in the viewer—rename (`R`), lossless/on-disk 90° rotate (`[` / `]`), move (`M`), trash (`Del`), and **`1`–`5` pinned quick-move folder slots**.
- **Drag-to-Sidebar Move, Bulk Rename & Toast Undo**: Drag files or multi-select batches onto any sidebar folder or shortcut, run pattern bulk renames (sequence, prefix, suffix, find/replace), and undo moves or trashes with one click.
- **Recoverable Trash**: Dedicated Trash view with thumbnails, collision-safe restore for files & folders, configurable retention auto-purge (default 30 days), and optional separate `TRASH_DIR` mount.
- **Resumable Chunked Uploads**: Drag-and-drop or pick files to upload in 4 MiB chunks with automatic retry, resume after interruption, progress card, and cancel.
- **Public File & Folder Share Links**: Create revocable read-only `/s/<token>` links with optional expiry and password protection—shared folders support inline browsing and on-the-fly streaming **Download as ZIP**.
- **Duplicate Finder & Storage Stats**: Mount-scoped exact SHA-256 duplicate finder (with *Select extras, keep oldest*) and Storage & Largest Files dashboard with live disk space.
- **SSD-Friendly LRU Thumbnail Cache**: Sharded JPEG cache in `/cache` with throttled LRU touch (at most once/24h per item), size & age pruning purely inside `/cache` (never wakes HDDs), and immediate invalidation on edit/delete.
- **Multi-User Auth & Hierarchical Permissions**: Built-in admin panel (**Users, Mounts & Permissions**) with PBKDF2-SHA256 passwords, view-only vs. edit accounts, lazy-loaded permission trees (granting a mount/folder grants its children; unpermitted folders are hidden completely; admins can self-hide folders too).

---

## Quick Start

### Option 1: Docker Compose (Single Volume)

```bash
git clone https://github.com/KayVlad/clutter.git
cd clutter
# Edit docker-compose.yml to point ./data to your folder and set AUTH_PASSWORD
docker compose up -d --build
```

Open `http://localhost:8080`.

### Option 2: Multi-Mount / Spindown-Safe Setup (Docker or Podman)

Mount each drive or mergerfs pool at its own path and list them in `MOUNTS` using `id:/container/path:Display Label[:ro]`:

```bash
podman build -t clutter .

podman run -d --name clutter \
  -p 8080:8080 \
  -v /mnt/ssd1:/mnt/ssd1 \
  -v /mnt/hdd-pool:/mnt/hdd-pool \
  -v /mnt/hdd1:/mnt/hdd1:ro \
  -v /mnt/ssd1/clutter-cache:/cache \
  -v /mnt/ssd1/clutter-config:/config \
  -e MOUNTS="ssd1:/mnt/ssd1:SSD1,hdd-pool:/mnt/hdd-pool:HDD Pool,hdd1:/mnt/hdd1:HDD1:ro" \
  -e AUTH_USERNAME=admin \
  -e AUTH_PASSWORD=changeme \
  clutter
```

> **Tip for spindown HDDs**: Keep `/cache`, `/config`, and `/trash` on an SSD so thumbnails, metadata, shortcuts, mount caches, and trash auto-purge never spin up sleeping disks.

---

## Environment Variables

| Variable | Default | Description |
| :--- | :--- | :--- |
| `PORT` | `8080` | HTTP listen port inside the container |
| `DATA_DIR` | `/data` | Single root directory (used when `MOUNTS` is empty) |
| `MOUNTS` | *(empty)* | Comma-separated multi-mount spec: `id:/path:Label[:ro]` |
| `CACHE_DIR` | `/cache` | Persistent LRU JPEG thumbnail & preview cache (mount on SSD) |
| `CACHE_MAX_MB` | `512` | Max cache size in MB before LRU pruning (`0` = unlimited) |
| `CACHE_MAX_AGE_DAYS` | `60` | Evict thumbnails not viewed for N days (`0` = unlimited) |
| `CONFIG_DIR` | `/config` | Stores `users.json`, `mounts.json`, `mount-tree-cache.json`, `shares.json`, `shortcuts.json` |
| `DELETE_MODE` | `trash` | `trash` (recoverable) or `permanent` |
| `TRASH_DIR` | `<DATA_DIR>/.trash` or `<CONFIG_DIR>/trash` | Optional separate mount point for Trash (e.g. `/trash`) |
| `TRASH_RETENTION_DAYS` | `30` | Auto-purge trashed items older than N days (`0` disables) |
| `READ_ONLY` | `false` | Set `true` to hide and block all mutations globally |
| `SHOW_HIDDEN` | `false` | Show dotfiles/dotfolders (`.trash` is always hidden) |
| `AUTH_USERNAME` | `admin` | Initial admin username |
| `AUTH_PASSWORD` | *(empty)* | Set to enable login; leave empty to disable auth on a private LAN/Tailscale |
| `AUTH_SECRET` | *(random)* | Fixed signing secret so sessions persist across container restarts |
| `AUTH_COOKIE_SECURE` | `false` | Set `true` when served over HTTPS |

---

## Keyboard Shortcuts (Viewer)

| Key | Action |
| :--- | :--- |
| `←` / `→` | Previous / next item |
| `E` | Toggle Edit Mode |
| `I` | Toggle File Info & Metadata drawer |
| `R` | Rename current file (in Edit Mode) |
| `[` / `]` | Rotate image 90° left / right on disk (in Edit Mode) |
| `M` | Move to folder (in Edit Mode) |
| `1` – `5` | Quick-move to pinned destination slot (in Edit Mode) |
| `Delete` / `Backspace` | Move to Trash (in Edit Mode) |
| `Ctrl+S` | Save inline text / Markdown edits |
| `Esc` | Close drawer / modal / viewer |

---

## Architecture & Development

- **Backend (`/backend`)**: Pure Go 1.23 standard library (zero external Go module dependencies), compiled statically with the frontend embedded via `//go:embed`.
- **Frontend (`/frontend`)**: Vite 6 + React 19 + TypeScript + Tailwind CSS v4 + Lucide icons.
- **Runtime tools**: Alpine 3.21 + `ffmpeg` (video/HEIC/RAW thumbs, transcode, `ffprobe`) + `poppler-utils` (PDF thumbnails).

```bash
# Run frontend dev server / production build
npm install --prefix frontend
npm run build --prefix frontend

# Run Go unit tests & full container build
docker build -t clutter .
```
