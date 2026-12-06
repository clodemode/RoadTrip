#!/usr/bin/env bash
# test_pre_push.sh — the rig for what scripts/hooks/pre-push tells the toolkit
# beside it (ABOUT/scripts/ci): the PushGate board row, its phases and its
# owner thread, and the gate-input key it asks green_trees.py for.
#
# The hook runs for real, in a throwaway workspace laid out like CLODE: a
# roadtrip-shaped repo with this hook, the real scopes.sh and scope map and a
# stub gate.sh, beside an ABOUT/scripts/ci of stubs that write down every call.
# Nothing here reaches a board, a remote or Docker.
#
# Rows: todo-roadtrip-pre-push-hook-records-its-push-with-no-phase-lines-and-
# no-owner-thread-so-a-running-roadtrip-push-page-shows-blank-timers-and-no-
# thread; todo-roadtrip-pre-push-hook-calls-green-trees-key-with-the-config-
# file-and-image-file-flags-round-a-added.
#
# Prints one line per check and ends with `PASS=<n> FAIL=<n>`; exits 1 on any
# FAIL. Needs bash, git and python3. Bash 3.2 compatible.
set -u
HERE="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$HERE/../../.." && pwd)"
TMP="$(mktemp -d "${TMPDIR:-/tmp}/roadtrip-prepush-rig.XXXXXX")"
trap 'rm -rf "$TMP"' EXIT
TMP="$(cd "$TMP" && pwd -P)"  # the hook reads its checkout through git, which resolves links
PASS=0 FAIL=0
ok()  { PASS=$((PASS + 1)); echo "ok - $1"; }
bad() { FAIL=$((FAIL + 1)); echo "FAIL - $1"; }
has() {  # has <name> <file> <fixed text>
  if grep -qF -- "$3" "$2" 2>/dev/null; then ok "$1"; else bad "$1 (no '$3' in $(basename "$2"): $(tr '\n' '|' < "$2" 2>/dev/null | cut -c1-600))"; fi
}
hasnt() {
  if grep -qF -- "$3" "$2" 2>/dev/null; then bad "$1 ('$3' is in $(basename "$2"))"; else ok "$1"; fi
}
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_COMMON_DIR

WS="$TMP/ws"
TK="$WS/ABOUT/scripts/ci"
RT="$WS/rt"
LOGS="$TMP/logs"
mkdir -p "$TK" "$RT/scripts/hooks" "$RT/scripts/ci" "$RT/.certify" "$LOGS"

# --- the toolkit stubs -------------------------------------------------------------
cat > "$TK/push_gate_record.sh" <<'EOF'
#!/usr/bin/env bash
# stub: write the mode and the line; a START opens row 77, as the real one says.
mode="$1"; line="$(cat)"
printf '%s\t%s\n' "$mode" "$line" >> "$RIG_LOGS/record.log"
[ "$mode" = --start ] && printf '[push-gate] board: http://board.invalid/push/77 (opened row 77)\n' >&2
exit 0
EOF
cat > "$TK/push_phases.sh" <<'EOF'
# stub of ABOUT's phase language: each call is one line in phases.log.
_PP_OPEN="${_PP_OPEN:-}"
push_phase_start() { _PP_OPEN="$_PP_OPEN $1"; printf 'start %s\n' "$*" >> "$RIG_LOGS/phases.log"; }
push_phase_end() { printf 'end %s\n' "$*" >> "$RIG_LOGS/phases.log"; }
push_phase_flush() { printf 'flush row=%s repo=%s\n' "${PUSH_GATE_ROW_ID:-}" "${PUSH_GATE_REPO:-}" >> "$RIG_LOGS/phases.log"; }
push_phase_close_open() { printf 'close %s\n' "$*" >> "$RIG_LOGS/phases.log"; }
EOF
cat > "$TK/green_trees.py" <<'EOF'
import hashlib, os, sys
log = os.path.join(os.environ['RIG_LOGS'], 'green_trees.log')
with open(log, 'a') as f:
    f.write(' '.join(sys.argv[1:]) + '\n')
if sys.argv[1] == 'key':
    a = sys.argv[2:]
    files = lambda flag: [a[i + 1] for i in range(len(a) - 1) if a[i] == flag]
    over = lambda ps: hashlib.sha256(b''.join(open(p, 'rb').read() for p in ps)).hexdigest()
    print('hook=h\ttoolkit=t\tconfig=files-%s\timage=files-%s' % (over(files('--config-file')), over(files('--image-file'))))
    sys.exit(0)
sys.exit(1)  # find: nothing to inherit; record: written down above
EOF

# --- the repo: the real hook, scope resolver and map; a stub gate -------------------
cp "$ROOT/scripts/hooks/pre-push" "$RT/scripts/hooks/pre-push"
cp "$ROOT/scripts/ci/scopes.sh" "$RT/scripts/ci/scopes.sh"
cp "$ROOT/.certify/scopes.map" "$RT/.certify/scopes.map"
cat > "$RT/scripts/ci/gate.sh" <<'EOF'
#!/usr/bin/env bash
rc="${RIG_GATE_RC:-0}"
if [ "$rc" -eq 0 ]; then echo "gate: VERDICT GREEN scopes=x tests=3 wall=1s log=-"; else echo "gate: VERDICT RED scopes=x tests=3 wall=1s log=-"; fi
exit "$rc"
EOF
printf 'FROM scratch\n' > "$RT/scripts/ci/gate.Dockerfile"
printf 'module rig\n' > "$RT/go.mod"
printf 'package main\n' > "$RT/main.go"
(
  cd "$RT" && git init -q -b trunk . && git config user.email rig@invalid && git config user.name rig \
    && git add -A && git commit -q -m base && git update-ref refs/remotes/origin/trunk HEAD \
    && git checkout -q -b feature && printf 'package main\n\nfunc f() {}\n' > a.go && git add a.go && git commit -q -m change
) || { echo "FAIL - the rig could not build its repo"; echo "PASS=$PASS FAIL=1"; exit 1; }
TIP="$(git -C "$RT" rev-parse HEAD)"

