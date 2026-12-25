#!/usr/bin/env bash
# CMS-encrypt the results to the public certificate, as the HttpArena preview does; print only size and checksum.
#   seal.sh <work-dir> <cert.pem>      writes <work>/preview-data.cms
set -euo pipefail
W=${1:?work dir}; cert=$(cd "$(dirname "$2")" && pwd)/$(basename "$2")
cd "$W"
list=(); for f in out state console.txt summary.txt; do [ -e "$f" ] && list+=("$f"); done
tar -cf preview-data.tar "${list[@]}"
openssl cms -encrypt -binary -stream -aes256 -outform DER -in preview-data.tar -out preview-data.cms -recip "$cert"
rm -f preview-data.tar
echo "encrypted archive: $(stat -c %s preview-data.cms) bytes, sha256 $(sha256sum preview-data.cms | cut -d' ' -f1)"
