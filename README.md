# MangaHub | TUI and backend integration

From the repository root, run `bash run.sh` with Go 1.25+, Bash and OpenSSL.
The first build needs Internet access. The script creates a private .env on first run.
Stop with Ctrl+C. If .env exists, supply JWT_SECRET (32+ bytes) and ADMIN_KEY.
The generated Go stubs are included. No external database or protoc installation is needed.

For separate terminals, after initial setup run `go run ./cmd/catalog` in one terminal.
In another, run `set -a`, `source .env`, `set +a`, then `go run ./cmd/backend`.
Export custom addresses to both processes. Default HTTP is 127.0.0.1:8080.
Catalog gRPC is local-only on 127.0.0.1:9092. Gin owns data/app.db.
Catalog owns data/catalog.db and imports 30 records only if empty.
Counts and publication statuses are demo values. One Piece starts at 100.

## Verification

Run `python3 smoke.py` with Python 3.9+ from the project root.
The script builds both binaries, uses temporary files and ports, verifies login,
ownership, catalog search, releases and progress, stops catalog to check 503,
then restarts both services to verify persistence. No Python packages required.

## HTTP contract for the TUI

Use JSON with Content-Type application/json. Errors contain an error string.
All paths below start with /api. Check GET /health for backend availability.

| Method and path | Body or result |
|---|---|
| POST /auth/register | {"username":"huy","password":"DemoPass123!"} returns 201. Password length 8–72 bytes. |
| POST /auth/login | Same input. Returns token and user with id and username. |
| GET /manga?q=piece | Returns {"items":[...]} via gRPC. Empty query lists all. |
| GET /manga/one-piece | Returns one manga with genres array and total_chapters. |
| GET /library | Returns items including manga_id, status, current_chapter, updated_at and version. |
| POST /library | {"manga_id":"one-piece"} returns a new library item. |
| PUT /library/one-piece/progress | {"current_chapter":12,"status":"reading"} accepts either field or both. Allowed statuses are plan-to-read, reading, completed. |
| POST /admin/manga/one-piece/release | {"chapter":101} requires X-Admin-Key from local .env. The new total must increase. |

Send Authorization: Bearer TOKEN on all library routes. Login tokens expire in 24 hours.
Use internal/auth.Service.Verify to obtain UserID and ID (session jti) for realtime clients.
Each login creates a distinct session. In cmd/backend/main.go attach progressSaved
to enqueue a TCP event for other sessions of this user and released to enqueue UDP
after a successful catalog update.Both progressSaved (TCP) and released (UDP) callbacks are wired in cmd/backend/main.go.
Member B can extend the TUI with TCP, UDP and WebSocket components. Keep .env private.

To regenerate stubs with protoc and both Go plugins on PATH, run
`protoc --go_out=. --go_opt=paths=source_relative --go-grpc_out=. --go-grpc_opt=paths=source_relative proto/catalog.proto`.

## Terminal client

With the two services running, open another terminal at the repository root and run
`go run ./cmd/tui`. Use Tab and Enter, or click a button. Register signs you in
automatically. Search for "piece", select One Piece, add it to My Library,
select the saved entry, change the chapter to 12 and save. Press Esc to return.
If HTTP_ADDR differs from the default, export it in the TUI terminal as well.
The TUI currently supports accounts, discovery and library editing.
TCP (progress sync), UDP (new chapter notifications), WebSocket (room-based chat), and Status/Help views are implemented.

## Realtime Features (TCP, UDP, WebSocket)

| Protocol | Default Port | Description |
| :--- | :--- | :--- |
| **WebSocket** | `:8080` (`/ws`) | Live chat with room isolation (`general`, `room-1`, `room-2`). |
| **TCP** | `:9090` | Real-time reading progress sync across devices (same account). |
| **UDP** | `:9091` | Best-effort new chapter notifications broadcast. |

### TUI Controls for Realtime
- **Chat (WS):** Choose a room (`general`, `room-1`, `room-2`). Press `Esc` anytime to switch rooms or go back.
- **My Library (TCP Sync):** Automatically refreshes when another device updates the same account's progress.
- **Notifications (UDP) & Status / Help:** View incoming UDP alerts, TCP sync logs, and live connection status.

## Multi-Device Demo (Same Wi-Fi)

1. **On the Server**, run `go run ./cmd/catalog` and `go run ./cmd/backend` (with `JWT_SECRET` >= 32 bytes):

    $env:JWT_SECRET="mangahub-super-secret-key-2026-123456"
    go run ./cmd/backend

    Star TUI client:

    go run ./cmd/tui

    Then allow inbound ports in PowerShell (Administrator):
   ```powershell
   New-NetFirewallRule -DisplayName "MangaHub HTTP/WS" -Direction Inbound -Protocol TCP -LocalPort 8080 -Action Allow
   New-NetFirewallRule -DisplayName "MangaHub TCP" -Direction Inbound -Protocol TCP -LocalPort 9090 -Action Allow
   New-NetFirewallRule -DisplayName "MangaHub UDP" -Direction Inbound -Protocol UDP -LocalPort 9091 -Action Allow

2. Find Server'IP4 address (ipconfig)

3. On the Client machine, set the 4 environment variables to the Server's IPv4 and run the TUI:
    $env:HTTP_ADDR="<SERVER_IP>:8080"
    $env:WS_ADDR="<SERVER_IP>:8080"
    $env:TCP_ADDR="<SERVER_IP>:9090"
    $env:UDP_ADDR="<SERVER_IP>:9091"
    go run ./cmd/tui
