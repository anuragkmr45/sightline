# Sightline

Sightline is a self-hosted camera monitoring platform. Connect RTSP feeds, review detection alerts alongside their snapshots, and follow incidents across cameras. The platform combines a Go relay API, a Solid/Vite dashboard, a Bun engine and optional Python workers for vision and language tasks.

![Sightline event timeline with two simulated warehouse camera events](application/app/public/marketing/product/investigate-events.webp)

The [PDF walkthrough](deliverables/rendered/Sightline_Client_Demo_Pitch_Deck.pdf) and [PowerPoint slides](deliverables/Sightline_Client_Demo_Pitch_Deck.pptx) use sample events and [AI-generated camera scenes](docs/demo-images.md).

## Engineering overview

The [one-page brief](deliverables/Sightline_Engineering_Brief.pdf) summarizes the backend design and a repeatable worker-disconnect experiment. The [technical case study](docs/Sightline_Engineering_Case_Study.md) follows a frame from RTSP ingestion to incident retrieval and explains sampling, storage and deployment trade-offs. A [printable PDF](deliverables/Sightline_Engineering_Case_Study.pdf) and the [experiment source](docs/verification/relay_flow_test.go) are included.

## Credits and licenses

Sightline builds on a camera platform credited to Hexmon Technology. Changes made on 23 December 2026 include the new branding, configurable site and contact settings, support for saved worker assignments, local RTSP demos and portable test fixtures.

The [application](application/LICENSE) and [engine](engine/LICENSE) carry the GNU AGPL v3. The bundled [Transformers library](engine/py/transformers/LICENSE) carries its own license. See [credits and licenses](application/app/public/notices.html). Set `VITE_SOURCE_URL` to the corresponding source for your deployed version before allowing remote access.

## Quick Start

Prerequisites:

- Git
- Docker Engine with Docker Compose v2
- NVIDIA GPU + CUDA runtime for real-time CV/LLM workers. The core profile can start without GPU workers.

For local development without Docker, install Go, Bun, Python 3.12, and `uv`.

Run the core platform:

```bash
git clone <your-repo-url> Sightline
cd Sightline
cp .env.example .env
docker compose --profile core up -d --build
```

Open:

- Dashboard: http://localhost:5173
- Relay API: http://localhost:8020
- Engine: http://localhost:5000/version

Start optional workers:

```bash
# Core platform + CV workers
docker compose --profile core --profile cv up -d --build

# Core platform + CV workers + Ask-AI worker
docker compose --profile core --profile cv --profile llm up -d --build
```

Stop everything:

```bash
docker compose down
```

## Configuration

Docker Compose reads `.env` from the repository root. Start from `.env.example` and replace at least `JWT_SECRET` and `WORKER_SECRET` for anything beyond a local throwaway run.

Useful profiles:

- `core`: relay API, dashboard, and engine distributor
- `cv`: Python CV workers and relay adapters
- `llm`: local Ask-AI worker
- `gpu`: tag for GPU-heavy workers

Persistent relay state is stored in the Docker volume `relay_data`, not in the Git checkout.

### Upgrading an existing installation

The standalone `sightline` command reads `~/.sightline/config.hujson`. To retain an existing node ID and camera settings, copy your existing configuration there before the first run. Relay-managed nodes keep their configuration under `APP_DIR/nodes`.

For existing deployments, set `APP_DIR` to the existing relay data location and reuse the same Compose project name with `docker compose -p` to retain the original volume. Update launcher environment variables to the `SIGHTLINE_` prefix.

The engine now stores frames in `sightline-engine` under `APPDATA`, or under `~/Library/Preferences` on macOS and `~/.local/share` on Linux when `APPDATA` is unset. Existing files stay in place. The relay recognizes saved built-in and custom detection assignments from the previous release. Update the adapters at the same time so they register under the new IDs, such as `sightline/vlm`.

## Local Development

Relay:

```bash
cd application/relay
go test ./...
go run ./cmd/relay
```

Dashboard:

```bash
cd application/app
bun install
bun run dev
```

Engine:

```bash
cd engine
bun install
bun run start
```

Python workers:

```bash
cd engine/py
uv sync
uv run python -m worker_object_detection
```

The Python project uses the local `engine/py/transformers` source tree as an editable dependency for SAM3 support, so keep that directory in the repository. Virtual environments, downloaded model weights, logs, databases, and local `.env` files are ignored.

The first CV/LLM run may download several GB of model dependencies.

## RTSP demo

With MediaMTX and FFmpeg installed, run `bash application/demo.sh` to publish four local test patterns on port 8554. For example, open `rtsp://127.0.0.1:8554/car_factory`.

To loop your own footage, set `SIGHTLINE_DEMO_BASE` to a directory or URL containing `car_factory.mp4`, `mask_machine.mp4`, `mask_production_line.mp4`, and `steel_work_production.mp4`.

## More Documentation

- [Docker Compose guide](DOCKER_COMPOSE_GUIDE.md)
- [Architecture](SIGHTLINE_ARCHITECTURE.md)
- [Relay README](application/relay/README.md)
- [Engine README](engine/README.md)
