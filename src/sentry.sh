# Check for opt-in without reading credentials on the success path.
omcli_sentry_configured() {
  [ "${OMCLI_SENTRY_DISABLED:-0}" != 1 ] || return 1
  [ -z "${SENTRY_DSN:+set}${OMCLI_SENTRY_DSN_FILE:+set}" ] || return 0
  case "${HOME:-}" in
    /*) [ -f "$HOME/.config/omcli/sentry.dsn" ] || [ -L "$HOME/.config/omcli/sentry.dsn" ] ;;
    *) return 1 ;;
  esac
}

# The automatically discovered directory must be private. Never source shell code.
omcli_sentry_default_file() {
  omcli_config_dir="$HOME/.config/omcli"
  [ ! -L "$HOME/.config" ] && [ ! -L "$omcli_config_dir" ] && [ -d "$omcli_config_dir" ] || return 1
  omcli_dir_info="$(/usr/bin/stat -c '%u:%a' "$omcli_config_dir" 2>/dev/null ||
    /usr/bin/stat -f '%u:%Lp' "$omcli_config_dir")" || return 1
  [ "$omcli_dir_info" = "$(/usr/bin/id -u):700" ] || return 1
  omcli_sentry_file "$omcli_config_dir/sentry.dsn"
}

omcli_sentry_file() {
  case "$1" in /*) ;; *) return 1 ;; esac
  [ -f "$1" ] && [ ! -L "$1" ] && [ -r "$1" ] || return 1
  omcli_file_info="$(/usr/bin/stat -c '%u:%a:%s' "$1" 2>/dev/null ||
    /usr/bin/stat -f '%u:%Lp:%z' "$1")" || return 1
  case "${omcli_file_info%:*}" in
    "$(/usr/bin/id -u)":600|"$(/usr/bin/id -u)":400) ;;
    *) return 1 ;;
  esac
  [ "${omcli_file_info##*:}" -le 2048 ] || return 1
  /bin/cat "$1"
}

omcli_sentry_init() {
  omcli_source=none
  omcli_reason=disabled
  omcli_environment="${SENTRY_ENVIRONMENT:-production}"
  omcli_release="${SENTRY_RELEASE:-omcli@$OMCLI_VERSION}"
  omcli_rate="${OMCLI_SENTRY_SAMPLE_RATE:-1.0}"
  omcli_timeout="${OMCLI_SENTRY_TIMEOUT_SECONDS:-2}"
  [ "${OMCLI_SENTRY_DISABLED:-0}" != 1 ] || return 1
  if [ -n "${SENTRY_DSN:-}" ]; then
    omcli_source=environment
    omcli_dsn=$SENTRY_DSN
  elif [ -n "${OMCLI_SENTRY_DSN_FILE:-}" ]; then
    omcli_source='file'
    omcli_reason=unsafe_or_unreadable_file
    omcli_dsn="$(omcli_sentry_file "$OMCLI_SENTRY_DSN_FILE" 2>/dev/null)" || return 1
  elif omcli_sentry_configured; then
    omcli_source=default_file
    omcli_reason=unsafe_or_unreadable_file
    omcli_dsn="$(omcli_sentry_default_file 2>/dev/null)" || return 1
  else
    omcli_reason=no_dsn
    return 1
  fi
  omcli_reason=invalid_dsn
  case "$omcli_dsn" in https://*@*/*) ;; *) return 1 ;; esac
  omcli_key="${omcli_dsn%%@*}"
  omcli_key="${omcli_key#https://}"
  omcli_host_path="${omcli_dsn#*@}"
  omcli_host="${omcli_host_path%%/*}"
  omcli_project="${omcli_host_path##*/}"
  case "$omcli_key" in ''|*[!a-zA-Z0-9_-]*) return 1 ;; esac
  case "$omcli_project" in ''|*[!0-9]*) return 1 ;; esac
  case "$omcli_host_path" in *[!a-zA-Z0-9.:/_-]*|*..*|*//*) return 1 ;; esac
  case "$omcli_host" in ''|:*|*:*:*|.*|-*|*_) return 1 ;; esac
  case "$omcli_host" in
    *:*) case "${omcli_host##*:}" in ''|*[!0-9]*) return 1 ;; esac ;;
  esac
  omcli_endpoint="https://${omcli_host_path%/*}/api/$omcli_project/envelope/"
  omcli_reason=invalid_configuration
  case "$omcli_environment" in production|staging|development|test|sentry-smoke) ;; *) return 1 ;; esac
  case "$omcli_release" in omcli@*) ;; *) return 1 ;; esac
  case "${omcli_release#omcli@}" in ''|*[!0-9.]*) return 1 ;; esac
  omcli_version_is_valid "${omcli_release#omcli@}" || return 1
  case "$omcli_timeout" in [1-5]) ;; *) return 1 ;; esac
  case "$omcli_rate" in ''|*[!0-9.]*) return 1 ;; esac
  /usr/bin/awk -v r="$omcli_rate" 'BEGIN {exit !(r ~ /^(0(\.[0-9]+)?|1(\.0+)?)$/)}' || return 1
  omcli_reason=missing_curl
  [ -x /usr/bin/curl ] || return 1
  omcli_reason=ready
  case "$omcli_rate" in *[1-9]*) ;; *) omcli_reason=sampled_out ;; esac
}

