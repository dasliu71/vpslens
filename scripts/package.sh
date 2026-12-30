#!/usr/bin/env bash
set -euo pipefail
arch=${1:-$(go env GOARCH)}
exe=${2:-./vpslens}
case "$arch" in
  amd64) machine='x86-64' ;;
  arm64) machine='ARM aarch64' ;;
  *) exit 2 ;;
esac
file "$exe" | grep -F "$machine" | grep 'statically linked'
version=$(sed -n 's/^const version = "\(.*\)"/\1/p' main.go)
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+([-a-z0-9.]+)?$ ]]
staging=$(mktemp -d)
trap 'rm -rf "$staging"' EXIT
mkdir -p out
install -m 0755 "$exe" "$staging/vpslens"
mkdir -p "$staging/docs"
cp docs/network-health.md docs/full-health-preflight.md docs/health-catalog.example.json "$staging/docs/"
cp -r config.example.json README.md README.zh-CN.md LICENSE NOTICE licenses SECURITY.md verify_local.py "$staging/"
cp docs/{guide,privacy,guide.zh-CN,quality,release-process}.md "$staging/docs/"
cp -r quality deploy "$staging/"
find "$staging" -type d -name __pycache__ -prune -exec rm -rf {} +
tar --owner=0 --group=0 --numeric-owner --mtime=@0 --sort=name -czf "out/vpslens-${version}-linux-${arch}.tar.gz" -C "$staging" .
