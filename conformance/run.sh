#!/usr/bin/env bash
# Runs the OpenID Foundation's conformance suite against this checkout's kipitid: Config OP (discovery). Needs
# Docker, git, Python 3 and the host's ports 8443-8444; localhost.emobix.co.uk is the suite's name for 127.0.0.1.
# Basic OP isn't run: it sends PKCE in one module only, and kipitid refuses an authorization request without it
# (docs/design.md, Gaps).
set -euo pipefail

cd "$(dirname "$0")"
here=$PWD
SUITE=release-v5.3.5 # the images' tag in docker-compose.yml too
work=$(mktemp -d)
trap 'status=$?; [ $status = 0 ] || docker compose logs --no-color kipitid tls; docker compose down -v; rm -rf "$work"' EXIT

docker compose up -d --build --wait
for _ in $(seq 100); do
  [ "$(curl -ks -o /dev/null -w '%{http_code}' https://localhost.emobix.co.uk:8443/api/runner/available)" = 200 ] && break
  sleep 3
done

git clone -q --depth 1 --branch "$SUITE" https://gitlab.com/openid/conformance-suite.git "$work/suite"
python3 -m venv "$work/venv"
"$work/venv/bin/pip" install -q -r "$work/suite/scripts/requirements.txt"
(cd "$work/suite" && CONFORMANCE_SERVER=https://localhost.emobix.co.uk:8443 CONFORMANCE_DEV_MODE=1 \
  "$work/venv/bin/python" scripts/run-test-plan.py --verbose oidcc-config-certification-test-plan "$here/config-op.json")
