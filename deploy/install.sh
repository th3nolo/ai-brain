#!/bin/sh
# Stage the exact verified files. Leave account creation and activation explicit.
set -eu
cd "$(dirname "$0")"
sha256sum -c MANIFEST.sha256
root=${DESTDIR:-}
install -Dm0755 wallcheck "$root/usr/local/bin/wallcheck"
ln -f "$root/usr/local/bin/wallcheck" "$root/usr/local/bin/ai-brain"
install -Dm0644 deploy/wallcheck.service "$root/etc/systemd/system/wallcheck.service"
install -Dm0644 deploy/wallcheck.conf "$root/etc/sysusers.d/wallcheck.conf"
for doc in company-scorecard.json MULTILINGUAL.md test/multilingual-results.json tools/sources/sync.py tools/sources/example.json tools/semantic/download.sh tools/semantic/requirements.txt tools/semantic/worker.py README.md GUIDE.md RESTRICTED.md BRAIN.md RESEARCH.md SECURITY.md API.md ANALYTICS.md BUILDINFO LICENSE.go LICENSE.sqlite3 deploy/README.md guidance/knowledge.md guidance/runbook.md guidance/domains.json CONTEXT.md KNOWLEDGE.md ENGINEERING.md; do
  install -Dm0644 "$doc" "$root/usr/local/share/doc/wallcheck/$doc"
done
printf '%s\n' 'AI Brain installed. Follow deploy/README.md to provision the account and start the unit.'