omcli_sentry_curl() {
  /usr/bin/curl -q --config - --silent --max-time "$omcli_timeout" \
    --output /dev/null --write-out '%{http_code}' \
    -H 'Content-Type: application/x-sentry-envelope' --data-binary "$1" "$omcli_endpoint"
}

omcli_sentry_send() {
  # Keep the key off argv, out of the URL and out of the envelope. Ignore curlrc.
  omcli_http_status="$(
    printf 'header = "X-Sentry-Auth: Sentry sentry_version=7, sentry_key=%s"\n' "$omcli_key" |
      omcli_sentry_curl "$1"
  )" || return 1
  case "$omcli_http_status" in 2[0-9][0-9]) return 0 ;; *) return 1 ;; esac
}

omcli_sentry_emit() {
  # Every interpolated value is from a closed vocabulary or a validated number.
  case "$1" in
    lockscreen.lock|ncdu.dump|sidecar.connect|sidecar.disconnect|codex.recover|update.install|update.beta|sentry.test) ;;
    *) return 1 ;;
  esac
  case "$2" in ''|*[!0-9]*|0|130|143) return 1 ;; esac
  case "$3" in true|false) ;; *) return 1 ;; esac
  # BSD od can indent the first field with a tab.
  omcli_event_id="$(/usr/bin/od -An -N16 -tx1 /dev/urandom | /usr/bin/tr -d '[:space:]')"
  case "$omcli_event_id" in *[!0-9a-f]*) return 1 ;; esac
  [ "${#omcli_event_id}" -eq 32 ] || return 1
  omcli_is_test=false
  if [ "$1" = sentry.test ] || [ "$omcli_environment" = sentry-smoke ] || [ "$omcli_environment" = test ]; then
    omcli_is_test=true
  fi
  if [ "$1" != sentry.test ]; then
    # Sample independently across invocations using two random bytes of the ID.
    /usr/bin/awk -v rate="$omcli_rate" -v id="$omcli_event_id" 'BEGIN {
      for (i=1; i<=4; i++) n=n*16+index("0123456789abcdef",substr(id,i,1))-1
      exit !(n < rate*65536)
    }' || return 0
  fi
  omcli_now="$(/bin/date +%s)" || return 1
  omcli_elapsed=0
  case "${4:-}" in
    ''|*[!0-9]*) ;;
    *) if [ "$omcli_now" -gt "$4" ]; then omcli_elapsed=$((omcli_now - $4)); fi ;;
  esac
  omcli_message="$1 failed (exit $2)"
  [ "$1" != sentry.test ] || omcli_message="Synthetic omcli Sentry test"
  omcli_payload="$(cat <<EOF
{"event_id":"$omcli_event_id","timestamp":$omcli_now,"platform":"other","level":"error","logger":"omcli","release":"$omcli_release","environment":"$omcli_environment","message":{"formatted":"$omcli_message"},"exception":{"values":[{"type":"omcli.Error","value":"$omcli_message","mechanism":{"type":"omcli","handled":$3}}]},"fingerprint":["omcli","$1","$2","$omcli_is_test"],"tags":{"command":"$1","exit_code":"$2","sentry_test":"$omcli_is_test","omcli_version":"$OMCLI_VERSION"},"contexts":{"runtime":{"name":"POSIX shell","version":"$OMCLI_VERSION"},"operation":{"duration_seconds":$omcli_elapsed}}}
EOF
)" || return 1
  omcli_envelope="$(printf '{"event_id":"%s","sent_at":"%s"}\n{"type":"event","length":%s}\n%s' \
    "$omcli_event_id" "$(/bin/date -u +%Y-%m-%dT%H:%M:%SZ)" "${#omcli_payload}" "$omcli_payload")"
  omcli_sentry_send "$omcli_envelope"
}

