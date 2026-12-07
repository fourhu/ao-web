#!/usr/bin/env bash
# Rebuild the active official renderer into internal/web/ui.
# Vite inlines git branch/commit/worktree/dirty into JS, so asset hashes are
# not bit-stable across machines. This script does not diff hashed filenames.
# It requires: rebuild succeeds, HTML pages remain, CSP matches the committed
# embed, and every /assets/ reference exists on disk.
set -euo pipefail

ROOT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$ROOT_DIR"
UI_DIR="$ROOT_DIR/internal/web/ui"

if ! git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
	echo "verify-embedded-ui.sh needs a git checkout" >&2
	exit 1
fi

extract_csp() {
	python3 - "$1" <<'PY'
import html, pathlib, re, sys
text = pathlib.Path(sys.argv[1]).read_text()
m = re.search(
    r'<meta\s+http-equiv=["\']Content-Security-Policy["\']\s+content=["\']([^"\']+)["\']',
    text,
    re.I,
)
if not m:
    sys.exit(1)
print(html.unescape(m.group(1)))
PY
}

list_asset_refs() {
	python3 - "$1" <<'PY'
import pathlib, re, sys
text = pathlib.Path(sys.argv[1]).read_text()
for m in re.finditer(r'(?:src|href)="(/assets/[^"]+)"', text):
    print(m.group(1))
PY
}

committed_index="$UI_DIR/index.html"
if [[ ! -f $committed_index ]]; then
	echo "missing committed $committed_index" >&2
	exit 1
fi
committed_csp=$(extract_csp "$committed_index")
if [[ -z $committed_csp ]]; then
	echo "committed index.html has no CSP meta" >&2
	exit 1
fi

bash "$ROOT_DIR/scripts/build-official-frontend.sh"

for page in index.html artifact-snapshot.html; do
	if [[ ! -f $UI_DIR/$page ]]; then
		echo "rebuild missing $UI_DIR/$page" >&2
		exit 1
	fi
done

new_csp=$(extract_csp "$UI_DIR/index.html")
if [[ $new_csp != "$committed_csp" ]]; then
	echo "rebuilt index.html CSP does not match committed embed" >&2
	echo "committed: $committed_csp" >&2
	echo "rebuilt:   $new_csp" >&2
	exit 1
fi

while IFS= read -r ref; do
	if [[ ! -f $UI_DIR$ref ]]; then
		echo "rebuild index.html references missing $UI_DIR$ref" >&2
		exit 1
	fi
done < <(list_asset_refs "$UI_DIR/index.html")

while IFS= read -r ref; do
	if [[ ! -f $UI_DIR$ref ]]; then
		echo "rebuild artifact-snapshot.html references missing $UI_DIR$ref" >&2
		exit 1
	fi
done < <(list_asset_refs "$UI_DIR/artifact-snapshot.html")

printf 'official renderer rebuild ok; CSP matches committed embed; asset refs exist\n'
