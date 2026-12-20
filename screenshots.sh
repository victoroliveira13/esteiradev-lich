#!/bin/sh
# Takes the catalog's pictures (listing/cover.png, listing/screenshots/) of an
# invented store team: a demo YouTrack (demo/), a lich backend of its own
# (LICH_DEV, its own config dir, a temporary directory) and lich-native on a
# virtual X display, so no window shows and the lich in use is not touched.
# The agents are a stand-in claude that only waits, so no model is called.
#
#   ./screenshots.sh
#
# Needs lich and lich-native on PATH, Xvfb, xdotool, ImageMagick's import,
# sqlite3 and git. The clicks are at fixed points of a 1600x1000 window: look
# at every picture after a change to lich's layout or to the screens.
set -eu

id=esteira
width=1600
height=1000
demo_addr=127.0.0.1:47930
backend_port=47931
settle=4

out=$PWD/listing
rig=$(mktemp -d)
cfg=$rig/config/lich
project=$rig/acme-store
data=$cfg/extension-data-dev/$id
ext=$cfg/extensions-dev/$id
pids=""

cleanup() {
  for pid in $pids; do kill "$pid" 2>/dev/null || true; done
  for pid in $pids; do while kill -0 "$pid" 2>/dev/null; do sleep 0.1; done; done
  rm -rf "$rig"
}
trap cleanup EXIT INT TERM

# Whatever lich session runs this must not leak into the rig.
for v in $(env | sed -n 's/^\(LICH_[A-Z_]*\|CLAUDE[A-Z_]*\)=.*/\1/p'); do unset "$v"; done
export LANG=en_US.UTF-8 LC_ALL=en_US.UTF-8

mkdir -p "$ext" "$data" "$project" "$rig/bin" "$out/screenshots"
go build -o "$ext/$id" .
cp -R manifest.json locales exemplos "$ext/"
go build -o "$rig/demo" ./demo

# The stand-in agent: answers the version check and then waits.
cat > "$rig/bin/claude" <<'EOF'
#!/bin/sh
case "${1:-}" in --version|-v) echo "2.1.0 (Claude Code)"; exit 0 ;; esac
exec sleep 100000
EOF
chmod +x "$rig/bin/claude"
export PATH="$rig/bin:$PATH"

git -C "$project" init -q -b main
git -C "$project" -c user.name=demo -c user.email=demo@example.com commit -q --allow-empty -m "Acme Store"

url=http://$demo_addr
scripts=$ext/exemplos
cmd() { printf "sh '%s/%s' '%s'" "$scripts" "$1" "$url"; shift; for a in "$@"; do printf " '%s'" "$a"; done; }
cat > "$data/config.json" <<EOF
{
  "esteiras": [
    {
      "projeto": "acme-store",
      "fonte": "$(cmd youtrack.sh 'project: ACME and State: Open and has: -Assignee' Sprint Type Bug)",
      "grupos": "$(cmd youtrack-sprints.sh 1-1)",
      "detalhe": "$(cmd youtrack-detalhe.sh)",
      "encerrados": "$(cmd youtrack-encerrados.sh State Done)",
      "respostas": "$(cmd youtrack-respostas.sh)",
      "origem": "YouTrack",
      "worktree": "feat/{id}",
      "nomeGrupo": "sprint",
      "nomeDestaque": "Bugs",
      "youtrack": {"url": "$url", "projeto": "ACME", "projetoId": "0-1", "campo": "State", "aFazer": "Open",
        "concluido": "Done", "atribuido": "Assignee", "grupo": "Sprint", "board": "1-1", "campoDestaque": "Type", "valorDestaque": "Bug"},
      "etapas": [
        {"papel": "Planner", "prompt": "Plan {id} ({titulo}).", "limite": 0},
        {"papel": "Dev", "prompt": "Implement {id} by the plan.", "limite": 2},
        {"papel": "QA", "prompt": "Test {id} and write the evidence.", "limite": 1, "liberar": true},
        {"papel": "Delivery", "prompt": "Open the pull request of {id}.", "limite": 0, "liberar": true}
      ]
    }
  ]
}
EOF
printf '{"%s": "demo"}\n' "$url" > "$data/segredos.json"
for papel in planner dev qa delivery; do
  mkdir -p "$data/papeis/$papel"
  printf '# %s\n\nWork only in the card'"'"'s worktree.\n' "$papel" > "$data/papeis/$papel/instrucoes.md"