# push [env...] — run the hook as git would, with the owner variables named.
push() {
  rm -f "$LOGS"/*.log
  rm -rf "$RT/.git/certify"
  (
    cd "$RT" && printf 'refs/heads/feature %s refs/heads/feature 0000000000000000000000000000000000000000\n' "$TIP" \
      | env -u PUSH_SH_OWNER_SESSION -u PUSH_SH_OWNER_SLUG -u CODI_SESSION -u CLAUDE_CODE_SESSION_ID \
          -u CLAUDE_CODE_HOST_SESSION_ID -u _PP_OPEN -u PUSH_GATE_ROW_ID -u PUSH_SH_LOG_DIR -u CERTIFY_HOST_LOCK_HELD_BY \
          RIG_LOGS="$LOGS" "$@" bash scripts/hooks/pre-push origin > "$LOGS/out.txt" 2>&1
  )
  RC=$?
}

# --- a green push: owner, row, phases, key ---------------------------------------
push CODI_SESSION=codi-rig-2026-12-06 CLAUDE_CODE_HOST_SESSION_ID=local_rig123
if [ "$RC" -eq 0 ]; then ok "a green gate lets the push through"; else bad "a green gate refused the push (rc=$RC): $(tail -n 5 "$LOGS/out.txt")"; fi
START="$LOGS/start.txt"; grep '^--start' "$LOGS/record.log" > "$START" 2>/dev/null
has "the START line names the owner session (CODI_SESSION when push.sh named none)" "$START" "owner_session=codi-rig-2026-12-06"
has "the START line names the owner thread slug" "$START" "owner_slug=local_rig123"
has "the row the START opened is exported for the phases, with the repo" "$LOGS/phases.log" "flush row=77 repo=roadtrip"
has "gate_start opens on a bare git push" "$LOGS/phases.log" "start gate_start"
has "gate_start ends green once the row is open" "$LOGS/phases.log" "end gate_start green"
has "the scope selection is a timed phase" "$LOGS/phases.log" "start scope"
has "the scope phase ends green" "$LOGS/phases.log" "end scope green"
has "the gate run is the suite phase of the select pass" "$LOGS/phases.log" "start suite select"
has "the suite phase ends green" "$LOGS/phases.log" "end suite select green"
has "a push the gate lets through says transport START" "$LOGS/phases.log" "start transport"
hasnt "a green push closes nothing as refused" "$LOGS/phases.log" "close refused"
KEYCALL="$LOGS/key.txt"; grep '^key ' "$LOGS/green_trees.log" > "$KEYCALL" 2>/dev/null
has "the key is asked of green_trees.py key" "$KEYCALL" "key --repo-root $RT"
has "the key's config source is the scope map" "$KEYCALL" "--config-file $RT/.certify/scopes.map"
has "the key's image source is the gate image recipe" "$KEYCALL" "--image-file $RT/scripts/ci/gate.Dockerfile"
has "the key's image source includes go.mod (the Go version the image is built on)" "$KEYCALL" "--image-file $RT/go.mod"
has "the key's hook is this hook" "$KEYCALL" "--hook $RT/scripts/hooks/pre-push"

# --- PUSH_SH_OWNER_* (push.sh's) win over the bare-push variables ----------------
push PUSH_SH_OWNER_SESSION=bus-session-1 PUSH_SH_OWNER_SLUG=local_fromPushSh CODI_SESSION=codi-other CLAUDE_CODE_HOST_SESSION_ID=local_other
grep '^--start' "$LOGS/record.log" > "$START" 2>/dev/null
has "push.sh's owner session wins" "$START" "owner_session=bus-session-1"
has "push.sh's owner slug wins" "$START" "owner_slug=local_fromPushSh"

# --- no owner anywhere: no empty keys ----------------------------------------------
push
grep '^--start' "$LOGS/record.log" > "$START" 2>/dev/null
hasnt "with no owner known, the START line carries no owner_session key" "$START" "owner_session="
hasnt "with no owner known, the START line carries no owner_slug key" "$START" "owner_slug="

# --- a red gate: the open phases close as refused, nothing says transport ---------
push RIG_GATE_RC=1
if [ "$RC" -ne 0 ]; then ok "a red gate refuses the push"; else bad "a red gate let the push through"; fi
has "a refusal closes the open phases as refused" "$LOGS/phases.log" "close refused"
hasnt "a refused push never says transport START" "$LOGS/phases.log" "start transport"

# --- CONTROL: the toolkit without the phase language still gates and records --------
mv "$TK/push_phases.sh" "$TMP/push_phases.sh.away"
push CODI_SESSION=codi-rig-2026-12-06
if [ "$RC" -eq 0 ]; then ok "CONTROL: with no push_phases.sh the push still goes through (no-op phases)"; else bad "CONTROL: with no push_phases.sh the push was refused (rc=$RC): $(tail -n 5 "$LOGS/out.txt")"; fi
has "CONTROL: with no push_phases.sh the START line still names the owner" "$LOGS/record.log" "owner_session=codi-rig-2026-12-06"
mv "$TMP/push_phases.sh.away" "$TK/push_phases.sh"

echo "PASS=$PASS FAIL=$FAIL"
[ "$FAIL" -eq 0 ]
