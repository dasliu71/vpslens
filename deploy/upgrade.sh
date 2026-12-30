#!/usr/bin/env bash
# Upgrade only the standard systemd installation, from a verified unpacked release.
set -euo pipefail
[[ $EUID == 0 ]] || { echo 'Run as root'; exit 1; }
src=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
bin=/usr/local/bin/vpslens
unit=vpslens.service
config=/etc/vpslens/config.json
state=/var/lib/vpslens
[[ -x "$src/vpslens" && -x "$bin" && -f "$config" && -d "$state" ]] || { echo 'Not a standard installation; use documented manual procedure.'; exit 1; }
[[ $(systemctl show "$unit" -p FragmentPath --value) == /etc/systemd/system/vpslens.service ]] || { echo 'Custom unit; aborting'; exit 1; }
[[ -z $(systemctl show "$unit" -p DropInPaths --value) ]] || { echo 'Custom unit drop-ins; use manual procedure'; exit 1; }
systemctl is-active --quiet "$unit"
"$src/vpslens" -validate -config "$config"
old=$("$bin" version);new=$("$src/vpslens" version)
[[ "$old" != "$new" ]] || { echo 'Already current'; exit 0; }
umask 077
backup=$(mktemp -d /var/backups/vpslens-upgrade.XXXXXX)
cp -a "$bin" "$backup/binary"
cp -a "$config" "$backup/config.json"
cp -a /etc/systemd/system/vpslens.service "$backup/unit"
changed=0
stopped=0
rollback(){
  local rc=$?
  trap - EXIT
  if (( rc != 0 && stopped )); then
    set +e
    systemctl stop "$unit"
    if (( changed )); then
      install -m755 "$backup/binary" "$bin"
      if [[ -f "$backup/state.tar" ]]; then
        # No concurrent writer remains. Move failed state aside rather than deleting.
        failed="$backup/failed-state"
        mkdir -p "$failed"
        find "$state/" -mindepth 1 -maxdepth 1 -exec mv -t "$failed" -- {} +
        tar -xf "$backup/state.tar" -C "$state/"
      fi
    fi
    systemctl start "$unit"
    systemctl is-active "$unit"
    echo "Upgrade failed; previous binary and stopped-state backup restored: $backup"
  fi
  exit "$rc"
}
trap rollback EXIT
systemctl stop "$unit"; stopped=1
# A stopped copy includes the original database, WAL, key, and metadata.
tar -cf "$backup/state.tar" -C "$state/" .
tar -tf "$backup/state.tar" >/dev/null
changed=1
install -m755 "$src/vpslens" "$bin.new"
mv -f "$bin.new" "$bin"
systemctl start "$unit"
for i in {1..20}; do
  code=$(curl --noproxy '*' -sS -o /dev/null -w '%{http_code}' http://127.0.0.1:18765/api/live 2>/dev/null || true)
  if [[ "$code" == 401 ]] && systemctl is-active --quiet "$unit"; then break; fi
  sleep 1
done
[[ "$code" == 401 && $("$bin" version) == "$new" ]]
systemctl is-active --quiet "$unit"
trap - EXIT
echo "VPSLens $old -> $new. Backup: $backup. Log in and verify history and agent reporting."
