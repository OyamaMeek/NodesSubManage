#!/usr/bin/env bash
set -euo pipefail

fail() {
  printf '安装失败：%s\n' "$*" >&2
  exit 1
}

install_file() (
  staged=$(mktemp -- "$3.XXXXXX")
  trap 'rm -f -- "$staged"' EXIT
  install -m "$1" -- "$2" "$staged"
  ln -T -- "$staged" "$3"
)

main() (
  if [[ ${1:-} == --help || ${1:-} == -h ]]; then
    printf '%s\n' '用法：sudo bash install.sh' '为 Linux amd64/arm64 安装并启动 NodesSubManage systemd 服务。'
    return
  fi
  [[ $# == 0 ]] || fail '请使用 bash install.sh --help 查看用法。'
  [[ $(uname -s) == Linux ]] || fail '需要使用 systemd 的 Linux。'
  [[ $EUID == 0 ]] || fail '请以 root 身份运行 sudo bash install.sh。'

  local arch cmd fragment release tag checksum token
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

  umask 022
  exec 9>/run/nodesub-install.lock
  flock -n 9 || fail '另一个 NodesSubManage 安装正在运行。'
  workdir=$(mktemp -d /run/nodesub-install.XXXXXX)
  trap 'rm -rf -- "$workdir"' EXIT

  local binary=/usr/local/bin/nodesub menu=/usr/local/bin/nsm config_dir=/etc/nodesub
  local unit=/etc/systemd/system/nodesub.service service=nodesub.service
  local profile="$config_dir/profiles.yaml" nodes="$config_dir/nodes.txt" env_file="$config_dir/nodesub.env"
  local repo=https://github.com/OyamaMeek/NodesSubManage asset="nodesub-linux-$arch"
  local -a download=(curl -q --fail --silent --show-error --location
    --proto '=https' --proto-redir '=https' --connect-timeout 10 --max-time 120)

  if [[ -e $binary || -L $binary ]]; then
    [[ -f $binary && -x $binary ]] || fail "$binary 已存在，且无法作为可执行文件使用。"
  fi
  if [[ -e $menu || -L $menu ]]; then
    [[ $menu -ef $binary || ( -L $menu && $(readlink -m -- "$menu") == "$binary" ) ]] ||
      fail "$menu 已被占用，请检查该路径后再运行。"
  fi
  fragment=$(systemctl show --property=FragmentPath --value "$service")
  if [[ ! -e $binary || ( -z $fragment && ! -e $unit && ! -L $unit ) ]]; then
    release=$("${download[@]}" --head --output /dev/null --write-out '%{url_effective}' "$repo/releases/latest")
    tag=${release#"$repo/releases/tag/"}
    [[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail '无法识别 GitHub 上的最新正式版本。'
    if [[ ! -e $binary ]]; then
      "${download[@]}" --output "$workdir/$asset" "$repo/releases/download/$tag/$asset"
      "${download[@]}" --output "$workdir/SHA256SUMS" "$repo/releases/download/$tag/SHA256SUMS"
      checksum=$(awk -v asset="$asset" '$2 == asset {print $1}' "$workdir/SHA256SUMS")
      [[ $checksum =~ ^[[:xdigit:]]{64}$ ]] || fail "找不到 $asset 的唯一 SHA-256。"
      printf '%s  %s\n' "$checksum" "$workdir/$asset" | sha256sum --check --status ||
        fail "$asset 的 SHA-256 校验未通过。"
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