omcli_sentry_command() (
  set +x
  export LC_ALL=C
  [ "$#" -le 1 ] || omcli_fail "sentry accepts at most one command" || return
  case "${1:-help}" in
    help|-h|--help)
      printf '%s\n' 'Usage: omcli sentry status|test' \
        'status   Check local configuration without sending data' \
        'test     Send one synthetic event to sentry-smoke' \
        'Opt in with ~/.config/omcli/sentry.dsn, OMCLI_SENTRY_DSN_FILE or SENTRY_DSN.' \
        'Disable with OMCLI_SENTRY_DISABLED=1.' ;;
    status)
      omcli_sentry_init 2>/dev/null || :
      printf 'status=%s source=%s version=%s\n' "$omcli_reason" "$omcli_source" "$OMCLI_VERSION"
      if [ "$omcli_reason" = ready ] || [ "$omcli_reason" = sampled_out ]; then
        printf 'environment=%s release=%s error_sample_rate=%s timeout_seconds=%s\n' \
          "$omcli_environment" "$omcli_release" "$omcli_rate" "$omcli_timeout"
      fi ;;
    test)
      SENTRY_ENVIRONMENT=sentry-smoke
      SENTRY_RELEASE="omcli@$OMCLI_VERSION"
      omcli_sentry_init 2>/dev/null || { omcli_fail "Sentry: $omcli_reason"; return 2; }
      omcli_sentry_emit sentry.test 1 true 2>/dev/null || omcli_fail "Sentry test delivery failed" || return
      printf 'event_id=%s environment=sentry-smoke release=%s sentry_test=true\n' "$omcli_event_id" "$omcli_release" ;;
    *) omcli_fail "unknown sentry command" ;;
  esac
)

omcli_sentry_run() {
  omcli_operation=$1
  shift
  if ! omcli_sentry_configured; then
    "$@"
    return
  fi
  omcli_start_time="$(/bin/date +%s 2>/dev/null)" || omcli_start_time=''
  omcli_error_handled=false
  if "$@"; then return 0; else omcli_result=$?; fi
  case "$omcli_operation:$omcli_result" in
    sidecar.*:[123]|lockscreen.lock:2|*:130|*:143) return "$omcli_result" ;;
  esac
  (
    set +x
    export LC_ALL=C
    omcli_sentry_init || exit 0
    omcli_sentry_emit "$omcli_operation" "$omcli_result" "$omcli_error_handled" "$omcli_start_time"
  ) >/dev/null 2>&1 || :
  return "$omcli_result"
}
