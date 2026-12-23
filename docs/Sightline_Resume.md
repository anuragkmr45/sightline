# Sightline | Backend and computer vision engineering

## Résumé entry

**Sightline — Self-hosted camera monitoring and incident review**

Go, TypeScript, Bun, Python, FastAPI, SQLite, FFmpeg, WebRTC, WebSockets, Docker Compose

- Developed backend services for an existing camera platform, connecting RTSP sources through a Go relay to WebRTC viewing and Python inference workers.
- Implemented frame routing and inference scheduling with worker pools, per-camera throttling and bounded queues. Separated live detection overlays from stored safety alerts.
- Built incident retrieval APIs that connect camera events, snapshots and person timelines, with deterministic answers for event queries and retrieval-assisted answers for document questions.
- Verified relay behavior across 10 repeat runs with two simulated worker clients. Each run checked 40 JPEG downloads, routed eight new batches after a disconnect and retained all eight flagged events in SQLite.

## Short version

Worked on Sightline’s backend from camera ingestion through incident review. Connected Go streaming services, TypeScript job scheduling and Python vision workers. A reproducible four-camera simulation verified routing after a worker disconnect and selective alert storage across ten runs.

## Interview introduction

“My scope ran from the camera node to the server API, including model integration, data storage and deployment. Other contributors handled the frontend and its API integration. One challenge was deciding which frames could be skipped when inference fell behind. I can show how the relay selects workers, what it saves, and a test that disconnects one of two simulated clients while checking the stored event IDs.”

## Supporting material

- [One-page engineering brief](../deliverables/Sightline_Engineering_Brief.pdf)
- [Technical case study](../deliverables/Sightline_Engineering_Case_Study.pdf)
- [Relay experiment](verification/relay_flow_test.go)
