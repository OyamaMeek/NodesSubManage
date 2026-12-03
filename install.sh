#!/usr/bin/env bash
set -euo pipefail

repo=https://github.com/OyamaMeek/NodesSubManage
binary=/usr/local/bin/nodesub
service=nodesub.service
update_dir=/var/lib/nodesub-update
request_file=/var/lib/nodesub/update.request
version_pattern='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
download=(curl -q --fail --silent --show-error --location
  --proto '=https' --proto-redir '=https' --connect-timeout 10 --max-time 120 --max-filesize 67108864)

fail() {
  printf 'NodesSubManage：%s\n' "$*" >&2
  exit 1
}

install_file() (
  staged=$(mktemp -- "$3.XXXXXX")
  trap 'rm -f -- "$staged"' EXIT
  install -m "$1" -- "$2" "$staged"
  ln -T -- "$staged" "$3"
)

replace_file() (
  staged=$(mktemp -- "$3.XXXXXX")
  trap 'rm -f -- "$staged"' EXIT
  install -m "$1" -- "$2" "$staged"
  mv -fT -- "$staged" "$3"
)

release_tag() {
  local release tag
  release=$("${download[@]}" --head --output /dev/null --write-out '%{url_effective}' "$repo/releases/latest")
  tag=${release#"$repo/releases/tag/"}
  [[ $tag =~ $version_pattern ]] || fail '无法识别 GitHub 上的最新正式版本。'
  printf '%s\n' "$tag"
}

download_release_binary() {
  local tag=$1 dest=$2 checksum
  "${download[@]}" --output "$dest/$asset" "$repo/releases/download/$tag/$asset"
  "${download[@]}" --output "$dest/SHA256SUMS" "$repo/releases/download/$tag/SHA256SUMS"
  checksum=$(awk -v asset="$asset" '$2 == asset {print $1}' "$dest/SHA256SUMS")
  [[ $checksum =~ ^[[:xdigit:]]{64}$ ]] || fail "找不到 $asset 的唯一 SHA-256。"
  printf '%s  %s\n' "$checksum" "$dest/$asset" | sha256sum --check --status ||
    fail "$asset 的 SHA-256 校验未通过。"
}

prepare_system() {
  [[ $(uname -s) == Linux ]] || fail '需要使用 systemd 的 Linux。'
  [[ $EUID == 0 ]] || fail '请以 root 身份运行 sudo bash install.sh。'

  local arch cmd
  case "$(uname -m)" in
    x86_64) arch=amd64 ;;
    aarch64) arch=arm64 ;;
    *) fail "不支持的处理器架构 $(uname -m)。" ;;
  esac
  for cmd in curl flock openssl sha256sum systemctl; do
    command -v "$cmd" >/dev/null || fail "请先安装 $cmd。"
  done
  systemctl show --property=Version --value >/dev/null ||
    fail '无法连接到系统的 systemd。'
  asset="nodesub-linux-$arch"
}

install_updater() {
  local path_unit=nodesub-update.path service_unit=nodesub-update.service
  local helper=/usr/local/libexec/nodesub-install
  install -d -m 0755 -- "$update_dir" "$(dirname -- "$helper")"
  replace_file 0755 "${BASH_SOURCE[0]}" "$helper"
  printf '%s\n' '[Unit]' 'Description=Watch for NodesSubManage panel update requests' \
    '[Path]' "PathExists=$request_file" '[Install]' 'WantedBy=multi-user.target' > "$workdir/$path_unit"
  printf '%s\n' '[Unit]' 'Description=Install the latest NodesSubManage GitHub release' \
    'Wants=network-online.target' 'After=network-online.target' \
    '[Service]' 'Type=oneshot' "ExecStart=$helper --update" 'TimeoutStartSec=12min' \
    'PrivateTmp=true' 'ProtectHome=true' > "$workdir/$service_unit"
  replace_file 0644 "$workdir/$path_unit" "/etc/systemd/system/$path_unit"
  replace_file 0644 "$workdir/$service_unit" "/etc/systemd/system/$service_unit"
  systemctl daemon-reload
  systemctl enable --now "$path_unit"
  touch "$update_dir/ready"
}

