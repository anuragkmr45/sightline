# Running Sightline

[Overview](README.md) · [Dashboard demo](docs/demo-images.md#run-the-dashboard-demo) · [Relay API](application/relay/README.md) · [Recovery](docs/architecture/security-and-reliability.md#backup-and-restore)

Choose the smallest environment that answers your question.

| Goal | Run | Verification |
| --- | --- | --- |
| See an incident and its timeline | [Disposable dashboard](docs/demo-images.md#run-the-dashboard-demo) | Sign-in, four UI views and image loading checked in Chrome |
| Check worker routing and storage | [Relay replay](README.md#try-it-locally) | Ten runs on a temporary SQLite database |
| Develop a component | [Native development](#native-development) | Native binaries and UI built, selected [suites passed](docs/benchmarks/README.md#test-matrix) |
| Integrate cameras and models | [Docker Compose](#container-integration) | Definitions parsed. Several runtime prerequisites remain open |

Start in a clean checkout. Use a dedicated, isolated development host. The normal relay binds on all interfaces, and the Compose file publishes host ports. Restrict network access **before** starting either. For a desktop evaluation the disposable demo binds only to loopback.

```bash
git clone https://github.com/anuragkmr45/sightline.git
cd sightline
```

## Native development

Install Go 1.24, a C compiler, Bun and FFmpeg. Python workers also need Python 3.12, uv and dependencies for the selected model. First use may download several GB. Check access to model weights, terms, driver support and available disk and accelerator memory before loading models. Keep the editable [Transformers tree](engine/py/transformers/) for SAM3 support.

**Relay.** The [entry point](application/relay/cmd/relay/main.go) reads the environment and the current directory's `.env`. Use the [relay template](application/relay/.env.example) for a persistent local setup. For an isolated relay process the following Bash example assumes no existing local overrides. It uses temporary state, fresh secrets and no process supervisor. Remove that temporary state after stopping if you no longer need it.

```bash
(
  set -e
  cd application/relay
  export CGO_ENABLED=1
  APP_DIR="$(mktemp -d)"
  JWT_SECRET="$(openssl rand -hex 32)"
  WORKER_SECRET="$(openssl rand -hex 32)"
  export APP_DIR JWT_SECRET WORKER_SECRET
  export FRAME_INTERVAL_SECONDS=0.2 CV_FRAME_BATCH_SIZE=10
  export RELAY_PORT=9020 API_PORT=8020 DASHBOARD_URL=http://localhost:3000
  export SIGNUP_ENABLED=false DEV_IMPERSONATE='' SIGHTLINE_ROOT=''
  export PROCESS_CLEANUP_STALE_WORKERS_ON_START=false
  go test ./...
  go run ./cmd/relay
)
```

Use an absolute `APP_DIR` for a persistent installation and supply stable private secrets from your environment. The example requires OpenSSL. It starts with closed registration and does not provision a usable operator. The internal development user has a generated password. For a genuine first user on an **isolated** native installation, enable `SIGNUP_ENABLED=true` only during registration, then restart with it disabled using the same data path and secrets. Keep development impersonation off. See [first-run work](docs/architecture/roadmap.md).

**Dashboard.** In a second terminal run the [Vite server](application/app/vite.config.ts) at `http://localhost:3000`. Match the relay’s `DASHBOARD_URL` to that origin when using the relay template. Compose publishes the built dashboard at port 5173. Use the relay URL as seen by the browser. If serving the built UI from the relay instead, set `FRONTEND_DIST_DIR` to the absolute `application/app/dist` path and build for the matching origin. `VITE_` settings are public build inputs. Rebuild after changing the API, host, contact or corresponding source URL.

```bash
cd application/app
bun install
VITE_RELAY_API_URL=http://localhost:8020 bun run dev
```

The [dashboard guide](application/app/README.md) also covers the static Cloudflare Workers build and site settings. That deployment still needs an accessible relay.

**Node.** The standalone node stores configuration in `~/.sightline/config.hujson` by default. Prepare your own copy of the [example structure](application/node/cmd/sightline/default_config.hujson) outside Git, replace the example service with an authorized local camera and point `relay_address` at `ws://localhost:9020/node/connect` in a private lab. Follow the authorization prompt. Protect the saved token. A managed node additionally needs the relay to have a configured `SIGHTLINE_ROOT` and a suitable local Go launch environment. See [process management](application/relay/process_manager.go).

```bash
cd application/node
go run ./cmd/sightline -config "$HOME/.sightline/config.hujson"
```

**Engine and workers.** Follow the [engine guide](engine/README.md). For a connected installation configure the same stable `WORKER_SECRET` in the relay's environment, `engine/.env` and the Python processes. Use the proper engine WebSocket URL and put the engine, Python worker and adapter on a host with accessible resource and snapshot paths. Start each group below in its own terminal from the root. This example selects the person detector. Create the matching assignment in the workspace.

```bash
(cd engine && bun install && bun run start)
(cd engine/py && uv sync && uv run --env-file ../.env python -m worker_object_detection)
(cd engine && WORKER_ID=sightline/person_detection bun run adapter)
```

### RTSP demo

With MediaMTX and FFmpeg available on the path, run `bash application/demo.sh`. This [script](application/demo.sh) publishes four local test patterns on port 8554. Check `rtsp://127.0.0.1:8554/car_factory` with an RTSP viewer on the same host. This validates a media source independently of detection. A container's loopback points to the container itself.

To loop authorized footage, set `SIGHTLINE_DEMO_BASE` to a directory or URL containing `car_factory.mp4`, `mask_machine.mp4`, `mask_production_line.mp4` and `steel_work_production.mp4`. Do not add recordings to the repository.

## Container integration

The [base file](docker-compose.yml) defines a service topology. Treat the following startup commands as integration instructions. The following items must be addressed before relying on an end-to-end run.

1. The [relay image](application/relay/Dockerfile) builds for Linux amd64 with CGO disabled despite the SQLite driver dependency. The runtime also lacks FFmpeg. Verify database open, transcoding and JPEG extraction in the actual image.
2. Closed registration, a missing first-user setup and native launch dependencies complicate camera onboarding. Running `core` supplies no camera node.
3. The base definition passes `WORKER_SECRET` to workers but omits it on the engine service. The [engine checks registration](engine/src/handle_ws_message.ts). Separate filesystems also break local frame paths and worker-produced snapshot paths. Require a real model result and a browser-readable image to validate this boundary.
4. The `gpu` profile groups services. The profile name alone does not reserve a GPU. Check the host runtime and [Docker device reservations](https://docs.docker.com/compose/how-tos/gpu-support/).

### Prepare and inspect

Install Docker with Compose and BuildKit support for additional build contexts. Work from the repository root. Copy the [root template](.env.example) only for a new installation. Replace `JWT_SECRET` and `WORKER_SECRET` with distinct private values. Keep `.env` outside version control. Review `DASHBOARD_URL`, `VITE_RELAY_API_URL`, `VITE_SOURCE_URL`, sampling and storage. The [resilient override](docker-compose.resilient.yml) adjusts restart behavior. Validate merged definitions before using it.

```bash
test -f .env || cp .env.example .env
docker compose --profile core --profile cv --profile llm config --quiet
docker compose -f docker-compose.yml -f docker-compose.resilient.yml \
  --profile core --profile cv --profile llm config --quiet
```

Use `--env-file .env.example` before the profile options for a disposable parse check. Never start a deployment using the example credentials. The root template and relay development template select different defaults. See the [sampling and capacity calculation](docs/benchmarks/README.md#settings-constraints-and-estimates).

### Profiles and endpoints

| Profile | Services |
| --- | --- |
| `core` | Go relay, dashboard, Bun dispatcher |
| `cv` | PPE, person, vision-language and face workers plus relay adapters |
| `llm` | Embedding, reranking and query services. The template selects `google/gemma-3-1b-it` for queries |
| `gpu` | Alternative grouping of selected compute-intensive services |

Choose one startup combination. Stop with the same project name and active profiles.

```bash
docker compose --profile core up -d --build
docker compose --profile core --profile cv up -d --build
docker compose --profile core --profile cv --profile llm up -d --build
docker compose --profile core --profile cv --profile llm ps
docker compose --profile core --profile cv --profile llm down
```

| Address on a local host | Check |
| --- | --- |
| `http://localhost:5173` | Dashboard page |
| `http://localhost:8020/flags` | Relay API configuration flags |
| `ws://localhost:9020/worker/connect` | Private relay worker protocol |
| `http://localhost:5000/version` and `ws://localhost:5000/ws` | Engine health and job protocol |
| `http://localhost:5003/health` | Optional language worker |

The relay uses `LLM_WORKER_URL`, normally `http://llm-worker:5003` in Compose. [Query handling](application/relay/query_http.go) can answer structured requests without the model. A model-dependent request may report `409 llm_worker_not_running`. Check the selected path and returned sources.

### Scaling and smoke tests

These examples change replica counts. Verify registration, memory use, worker affinity and path sharing first. For stateful tracking, compare identity fragmentation before and after adding replicas.

```bash
docker compose --profile core --profile cv up -d \
  --scale worker-ppe=2 --scale worker-objdet=2 --scale adapter-ppe=2 --scale adapter-objdet=2
docker compose --profile core --profile cv up -d \
  --scale worker-vlm=1 --scale worker-face=1 --scale adapter-vlm=1 --scale adapter-face=1
```

Use Bash 4+, curl and jq. Run authenticated load tests **only on an isolated test workspace**. They can write synthetic identities and review records. Supply `RELAY_TOKEN` through a secure environment, avoid shell history and clear it after use.

```bash
bash scripts/e2e_smoke.sh
# After exporting a short-lived test RELAY_TOKEN
RELAY_BASE=http://127.0.0.1:8020 bash scripts/e2e_smoke.sh
RELAY_BASE=http://127.0.0.1:8020 bash scripts/e2e_multicamera_load.sh
```

Tune `SMOKE_LOAD_SECONDS=60`, `SMOKE_IDENTITY_TRACKS=16` or `SMOKE_MEDIA_IDS=cam-a,cam-b,cam-c`. The [soak check](scripts/soak_metrics_check.sh) and [identity fragmentation check](scripts/reid_fragmentation_check.sh) provide additional probes. Inspect individual events, images and counters after every test.

## Upgrading and restoring

- Preserve the standalone node configuration, including its ID, before first launch. Relay-managed configurations live under `APP_DIR/nodes`.
- Reuse the existing `APP_DIR` or Compose project name (`docker compose -p`) and verify the actual `relay_data` mount. It contains `database/relay.db`, snapshot files, uploaded models and other storage artifacts. Avoid removing volumes during an upgrade.
- Update launcher variables to the `SIGHTLINE_` prefix. The engine stores resources under `sightline-engine` in `APPDATA`, falling back to `~/Library/Preferences` on macOS or `~/.local/share` on Linux. Existing files stay in place.
- The relay recognizes historical worker assignments. Upgrade adapters together so they register current IDs such as `sightline/vlm`. Verify each saved camera assignment after restart.
- Back up and restore into a separate location first. See the [backup and rollback checklist](docs/architecture/security-and-reliability.md#backup-and-restore). The [air-gap notes](deploy/AIRGAP_DEPLOYMENT.md) and [Kubernetes templates](deploy/k8s-placeholder/) are planning resources. Validate their assumptions against the current image and network requirements.
