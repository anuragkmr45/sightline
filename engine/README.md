# Sightline inference engine

The [Sightline](../README.md) engine routes camera frames to Python workers for object detection and vision-language tasks. Bun runs the WebSocket server and the relay adapter. For the simplest setup run the engine, adapter and workers on the same host. Remote workers require accessible frame and snapshot paths. See the [integration requirements](../DOCKER_COMPOSE_GUIDE.md#container-integration).

## Install

Install [Bun](https://bun.sh), Python 3.12 and [uv](https://github.com/astral-sh/uv). Check accelerator support for the selected worker. Measure throughput on your target hardware before choosing an input rate.

From the repository root, install the server dependencies and start the engine.

```bash
cd engine
bun install
bun run start
```

The engine serves its version at `http://localhost:5000/version` and accepts WebSocket connections at `ws://localhost:5000/ws`.

## Start a worker

Configure the same `WORKER_SECRET` for the engine and its workers. Use [the environment template](.env.example) to prepare `engine/.env` before starting either process.

For example, start a vision-language worker in another terminal from the repository root.

```bash
cd engine/py
uv sync
WORKER_TYPE=vlm uv run --env-file ../.env python -m worker_vlm
```

## Connect to the Sightline relay

Run the adapter from `engine/` with the relay running. For a local relay and engine, run the following command.

```bash
ENGINE_WS_URL=ws://127.0.0.1:5000/ws WORKER_ID=sightline/vlm bun run adapter
```

The worker ID must match the agent in the dashboard. The adapter defaults to `ws://localhost:9020/worker/connect` and `http://localhost:9020`. Set `RELAY_WS_URL` and `RELAY_HTTP_BASE` to use another relay.

See the [worker protocol](ORB_WORKER_PROTOCOL.md) for frame storage paths and message formats.
