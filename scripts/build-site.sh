#!/bin/sh
set -eu
mkdir -p web/dist
cp web/index.html web/privacy.html web/term.html web/demo.html web/app.html web/style.css web/app.css web/site.js web/runtime.js web/parser-worker.js web/parser-worker.mjs web/boot.mjs web/library.mjs web/pickers.mjs web/remote.mjs web/download.mjs web/drop.mjs web/save.mjs web/dist/
mkdir -p web/dist/fonts && cp web/fonts/* web/dist/fonts/
cp examples/landscape.png web/dist/social-preview.png
cp THIRD_PARTY_NOTICES.md web/dist/
cd examples/demo
GOOS=js GOARCH=wasm CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w -X main.version=${GLOSS_VERSION:-dev}" -o ../../web/dist/app.wasm .
# A compressed download hides its decoded size; the page uses this for a progress bar.
wc -c < ../../web/dist/app.wasm | tr -d ' ' > ../../web/dist/app.wasm.size
go tool booba-assets ../../web/dist
go tool ntvideo-assets ../../web/dist --force
# Every page runs only code from its own origin: fail rather than ship one that
# loads from a CDN.
if grep -rIl 'cdn.jsdelivr.net' ../../web/dist --exclude-dir=vendor | grep -q .; then
  echo "build-site: a page loads from cdn.jsdelivr.net; serve that asset from the site instead" >&2
  exit 1
fi
# Use the runtime from the exact Go toolchain that compiled the application.
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" ../../web/dist/wasm_exec.js
touch ../../web/dist/.nojekyll
