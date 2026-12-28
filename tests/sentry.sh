# Sourced in an isolated subshell after loading the generated CLI.
set -eu
fixture="$(mktemp -d "${TMPDIR:-/tmp}/omcli-sentry-test.XXXXXX")"
stage=transport
trap 'rc=$?; if [ "$rc" -ne 0 ]; then printf "Sentry test failed in %s\n" "$stage" >&2; fi; rm -rf "$fixture"' EXIT
capture="$fixture/events"
HOME="$fixture"
export HOME
(
  omcli_sentry_curl() {
    [ "$omcli_timeout" = 2 ] && [ "$#" = 1 ] || return 1
    case "$1$omcli_endpoint" in *fixture_key*|*sentry_key*) return 1 ;; esac
    grep -F 'X-Sentry-Auth: Sentry sentry_version=7, sentry_key=fixture_key' >/dev/null || return 1
    printf '%s' "$test_http"
    return "$test_transport"
  }
  SENTRY_DSN='https://fixture_key@example.invalid/42'
  test_transport=0
  test_http=202
  omcli_main sentry test >/dev/null
  for test_http in 2xx 301 403 429 500; do
    if omcli_main sentry test >/dev/null 2>&1; then exit 1; fi
  done
  test_http=200
  test_transport=28
  if omcli_main sentry test >/dev/null 2>&1; then exit 1; fi
)
omcli_sentry_send() {
  printf '%s\n' "$1" >> "$capture"
  return "${mock_delivery:-0}"
}
omcli_run() { return "${mock_result:-23}"; }
omcli_external() { return 1; }
omcli_helper_is_executable() { return 0; }
omcli_sidecar_path() { printf '/mock/sidecar\n'; }
omcli_lockscreen_path() { printf '/mock/lockscreen\n'; }
omcli_lockscreen_is_locked() { return 1; }
omcli_lockscreen_auto() { omcli_fail "private-error: $fixture --password private-input"; }
omcli_update_latest_stable() { return 1; }
omcli_update_latest_beta() { return 1; }
omcli_has_ncdu() { return 0; }
omcli_ncdu_threads() { printf '1\n'; }
omcli_thread_writer_lock_pids() { printf 'invalid-pid\n'; }
export XDG_STATE_HOME="$fixture/state"
expect_exit() (
  expected_exit=$1
  shift
  result=0
  omcli_main "$@" >"$fixture/out" 2>"$fixture/err" || result=$?
  if [ "$result" != "$expected_exit" ]; then
    printf 'Unexpected %s exit code, expected %s, got %s\n' "$1" "$expected_exit" "$result" >&2
    return 1
  fi
  if [ "$stage" != delivery ] && [ -e "$capture" ]; then
    printf 'Unexpected event during %s (%s)\n' "$stage" "$1" >&2
    return 1
  fi
)

