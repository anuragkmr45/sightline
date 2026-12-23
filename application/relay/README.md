# Sightline relay

The Go relay connects site nodes, browser clients, inference adapters and the local event store. Start with [native setup](../../DOCKER_COMPOSE_GUIDE.md#native-development) or [the seeded dashboard](../../docs/demo-images.md#run-the-dashboard-demo). For message flow, see the [system guide](../../docs/architecture/system.md).

## Verify locally

From `application/relay` use Go 1.24, CGO and a C compiler. The tests below need no real camera.

```bash
export CGO_ENABLED=1
go test ./...
go test -v -run 'TestBridgeWriteFull|TestStoredWorkerIDs|TestSharedEventQueries|TestRelayShutdown' .
go test -v -timeout=90s ../../docs/verification/relay_flow_test.go
```

The replay tests a real worker connection and temporary SQLite writes using synthesized images and scripted detector output. To test actual RTSP playback, publish a [test pattern](../../DOCKER_COMPOSE_GUIDE.md#rtsp-demo), authorize a node, select its service in the dashboard and check the negotiated video track. Repeat with the codecs and audio used on site. The replay bypasses those steps.

## Protocol map

Default listeners are separate. [Browser routes](http_api.go) use port 8020. [Node and worker routes](ws_server.go) use port 9020. Keep internal operations private. The route list below is selective.

| Workflow | Interface | Check |
| --- | --- | --- |
| Discover settings | `GET /flags` | Public configuration flags |
| Start a browser session | `POST /auth/login`, `GET /auth/me` | [Authentication handlers](auth_http.go) |
| Subscribe to changes | `/client/connect` on the API listener | [JWT registration and delivery](client_events.go) |
| Publish a camera service | `/node/connect`, `POST /api/authorize` on the API for approval | [Node authorization](authorize_http.go) |
| Negotiate playback | `GET /nodes/{nodeId}/services`, `POST /nodes/{nodeId}/offer` | [SDP and media tracks](webrtc.go) |
| Analyze a frame | `/worker/connect`, `GET /worker/frames/{id}` | [Registration](cv/worker_registry.go) and [frame reads](cv/storage.go) |
| Attach evidence | `POST /cv/upload-snapshot` on either listener | [File persistence](cv/snapshot_manager.go) |
| Retrieve a saved alert | `GET /events`, `GET /storage/snapshots/{date}/{filename}` | [Filters](events_http.go) and [snapshot handler](http_api.go#L1469) |
| Investigate | `/timeline/identities`, `/timeline/journey` and `/timeline/cases` | [Review handlers](timeline_http.go) |
| Ask a question | `POST /query` | [Request types and routing](query_http.go) |
| Check delivery | `GET /system/workers` | [Write, snapshot and identity counters](system_api.go#L248) |

Browser requests generally use an Authorization bearer token. Worker protocols have different trust requirements. Consult [security and recovery](../../docs/architecture/security-and-reliability.md) before choosing which routes to expose.
