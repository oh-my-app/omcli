#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
make build-cli >/dev/null
exec env OMCLI_USE_BUNDLED=1 ./bin/omcli sentry test