stage=unconfigured
expect_exit 1 lockscreen
cp "$fixture/err" "$fixture/original"
expect_exit 2 sentry test
omcli_main sentry status | grep -F 'status=no_dsn' >/dev/null
[ ! -e "$capture" ]
stage=private-file
OMCLI_SENTRY_DSN_FILE="$fixture/private file"
printf '%s\n' 'https://fixture_key@example.invalid/prefix/42' > "$OMCLI_SENTRY_DSN_FILE"
chmod 644 "$OMCLI_SENTRY_DSN_FILE"
expect_exit 2 sentry test
chmod 600 "$OMCLI_SENTRY_DSN_FILE"
ln -s "$OMCLI_SENTRY_DSN_FILE" "$fixture/link"
( OMCLI_SENTRY_DSN_FILE="$fixture/link"; omcli_main sentry status ) | grep -F 'unsafe_or_unreadable_file' >/dev/null
omcli_sentry_init || { printf 'Private file rejected (%s)\n' "$omcli_reason" >&2; exit 1; }
[ "$omcli_endpoint" = https://example.invalid/prefix/api/42/envelope/ ]
omcli_main sentry status > "$fixture/status"
grep -F 'status=ready source=file' "$fixture/status" >/dev/null
grep -F "environment=production release=omcli@$expected_version" "$fixture/status" >/dev/null
if grep -E 'private|example.invalid|fixture_key' "$fixture/status" >/dev/null; then exit 1; fi
stage=default-file
(
  config_dir="$HOME/.config/omcli"
  mkdir -p "$config_dir"
  chmod 700 "$config_dir"
  cp "$OMCLI_SENTRY_DSN_FILE" "$config_dir/sentry.dsn"
  chmod 400 "$config_dir/sentry.dsn"
  unset OMCLI_SENTRY_DSN_FILE
  env -i HOME="$fixture" PATH=/usr/bin:/bin OMCLI_USE_BUNDLED=1 ./bin/omcli sentry status > "$fixture/offline"
  grep -F 'status=ready source=default_file' "$fixture/offline" >/dev/null
  if grep -F -e "$fixture" -e fixture_key -e example.invalid "$fixture/offline" >/dev/null; then exit 1; fi
  ( unset HOME; omcli_main sentry status ) | grep -F 'status=no_dsn' >/dev/null
  ( HOME=relative; omcli_main sentry status ) | grep -F 'status=no_dsn' >/dev/null
  ( OMCLI_SENTRY_DISABLED=1; expect_exit 2 sentry test; expect_exit 1 lockscreen )
  ( OMCLI_SENTRY_DSN_FILE="$fixture/missing"; expect_exit 2 sentry test )
  ( SENTRY_DSN=invalid; expect_exit 2 sentry test )
  ( SENTRY_DSN='https://fixture_key@example.invalid/1'; OMCLI_SENTRY_DSN_FILE="$fixture/missing"
    omcli_main sentry status ) | grep -F 'status=ready source=environment' >/dev/null
  chmod 755 "$config_dir"
  expect_exit 2 sentry test
  chmod 700 "$config_dir"
  chmod 644 "$config_dir/sentry.dsn"
  expect_exit 2 sentry test
  chmod 600 "$config_dir/sentry.dsn"
  mv "$config_dir" "$fixture/original-dir"
  ln -s "$fixture/original-dir" "$config_dir"
  expect_exit 2 sentry test
  unlink "$config_dir"
  mv "$fixture/original-dir" "$config_dir"
  stage=delivery
  capture="$fixture/default-events"
  expect_exit 1 lockscreen
  ( mock_result=4; expect_exit 4 sidecar disconnect )
  [ "$(grep -c '\"sentry_test\":\"false\"' "$capture")" = 2 ]
  grep -F '"command":"sidecar.disconnect"' "$capture" >/dev/null
)
stage=invalid-dsn
for invalid in 'http://key@example.invalid/1' 'https://key:@example.invalid/1' \
  'https://key@example.invalid/1?param' 'https://key@example.invalid/abc' 'https://key@/4'; do
  ( SENTRY_DSN="$invalid"; expect_exit 2 sentry test )
done
stage=disabled
( OMCLI_SENTRY_DISABLED=1; expect_exit 2 sentry test; expect_exit 1 lockscreen )
stage=invalid-timeout
( OMCLI_SENTRY_TIMEOUT_SECONDS=0; expect_exit 2 sentry test )
stage=zero-rate
(
  OMCLI_SENTRY_SAMPLE_RATE=0
  expect_exit 1 lockscreen
  omcli_main sentry status | grep -F 'status=sampled_out' >/dev/null
)
stage=invalid-rate
( OMCLI_SENTRY_SAMPLE_RATE=1.1; expect_exit 1 lockscreen )
stage=invalid-environment
( SENTRY_ENVIRONMENT=private-input; expect_exit 1 lockscreen )
stage=invalid-release
( SENTRY_RELEASE=private-input; expect_exit 1 lockscreen )
stage=expected-errors
expect_exit 1 unknown-private-input
expect_exit 1 lockscreen status
expect_exit 2 lockscreen --method invalid
expect_exit 1 ncdu dump "$fixture/missing"
expect_exit 1 update --check
expect_exit 0 sidecar help
( mock_result=0; expect_exit 0 sidecar connect )
( mock_result=3; expect_exit 3 sidecar connect )
( mock_result=130; expect_exit 130 sidecar disconnect )
[ ! -e "$capture" ]

stage=delivery
( mock_delivery=1; expect_exit 1 lockscreen )
cmp "$fixture/original" "$fixture/err"
[ ! -s "$fixture/out" ]
( mock_delivery=1; expect_exit 1 sentry test )
( SENTRY_ENVIRONMENT=production; OMCLI_SENTRY_SAMPLE_RATE=0; expect_exit 0 sentry test )
grep -E "^event_id=[0-9a-f]{32} environment=sentry-smoke release=omcli@$expected_version sentry_test=true$" \
  "$fixture/out" >/dev/null
( mock_result=4; expect_exit 4 sidecar connect 'private-input' )
expect_exit 23 ncdu dump "$fixture"
expect_exit 1 codex recover
expect_exit 1 update
( SENTRY_ENVIRONMENT=staging; expect_exit 1 update --beta )

stage=envelopes
python3 - "$capture" "$expected_version" <<'PY'
import json, pathlib, re, sys
lines = pathlib.Path(sys.argv[1]).read_bytes().splitlines()
operations = ['lockscreen.lock', 'sentry.test', 'sentry.test', 'sidecar.connect',
              'ncdu.dump', 'codex.recover', 'update.install', 'update.beta']
assert len(lines) == 3 * len(operations)
ids = set()
for i, command in enumerate(operations):
    header, item, payload = lines[3*i:3*i+3]
    h, e = json.loads(header), json.loads(payload)
    assert json.loads(item) == {'type': 'event', 'length': len(payload)}
    assert h.keys() == {'event_id', 'sent_at'} and h['sent_at'].endswith('Z')
    assert h['event_id'] == e['event_id'] and re.fullmatch('[a-f0-9]{32}', h['event_id'])
    ids.add(h['event_id'])
    assert e['tags']['command'] == command
    assert e['tags']['omcli_version'] == sys.argv[2] and e['release'] == 'omcli@' + sys.argv[2]
    assert e['environment'] == ('sentry-smoke' if command == 'sentry.test' else
                                'staging' if command == 'update.beta' else 'production')
    assert e['tags']['sentry_test'] == str(command == 'sentry.test').lower()
    assert e['contexts']['operation']['duration_seconds'] >= 0 and e['timestamp'] > 0
    assert e['exception']['values'][0]['type'] == 'omcli.Error'
    assert e['exception']['values'][0]['mechanism']['handled'] == (command not in ('sidecar.connect', 'ncdu.dump'))
    assert e['fingerprint'][1] == command
    assert not any(word in payload for word in (b'private', b'fixture_key', b'example.invalid',
                                                b'invalid-pid', b'password', b'/', b'dsn'))
assert len(ids) == len(operations)
PY