done

# A card past a stage has its worktree; one waiting in a queue does too.
wt() { git -C "$project" worktree add -q -b "feat/$1" "$rig/wt/$1" 2>/dev/null; echo "$rig/wt/$1"; }
agora=$(date -u +%Y-%m-%dT%H:%M:%SZ)
card() { # id title stage pending waiting reason
  printf '{"projeto":"acme-store","id":"%s","titulo":"%s","grupo":"Sprint 14","etapa":%s,"executorId":"","path":"%s","pendente":%s,"aguardando":%s,"motivo":"%s","entrada":"%s"}' \
    "$1" "$2" "$3" "$(wt "$1")" "$4" "$5" "$6" "$agora"
}
# A card in a stage with no session yet: the board opens the stand-in agent for it.
novo() {
  printf '{"projeto":"acme-store","id":"%s","titulo":"%s","grupo":"Sprint 14","etapa":%s,"executorId":"","path":"","pendente":false,"aguardando":false,"motivo":"","entrada":"%s"}' \
    "$1" "$2" "$3" "$agora"
}
{
  printf '['
  novo ACME-118 "Gift cards with a balance" 0; printf ','
  novo ACME-115 "Free shipping over a configurable order total" 1; printf ','
  card ACME-112 "Order tracking emails at each carrier update" 2 true true "Waiting for you to release this stage"; printf ','
  card ACME-119 "Wishlist shared by link" 1 true false ""; printf ','
  card ACME-107 "Search returns products out of stock last" 4 false false ""; printf ','
  card ACME-104 "Product reviews with photos" 4 false false ""; printf ','
  card ACME-101 "Pay by instant bank transfer" 4 false false ""
  printf ']\n'
} > "$data/state.json"

"$rig/demo" "$demo_addr" > "$rig/demo.log" 2>&1 &
pids="$pids $!"

backend() {
  rm -f "$cfg/runtime-dev.json"
  setsid env HOME="$project" XDG_CONFIG_HOME="$rig/config" LICH_DEV=1 LICH_LISTEN_PORT=$backend_port \
    lich --no-window >> "$rig/backend.log" 2>&1 < /dev/null &
  backend_pid=$!
  i=0
  until [ -s "$cfg/runtime-dev.json" ]; do
    i=$((i + 1))
    [ $i -le 100 ] || { echo "backend did not start; see $rig/backend.log" >&2; exit 1; }
    sleep 0.1
  done
}

# A first start creates the database, and the window would then ask to choose
# an agent: the answer is set here before it opens.
backend
kill "$backend_pid"
while kill -0 "$backend_pid" 2>/dev/null; do sleep 0.1; done
sqlite3 "$cfg/lich-dev.db" \
  "INSERT OR REPLACE INTO settings (key, project_id, value) VALUES
     ('provider.default', '', 'claude'), ('tour.basics.seen', '', '1'),
     ('update.patchNotesSeen', '', '$(lich --version | sed -n 's/^lich //p')');"
backend
pids="$pids $backend_pid"

display=90
while [ -e "/tmp/.X$display-lock" ]; do display=$((display + 1)); done
Xvfb ":$display" -screen 0 "${width}x${height}x24" -nolisten tcp > "$rig/xvfb.log" 2>&1 &
pids="$pids $!"
export DISPLAY=":$display"
sleep 1
WAYLAND_DISPLAY=none lich-native -runtime "$cfg/runtime-dev.json" -extension "$id/main" \
  -window "${width}x${height}" > "$rig/native.log" 2>&1 &
pids="$pids $!"
sleep $((settle * 4))
# Sessions the board opened come up meanwhile.
sleep 20

click() { xdotool mousemove "$1" "$2"; sleep 1; xdotool click 1; sleep "$settle"; }
shot() { xdotool mousemove 1590 990; sleep 1; import -window root "$out/$1"; echo "$out/$1"; }

shot screenshots/board.png
cp "$out/screenshots/board.png" "$out/cover.png"
click 1590 990 # an empty spot: the first press only focuses the window
click 828 260 # the ACME-115 link, in Dev
grep -q 'issues/ACME-115' "$rig/demo.log" || { echo "the card did not open; see $rig" >&2; exit 1; }
shot screenshots/card.png
