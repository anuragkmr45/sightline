# Releasing the Sightline node CLI

The node and relay have separate Go modules under `application/`. The relay uses the local node module through a `replace` directive in `application/relay/go.mod`.

## Test and install from this checkout

From the repository root, run

```bash
(cd application/node && go test ./... && go install ./cmd/sightline)
(cd application/relay && go test ./...)
sightline --help
```

## Tag a node release

Prefix the Go module version with its directory. For example, to publish version 1.0.7 of the node, run

```bash
git tag -a application/node/v1.0.7 -m "Sightline node v1.0.7"
git show application/node/v1.0.7
git push origin application/node/v1.0.7
```

## Install a tagged checkout

The modules use the local `sightline.local/application` namespace. From a checkout of the desired tag, install the node and verify its build information.

```bash
(cd application/node && go install ./cmd/sightline)
go version -m "$(command -v sightline)"
```
