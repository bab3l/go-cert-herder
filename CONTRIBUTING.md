# Contributing

Most of this module is generated. Never edit a generated file: change one of the
inputs and regenerate.

| Input | What it is |
|---|---|
| `openapi/openapi.yaml` | the server's `api/openapi.yaml`, unchanged |
| `utils/fix-spec.py` | shapes the Go API; writes `api/openapi.yaml` |
| `utils/templates/` | the generator's templates that are changed, with `overrides.patch` |
| `utils/.openapi-generator/` | the generator's configuration |

The hand-written files are those listed in `utils/check-generated.py`, and the
tests.

```sh
pip install -r utils/requirements-dev.txt
./utils/generate_api.sh             # needs Docker and Go
python -m pytest utils
go test -race ./...
golangci-lint run ./...
```

For a new server version, copy its `api/openapi.yaml` to `openapi/` and
regenerate. `fix-spec.py` stops at a new inline object or enum until it has a
name in `HOIST`, so that type names stay the same from then on.

## Templates

The overrides are copies of the templates of the generator version in
`utils/generate_api.sh`, with small changes marked `go-cert-herder`:

- `model_simple`, `model_enum`: unknown enum values and missing required
  properties are accepted.
- `client`: debug output has no bodies and no credential headers; errors have
  the status, the code and the message.
- `api`: errors keep the status, also if their body cannot be read.

To update the generator, extract its templates with
`openapi-generator-cli author template -g go`, apply `overrides.patch` to them
and make the patch again with `diff -u`.

## Releasing

Move the changelog's entries under the new version and set `LibraryVersion` and
`packageVersion`. Then tag `vX.Y.Z` on `main`; the release workflow creates the
GitHub release.
