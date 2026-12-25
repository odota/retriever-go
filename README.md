# odota/retriever-go

Go implementation of the OpenDota Steam Game Coordinator (GC) retriever service, drop-in compatible with the TypeScript retriever in [odota/core](https://github.com/odota/core).

## Features

- Direct Steam WebSocket CM + `IAuthenticationService` + Dota 2 GC client (only external dependency: `github.com/gorilla/websocket`)
- Embedded `proto/retriever.json` descriptor with wire-compatible dynamic protobuf encoder/decoder and JSON output parity (snake_case fields, 64-bit ints as strings, enum names, base64 bytes)
- Identical HTTP endpoints, headers, gzip compression, rate limiting, service registry heartbeats, and self-destruct lifecycle
- Static single-binary build (`CGO_ENABLED=0`) and minimal `FROM scratch` Docker image (~10 MB)

## Endpoints

- `GET /` — status JSON (`matchRequests`, `matchSuccesses`, `uptime`, `osUptime`, `hostname`, `numReadyAccounts`, `failedLogin`)
- `GET /healthz` — returns `ok`
- `GET /match/:matchId?key=...` — gzip-compressed `CMsgGCMatchDetailsResponse` JSON
- `GET /profile/:accountId?key=...` — `CMsgDOTAProfileCard` JSON
- `GET /aliases/:steamId64[,...]?key=...` — gzip-compressed Steam persona name history JSON

## Configuration

Supports environment variables, optional `.env` file, and GCE project metadata (`PROVIDER=gce`):

| Variable | Default | Description |
| --- | --- | --- |
| `PORT` / `RETRIEVER_PORT` | `5100` | HTTP listen port |
| `RETRIEVER_SECRET` | `""` | Shared secret (`?key=`) |
| `RETRIEVER_NUM_ACCOUNTS` | `10` | Accounts requested from registry |
| `SERVICE_REGISTRY_HOST` | `""` | Registry host for `/retrieverData` and `/register/retriever/:ip` |
| `STEAM_USER` / `STEAM_PASS` | `""` | Comma-separated Steam credentials (when `SERVICE_REGISTRY_HOST` is unset) |
| `NODE_ENV` | `development` | Enables automatic self-destruct when not `development` |
| `PROVIDER` | `""` | Set to `gce` to fetch `.env` from GCE metadata |

## Build & Run

```bash
go build -o retriever .
./retriever
```

### Static Linux Binary

```bash
CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o retriever .
```

### Docker

```bash
docker build -t odota/retriever-go .
docker run --rm -p 5100:5100 -e STEAM_USER=... -e STEAM_PASS=... odota/retriever-go
```