run_update() (
  umask 022
  local stage=/usr/local/bin/.nodesub-update workdir='' result=failed tag installed
  local locked=false
  write_result() {
    local staged
    staged=$(mktemp -- "$update_dir/result.XXXXXX") &&
      printf '%s\n' "$result" > "$staged" && chmod 0644 -- "$staged" &&
      mv -fT -- "$staged" "$update_dir/result"
  }
  running_installed_binary() {
    local pid
    pid=$(systemctl --no-ask-password show --property=MainPID --value "$service") &&
      [[ $pid =~ ^[1-9][0-9]*$ && /proc/$pid/exe -ef $binary ]] &&
      [[ $(curl -q -fsS --noproxy '*' --max-time 1 http://127.0.0.1:18989/healthz 2>/dev/null) == ok ]]
  }
  restart_and_check() {
    local attempt
    timeout 100 systemctl --no-ask-password restart "$service" || return
    for ((attempt = 0; attempt < 20; attempt++)); do
      if running_installed_binary; then
        return 0
      fi
      sleep 1
    done
    return 1
  }
  restore_previous() {
    if [[ ! $binary -ef $stage/previous ]]; then
      if [[ ! $stage/restore -ef $stage/previous ]]; then
        ln -fT -- "$stage/previous" "$stage/restore" || return
      fi
      mv -fT -- "$stage/restore" "$binary" || return
    fi
    running_installed_binary || { systemctl --no-ask-password reset-failed "$service" && restart_and_check; }
  }
  finish_update() {
    trap - EXIT
    trap '' INT TERM
    if [[ $locked == true && -f $stage/previous && $result != updated ]]; then
      result=rollback-failed
      if restore_previous; then
        result=rolled-back
      else
        printf '无法恢复旧版服务，上一版程序保存在 %s。\n' "$stage/previous" >&2
      fi
    fi
    if [[ $locked == true && $result != rollback-failed ]]; then
      rm -rf -- "$stage"
    fi
    if [[ -n $workdir ]]; then
      rm -rf -- "$workdir"
    fi
    write_result
    rm -f -- "$request_file"
    printf 'NodesSubManage update result: %s\n' "$result"
    case "$result" in
      current|newer|updated) exit 0 ;;
      *) exit 1 ;;
    esac
  }

  trap finish_update EXIT
  trap 'exit 1' INT TERM
  prepare_system
  exec 9>/run/nodesub-install.lock
  flock -n 9 || fail '另一个 NodesSubManage 安装或更新正在运行。'
  locked=true
  [[ ! -f $stage/previous ]] || fail '检测到上次更新中断，正在恢复原版本。'
  [[ -f $binary && ! -L $binary && -O $binary ]] || fail '程序必须是 root 所有的常规文件。'
  running_installed_binary || fail '本机 systemd 服务当前没有运行已安装的程序。'
  tag=$(release_tag)
  installed=$("$binary" version 2>/dev/null) || installed=''
  if [[ $installed == "$tag" ]]; then
    result=current
    return
  fi
  if [[ $installed =~ $version_pattern && $(printf '%s\n' "$tag" "$installed" | sort -V | tail -n 1) == "$installed" ]]; then
    result=newer
    return
  fi

  workdir=$(mktemp -d /run/nodesub-update.XXXXXX)
  download_release_binary "$tag" "$workdir"
  if cmp -s -- "$workdir/$asset" "$binary"; then
    result=current
    return
  fi
  install -d -m 0700 -- "$stage"
  install -m 0755 -- "$workdir/$asset" "$stage/candidate"
  ln -T -- "$binary" "$stage/previous"
  sync -f -- "$stage"
  mv -fT -- "$stage/candidate" "$binary"
  restart_and_check || fail '新版本未通过健康检查，正在恢复原版本。'
  result=updated
)

main() (
  if [[ ${1:-} == --help || ${1:-} == -h ]]; then
    printf '%s\n' '用法：sudo bash install.sh' '为 Linux amd64/arm64 安装并启动 NodesSubManage systemd 服务。'
    return
  fi
  if [[ $# == 1 && $1 == --update ]]; then
    [[ $EUID == 0 ]] || fail '更新服务需要以 root 身份运行。'
    run_update
    return
  fi
  [[ $# == 0 ]] || fail '请使用 bash install.sh --help 查看用法。'
  [[ -f ${BASH_SOURCE[0]:-} ]] || fail '请将安装脚本保存为文件后运行。'
  prepare_system

  umask 022
  exec 9>/run/nodesub-install.lock
  flock -n 9 || fail '另一个 NodesSubManage 安装或更新正在运行。'
  workdir=$(mktemp -d /run/nodesub-install.XXXXXX)
  trap 'rm -rf -- "$workdir"' EXIT

  local menu=/usr/local/bin/nsm config_dir=/etc/nodesub
  local unit=/etc/systemd/system/nodesub.service fragment tag token
  local profile="$config_dir/profiles.yaml" nodes="$config_dir/nodes.txt" env_file="$config_dir/nodesub.env"

  if [[ -e $binary || -L $binary ]]; then
    [[ -f $binary && -x $binary ]] || fail "$binary 已存在，且无法作为可执行文件使用。"
  fi
  if [[ -e $menu || -L $menu ]]; then
    [[ $menu -ef $binary || ( -L $menu && $(readlink -m -- "$menu") == "$binary" ) ]] ||
      fail "$menu 已被占用，请检查该路径后再运行。"
  fi
  fragment=$(systemctl show --property=FragmentPath --value "$service")
  if [[ ! -e $binary || ( -z $fragment && ! -e $unit && ! -L $unit ) ]]; then
    tag=$(release_tag)
    if [[ ! -e $binary ]]; then
      download_release_binary "$tag" "$workdir"
    fi
    if [[ -z $fragment && ! -e $unit && ! -L $unit ]]; then
      "${download[@]}" --output "$workdir/$service" \
        "https://raw.githubusercontent.com/OyamaMeek/NodesSubManage/$tag/deploy/$service"
    fi
  fi

  mkdir -p -- "$(dirname -- "$binary")" "$(dirname -- "$unit")" "$config_dir"
  if [[ ! -e $profile && ! -L $profile ]]; then
    if [[ ! -e $env_file && ! -L $env_file ]]; then
      token=$(openssl rand -hex 32)
      (umask 077; printf 'NODESUB_DEFAULT_TOKEN=%s\n' "$token" > "$workdir/nodesub.env")
      install_file 0600 "$workdir/nodesub.env" "$env_file"
    fi
    if [[ ! -e $nodes && ! -L $nodes ]]; then
      printf '%s\n' '# 可选：每行填写一个节点分享链接。' > "$workdir/nodes.txt"
      install_file 0644 "$workdir/nodes.txt" "$nodes"
    fi
    printf '%s\n' 'profiles:' '  default:' '    sources:' '      - file: nodes.txt' \
      '    token_env: NODESUB_DEFAULT_TOKEN' > "$workdir/profiles.yaml"
    install_file 0644 "$workdir/profiles.yaml" "$profile"
  fi
  if [[ -f $workdir/$asset ]]; then
    install_file 0755 "$workdir/$asset" "$binary"
  fi
  if [[ ! -e $menu && ! -L $menu ]]; then
    ln -sT -- "$binary" "$menu"
  fi
  if [[ -f $workdir/$service ]]; then
    install_file 0644 "$workdir/$service" "$unit"
  fi

  systemctl daemon-reload
  local was_running=false attempt
  if systemctl is-active --quiet "$service"; then
    was_running=true
  fi
  systemctl start "$service" || fail "服务启动失败，请运行 journalctl -u $service -n 50 查看日志。"
  for ((attempt = 0; attempt < 20; attempt++)); do
    if [[ $(curl -q -fsS --noproxy '*' --max-time 1 http://127.0.0.1:18989/healthz 2>/dev/null) == ok ]] &&
      systemctl is-active --quiet "$service"; then
      systemctl enable "$service"
      install_updater
      printf '%s\n' 'NodesSubManage 已启动并设置为开机启动。' \
        '管理地址：http://127.0.0.1:18989/' \
        '首次登录用户名：admin' \
        "查看初始密码：sudo journalctl -u $service -g 'Initial administrator token:'" \
        '终端管理：sudo nsm -manage'
      return
    fi
    sleep 1
  done
  if [[ $was_running == false ]]; then
    systemctl stop "$service" || printf '停止 %s 失败。\n' "$service" >&2
  fi
  fail "健康检查未通过，请运行 journalctl -u $service -n 50 查看日志。"
)

main "$@"
