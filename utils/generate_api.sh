#!/bin/sh
# Generates the client from openapi/openapi.yaml, the server's api/openapi.yaml.
#
# Every generated file comes from that document, utils/fix-spec.py,
# utils/templates/ and utils/.openapi-generator/, so a regeneration reproduces
# the committed code exactly (CI checks this). Never edit generated files.
#
# Needs Docker, Python 3 with PyYAML and Go. GO names the go command, for a Go
# that is a wrapper script.
set -eu

IMAGE="openapitools/openapi-generator-cli:v7.14.0"
GOIMPORTS="golang.org/x/tools/cmd/goimports@v0.40.0"
GO="${GO:-go}"

cd "$(dirname "$0")/.."

# Delete what the last run generated, so that nothing stale stays.
if [ -f .openapi-generator/FILES ]; then
    while read -r file; do
        case "$file" in
            go.mod | go.sum) ;;
            *) rm -f "$file" ;;
        esac
    done <.openapi-generator/FILES
fi

mkdir -p .openapi-generator
cp utils/.openapi-generator/config.yaml .openapi-generator/config.yaml
cp utils/.openapi-generator-ignore .openapi-generator-ignore

python3 utils/fix-spec.py

docker run --rm --user "$(id -u):$(id -g)" -v "$PWD:/local" "$IMAGE" generate \
    --config /local/.openapi-generator/config.yaml \
    --input-spec /local/api/openapi.yaml \
    --output /local \
    --template-dir /local/utils/templates \
    --inline-schema-options RESOLVE_INLINE_ENUMS=true,SKIP_SCHEMA_REUSE=true \
    --http-user-agent go-cert-herder >/dev/null

$GO run "$GOIMPORTS" -w .
$GO mod tidy
$GO build ./...

python3 utils/check-generated.py
