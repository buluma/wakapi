#!/bin/bash
set -o nounset -o pipefail -o errexit

# Checks that the committed web assets match their sources. Release and Docker builds
# embed static/ as committed and never run the Node build, so a stale file ships as is.
#
# 1. Rebuilds the Tailwind CSS and the icon bundle and fails if either changes.
# 2. Fails if a precompressed .br file does not decompress to the file beside it.
#    The server sends the .br variant to every browser that accepts Brotli, so a stale
#    one serves old code even when the plain file is current. Compressed bytes vary
#    between brotli versions, so only the decompressed content is compared.
#
# Requires: dependencies installed with `yarn install --frozen-lockfile`, and brotli.
# To refresh: npm run build:all:compress (and brotli -f any vendor file it reports).

cd "$(dirname "$0")/.."

stale=0
generated=(static/assets/css/app.dist.css static/assets/js/icons.dist.js)
before=()
for file in "${generated[@]}"; do
    before+=("$(cksum < "$file")")
done

# The build inputs are pinned by yarn.lock on purpose, so the outdated-data notice is expected.
BROWSERSLIST_IGNORE_OLD_DATA=1 npm run --silent build

# Compare with the files as they were, not with git, so this also works before committing.
for i in "${!generated[@]}"; do
    file="${generated[$i]}"
    if [ "$(cksum < "$file")" != "${before[$i]}" ]; then
        echo "error: $file is out of date; the rebuilt version is now in place, so run 'npm run compress' and commit both" >&2
        stale=1
    fi
done

while IFS= read -r compressed; do
    source="${compressed%.br}"
    if [ ! -f "$source" ]; then
        echo "error: $compressed has no uncompressed $source beside it" >&2
        stale=1
    elif ! brotli --decompress --stdout "$compressed" | cmp -s - "$source"; then
        echo "error: $compressed does not decompress to $source; run 'brotli -f $source'" >&2
        stale=1
    fi
done < <(git ls-files 'static/*.br')

exit "$stale"
