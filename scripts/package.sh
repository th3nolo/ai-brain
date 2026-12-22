#!/usr/bin/env bash
# Assemble a release from an explicit allowlist. Never copy state or local config.
set -euo pipefail
export LC_ALL=C
umask 022
version=$(cat VERSION)
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ && $(go env GOOS) == linux ]]
name="ai-brain-$version-linux-$(go env GOARCH)"
mkdir -p dist
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
root=$work/$name
mkdir -p "$root/deploy" "$root/guidance"
install -m 0644 guidance/{knowledge,runbook}.md guidance/domains.json "$root/guidance"
install -m 0755 wallcheck deploy/install.sh "$root"
ln "$root/wallcheck" "$root/ai-brain"
install -m 0644 README.md GUIDE.md MULTILINGUAL.md RESTRICTED.md BRAIN.md RESEARCH.md SECURITY.md ANALYTICS.md CONTEXT.md KNOWLEDGE.md ENGINEERING.md API.md "$root"
mkdir -p "$root/tools/semantic" "$root/tools/sources" "$root/test"
install -m 0644 tools/semantic/{download.sh,requirements.txt,worker.py} "$root/tools/semantic"
install -m 0644 tools/sources/{sync.py,example.json} "$root/tools/sources"
install -m 0644 test/multilingual-results.json "$root/test"
mkdir "$root/engineering"
install -m 0644 tools/behavior/{behavior.py,contracts.py,runner.py,contracts.mjs,knowledge.py,harvest.mjs,graph.mjs,package.json,package-lock.json,test_behavior.py} "$root/engineering"
install -m 0644 dist/company-scorecard.json "$root"
# Keep offline guides linked to one another. Source references go to the
# revision that produced this package when a complete checkout is available.
revision=$(git rev-parse --verify HEAD 2>/dev/null || printf main)
[[ $revision == main || $revision =~ ^[0-9a-f]{40}$ ]]
sed -i -E "/test\\/multilingual-results\\.json/!s@\\]\\((([a-zA-Z0-9_./-]+\\.(go|sql|sh)|test/[a-zA-Z0-9_-]+\\.json|internal/engineering/cases\\.json|tools/behavior/README\\.md)(#[a-z0-9-]+)?)\\)@](https://github.com/th3nolo/ai-brain/blob/$revision/\\1)@g" "$root"/*.md
install -m 0644 tools/behavior/README.md "$root/engineering/BEHAVIOR.md"
if [[ -n ${INFRA_LENS_ROOT:-} ]]; then
  install -m 0644 dist/{infra-spec.json,wallcheck-studio.html,replay.json,LICENSE.infra-lens} "$root/engineering"
fi
install -m 0644 deploy/{README.md,wallcheck.service,wallcheck.conf} "$root/deploy"
install -m 0644 "$(go env GOROOT)/LICENSE" "$root/LICENSE.go"
install -m 0644 "$(go list -m -f '{{.Dir}}' github.com/mattn/go-sqlite3)/LICENSE" "$root/LICENSE.sqlite3"
(
  cd "$root"
  ./ai-brain version >BUILDINFO
  go version -m ./wallcheck >>BUILDINFO
  grep -F "ai-brain $version " BUILDINFO
  grep -Fq 'sqlite_omit_load_extension' BUILDINFO
  readelf -d ./wallcheck | grep -q 'BIND_NOW'
  readelf -lW ./wallcheck | grep -q 'GNU_RELRO'
  readelf -lW ./wallcheck | grep -Eq 'GNU_STACK .* RW '
  readelf -h ./wallcheck | grep -Eq 'Type: +DYN'
  shopt -s nullglob
  sha256sum ai-brain wallcheck install.sh company-scorecard.json *.md BUILDINFO LICENSE.* deploy/* guidance/* engineering/* tools/semantic/* tools/sources/* test/* >MANIFEST.sha256
)
archive="$name.tar.gz"
tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner -C "$work" -cf - "$name" | gzip -n >"$work/$archive"

# Rehearse a clean installation without touching the host or requiring root.
mkdir "$work/extract"
tar -xzf "$work/$archive" -C "$work/extract"
stage="$work/stage"
DESTDIR="$stage" "$work/extract/$name/install.sh"
if command -v systemd-analyze >/dev/null; then
  # No dependency on a running service manager or a writable system root.
  systemd-analyze --root="$stage" --recursive-errors=no verify wallcheck.service
  systemd-sysusers --root="$stage" --dry-run
fi
script=$PWD/scripts/smoke.sh
(cd "$stage/usr/local/bin" && bash "$script" unix)
mv "$work/$archive" dist/
(cd dist && sha256sum "$archive" | tee "$archive.sha256")
