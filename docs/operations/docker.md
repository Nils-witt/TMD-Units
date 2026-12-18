# Docker

Released images are at `ghcr.io/nils-witt/tmd-units`. `make docker` builds one locally. The image is distroless (no shell), runs as `nonroot` and listens on 8080. Its `HEALTHCHECK` runs `units healthcheck`, which probes `GET /health`.

Mount a volume for the sync identity and point `KEYS_DIR` at it (e.g. `/data/keys`): a new identity has to be registered again on every sync remote ([Sync between instances](../runtime/sync.md)).

The probes need no token: `GET /health` (liveness), `GET /ready` (the database answers; `503` while shutting down) and `GET /api/status` (build info and the instance). The TMD root repository's `compose.yaml` runs the server with the rest of the stack; in front of it goes a [reverse proxy](../external/reverse-proxy.md).
