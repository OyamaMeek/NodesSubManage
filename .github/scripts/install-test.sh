#!/usr/bin/env bash
set -euo pipefail
trap 'printf "安装回归测试失败（第 %d 行）。\n" "$LINENO" >&2' ERR

installer="$(dirname -- "${BASH_SOURCE[0]}")/../../install.sh"
bash -n "$installer"
[[ $(bash "$installer" --help) == *'sudo bash install.sh'* ]]

if [[ ${1:-} == --syntax-only ]]; then
  exit 0
fi

[[ $EUID == 0 ]]
[[ ! -e /etc/nodesub && ! -e /usr/local/bin/nodesub ]]
bash "$installer"
systemctl is-active --quiet nodesub.service
systemctl is-enabled --quiet nodesub.service
[[ $(stat -c '%a' /etc/nodesub/nodesub.env) == 600 ]]
[[ $(readlink /usr/local/bin/nsm) == /usr/local/bin/nodesub ]]
[[ $(/usr/local/bin/nsm --help) == *'nsm -manage'* ]]
[[ $(curl -fsS http://127.0.0.1:18989/healthz) == ok ]]

journalctl --sync
password=$(journalctl -u nodesub.service --no-pager -o cat |
  awk '/^Initial administrator token: / {print $NF}')
[[ ${#password} -ge 24 ]]
base=http://127.0.0.1:18989
[[ $(curl -fsS --user "admin:$password" --data-urlencode profile=default \
  --data-urlencode 'links=trojan://sample@192.0.2.34:443#InstallerTestNode' \
  -o /dev/null -w '%{http_code}' "$base/nodes") == 303 ]]
[[ $(curl -fsS --user "admin:$password" "$base/") == *InstallerTestNode* ]]

printf '# 保留现有来源文件内容\n' >> /etc/nodesub/nodes.txt
printf '    rules: routing.ini\n' >> /etc/nodesub/profiles.yaml
printf '%s\n' '[custom]' 'ruleset=DIRECT,[]FINAL' > /etc/nodesub/routing.ini
files=(/usr/local/bin/nodesub /etc/systemd/system/nodesub.service
  /etc/nodesub/profiles.yaml /etc/nodesub/nodes.txt /etc/nodesub/nodesub.env /etc/nodesub/routing.ini
  /var/lib/nodesub/settings.json /var/lib/nodesub/settings.json.admin.json)
checksums=$(sha256sum "${files[@]}")
systemctl stop nodesub.service
bash "$installer"
printf '%s\n' "$checksums" | sha256sum --check --status
systemctl is-active --quiet nodesub.service
systemctl is-enabled --quiet nodesub.service
[[ $(curl -fsS --user "admin:$password" "$base/") == *InstallerTestNode* ]]
token=$(awk -F= '$1 == "NODESUB_DEFAULT_TOKEN" {print $2}' /etc/nodesub/nodesub.env)
[[ $token =~ ^[[:xdigit:]]{64}$ ]]
[[ $(curl -fsS --user "admin:$password" "$base/download/default/clash") == *InstallerTestNode* ]]

if [[ $# == 0 ]]; then
  exit 0
fi

systemctl is-active --quiet nodesub-update.path
systemctl is-enabled --quiet nodesub-update.path
latest_checksum=$(sha256sum /usr/local/bin/nodesub)
settings_checksums=$(sha256sum "${files[@]:1}")
systemctl stop nodesub.service
install -m 0755 -- "$1" /usr/local/bin/nodesub
systemctl start nodesub.service
old_checksum=$(sha256sum /usr/local/bin/nodesub)
update_dir=/var/lib/nodesub-update
drop_in=/etc/systemd/system/nodesub.service.d/rollback-test.conf
wait_for_update() {
  local expected=$1 attempt state
  for ((attempt = 0; attempt < 420; attempt++)); do
    state=$(systemctl show --property=ActiveState --value nodesub-update.service)
    if [[ $state == inactive || $state == failed ]] && [[ ! -e /var/lib/nodesub/update.request ]]; then
      [[ $(cat "$update_dir/result") == "$expected" ]]
      return
    fi
    sleep 1
  done
  return 1
}

request_update() {
  local attempt page
  for ((attempt = 0; attempt < 20; attempt++)); do
    if page=$(curl -fsS --user "admin:$password" "$base/settings") && [[ $page == *'action="/settings/update"'* ]]; then
      [[ $(curl -fsS --user "admin:$password" --data '' -o /dev/null -w '%{http_code}' "$base/settings/update") == 303 ]]
      return
    fi
    sleep 1
  done
  return 1
}

install -d -- "$(dirname -- "$drop_in")"
install -m 0644 -- /usr/local/bin/nodesub "$update_dir/before-update"
printf '%s\n' '[Service]' "ExecStartPre=/usr/bin/cmp -s /usr/local/bin/nodesub $update_dir/before-update" > "$drop_in"
systemctl daemon-reload
request_update
wait_for_update rolled-back
printf '%s\n' "$old_checksum" | sha256sum --check --status
[[ $(curl -fsS --user "admin:$password" "$base/settings") == *'已恢复上一版'* ]]

rm -- "$drop_in" "$update_dir/before-update"
systemctl daemon-reload
request_update
wait_for_update updated
printf '%s\n' "$latest_checksum" "$settings_checksums" | sha256sum --check --status
[[ $(curl -fsS --user "admin:$password" "$base/") == *InstallerTestNode* ]]
systemctl start nodesub-update.service
[[ $(cat "$update_dir/result") == current ]]
