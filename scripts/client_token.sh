#!/usr/bin/env bash
# client_token.sh — forge this machine's own RoadTrip client token, on macOS.
#
#   client_token.sh forge <label> [--force]
#   client_token.sh hash  <label>
#
# forge  makes a secret (32 random bytes, as 64 hex characters), stores it in
#        the login Keychain as a generic password (service
#        roadtrip-client-token, account <label>), and prints ONLY its SHA-256
#        hash: paste that into /driver/tokens, signed in as an admin, and
#        choose its scope there (none: every keeper route; backup: the
#        /driver/backup/ routes only). It refuses to replace an existing
#        item unless --force.
# hash   reprints the hash of the secret already in the Keychain.
#
# The secret is never printed, never written to a file and never put on a
# command line. A request reads it inline, so it is not echoed either:
#
#   curl -s -H "Authorization: Bearer $(security find-generic-password \
#     -s roadtrip-client-token -a <label> -w)" https://your-site.example/driver/rides.json
#
# The server stores sha256 of the exact secret text (the 64 hex characters,
# no newline). See docs/OPERATIONS.md, "Client tokens".
#
# CLIENT_TOKEN_KEYCHAIN names another keychain file than the login one (for a
# throwaway test keychain); unset is the login Keychain.
#
# EXIT 0 done. 1 failed. 2 usage. Bash 3.2 compatible.
set -u
SERVICE=roadtrip-client-token
KC="${CLIENT_TOKEN_KEYCHAIN:-}"

usage() { echo "usage: client_token.sh forge <label> [--force] | hash <label>" >&2; exit 2; }
die() { echo "client_token: $1" >&2; exit 1; }

[ $# -ge 2 ] || usage
CMD="$1" LABEL="$2" FORCE=0
[ "${3:-}" = --force ] && FORCE=1
[ $# -le 3 ] || usage
case "$LABEL" in
  ''|*[!a-z0-9._-]*) die "label: a-z, 0-9, dot, dash or underscore (as /driver/tokens takes it)" ;;
esac
command -v security >/dev/null 2>&1 || die "no 'security' command: this helper is for macOS"

# hash_of reads the secret from the Keychain and prints only its sha256.
hash_of() {
  local s
  s="$(security find-generic-password -s "$SERVICE" -a "$LABEL" -w ${KC:+"$KC"} 2>/dev/null)" ||
    die "no Keychain item for $LABEL (service $SERVICE): forge one first"
  printf '%s' "$s" | shasum -a 256 | cut -d' ' -f1
}

case "$CMD" in
  forge)
    if security find-generic-password -s "$SERVICE" -a "$LABEL" ${KC:+"$KC"} >/dev/null 2>&1; then
      [ "$FORCE" = 1 ] || die "a Keychain item for $LABEL exists: pass --force to replace it (the old token stops matching)"
      security delete-generic-password -s "$SERVICE" -a "$LABEL" ${KC:+"$KC"} >/dev/null 2>&1 || die "could not remove the old item"
    fi
    SECRET="$(openssl rand -hex 32)" || die "openssl rand failed"
    [ ${#SECRET} -eq 64 ] || die "the forged secret is not 64 hex characters"
    # The command goes to `security -i` on standard input, so the secret never
    # appears in any process's arguments. The label and the secret are both
    # plain [a-z0-9._-], so nothing in the line needs quoting.
    printf 'add-generic-password -s %s -a %s -l %s -w %s %s\n' "$SERVICE" "$LABEL" "roadtrip-client-token-$LABEL" "$SECRET" "$KC" |
      security -i >/dev/null 2>&1 || die "could not store the secret in the Keychain"
    unset SECRET
    hash_of
    ;;
  hash) hash_of ;;
  *) usage ;;
esac
