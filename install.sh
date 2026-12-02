#!/usr/bin/env bash
# Star Panel — One-Click Installer (Go Single Binary)
# Supports: Linux (Arch / Debian / Ubuntu / RHEL / Rocky / Alma / Fedora / openSUSE) & macOS
# Features:
#   - Interactive bilingual UI (简体中文 / English)
#   - Sudo confirmation: asks whether to install in root mode (/opt) or fall back to user home
#   - Root user -> /opt/star-panel ; Non-root user -> ~/star-panel (portable <dir>/data)
#   - System-level systemd service only (auto-configured under sudo/root; prints sudo commands otherwise;
#     auto-renames to <username>-starpanel.service when star-panel.service is already owned by another user)
#   - Full proxy env var support (HTTP_PROXY, HTTPS_PROXY, ALL_PROXY, NO_PROXY + GITHUB_PROXY)

set -euo pipefail

REPO="${STAR_PANEL_REPO:-staredge-studio/star-panel}"
VERSION="${STAR_PANEL_VERSION:-latest}"
LANG_CHOICE="${STAR_PANEL_LANG:-}"
PORT="${STAR_PANEL_PORT:-8090}"
HOST="${STAR_PANEL_HOST:-0.0.0.0}"
GH_PROXY="${GITHUB_PROXY:-${STAR_PANEL_GH_PROXY:-}}"
CUSTOM_INSTALL_DIR="${STAR_PANEL_INSTALL_DIR:-}"
SYSTEMD_DIR="${STAR_PANEL_SYSTEMD_DIR:-/etc/systemd/system}"
LOCAL_BINARY=""
ROOT_MODE_FLAG="${STAR_PANEL_ROOT_MODE:-}"
INSTALL_SERVICE_FLAG="${STAR_PANEL_INSTALL_SERVICE:-}"
UNINSTALL_MODE=0
NON_INTERACTIVE=0

# Normalize & export proxy environment variables across uppercase/lowercase tools
sync_proxy_env() {
  local hp="${HTTP_PROXY:-${http_proxy:-}}"
  local hsp="${HTTPS_PROXY:-${https_proxy:-}}"
  local ap="${ALL_PROXY:-${all_proxy:-}}"
  local np="${NO_PROXY:-${no_proxy:-}}"

  if [ -n "$hp" ]; then
    export HTTP_PROXY="$hp" http_proxy="$hp"
  fi
  if [ -n "$hsp" ]; then
    export HTTPS_PROXY="$hsp" https_proxy="$hsp"
  fi
  if [ -n "$ap" ]; then
    export ALL_PROXY="$ap" all_proxy="$ap"
  fi
  if [ -n "$np" ]; then
    export NO_PROXY="$np" no_proxy="$np"
  fi
}

# CLI argument parsing
while [ $# -gt 0 ]; do
  case "$1" in
    --lang)
      LANG_CHOICE="${2:-}"; shift 2 ;;
    --repo)
      REPO="${2:-}"; shift 2 ;;
    --version)
      VERSION="${2:-}"; shift 2 ;;
    --port)
      PORT="${2:-}"; shift 2 ;;
    --host)
      HOST="${2:-}"; shift 2 ;;
    --dir|--install-dir)
      CUSTOM_INSTALL_DIR="${2:-}"; shift 2 ;;
    --proxy)
      export HTTPS_PROXY="${2:-}" https_proxy="${2:-}" HTTP_PROXY="${2:-}" http_proxy="${2:-}"
      shift 2 ;;
    --gh-proxy)
      GH_PROXY="${2:-}"; shift 2 ;;
    --binary)
      LOCAL_BINARY="${2:-}"; shift 2 ;;
    --root)
      ROOT_MODE_FLAG="yes"; shift ;;
    --user)
      ROOT_MODE_FLAG="no"; shift ;;
    --no-service)
      INSTALL_SERVICE_FLAG="no"; shift ;;
    --uninstall)
      UNINSTALL_MODE=1; shift ;;
    -y|--yes)
      NON_INTERACTIVE=1; shift ;;
    -h|--help)
      cat <<'EOF'
Star Panel Installer / 安装脚本

Usage / 用法:
  bash install.sh [options]

Options / 选项:
  --lang zh|en          Language / 界面语言 (default: interactive prompt)
  --repo owner/repo     GitHub repository (default: staredge-studio/star-panel)
  --version vX.Y.Z      Version tag to install (default: latest)
  --port PORT           Listening port (default: 8090)
  --host HOST           Bind host (default: 0.0.0.0)
  --dir PATH            Custom install directory
  --proxy URL           HTTP/HTTPS/SOCKS proxy URL (also honors HTTP_PROXY/HTTPS_PROXY/ALL_PROXY)
  --gh-proxy URL        GitHub download mirror prefix (also honors GITHUB_PROXY)
  --binary PATH         Install from a local star-panel binary instead of downloading
  --root                Confirm root mode (/opt/star-panel) without prompt when run with sudo
  --user                Force user home install without prompt when run with sudo
  --no-service          Skip systemd service creation
  --uninstall           Uninstall Star Panel
  -y, --yes             Non-interactive mode (accept defaults)
EOF
      exit 0 ;;
    *)
      echo "Unknown option: $1" >&2; exit 1 ;;
  esac
done

sync_proxy_env

# Check whether /dev/tty is actually openable (device permissions alone are 0666 even without a ctty)
has_dev_tty() {
  (exec </dev/tty >/dev/tty) 2>/dev/null
}

# Safe interactive prompt reading from stdin TTY or /dev/tty (for `curl ... | bash`)
ask_input() {
  local prompt="$1"
  local default_val="${2:-}"
  local ans=""
  if [ "$NON_INTERACTIVE" -eq 1 ]; then
    echo "$default_val"
    return 0
  fi
  if [ -t 0 ]; then
    printf "%s" "$prompt" >&2
    IFS= read -r ans || true
  elif has_dev_tty; then
    printf "%s" "$prompt" >/dev/tty
    IFS= read -r ans </dev/tty || true
  fi
  if [ -z "$ans" ]; then
    echo "$default_val"
  else
    echo "$ans"
  fi
}

# Step 1: Language Selection (简体中文 / English)
choose_language() {
  local norm
  norm="$(printf '%s' "$LANG_CHOICE" | tr '[:upper:]' '[:lower:]')"
  if [ "$norm" = "zh" ] || [ "$norm" = "zh-cn" ] || [ "$norm" = "cn" ] || [ "$norm" = "1" ]; then
    UI_LANG="zh"
    return
  elif [ "$norm" = "en" ] || [ "$norm" = "en-us" ] || [ "$norm" = "2" ]; then
    UI_LANG="en"
    return
  fi

  if [ "$NON_INTERACTIVE" -eq 1 ]; then
    UI_LANG="zh"
    return
  fi

  if [ -t 1 ]; then
    echo ""
    echo "=============================================="
    echo "   ✦ Star Panel Installer / 一键安装程序"
    echo "=============================================="
    echo "  请选择语言 / Please select language:"
    echo "    1) 简体中文 (默认 / Default)"
    echo "    2) English"
    echo ""
  elif has_dev_tty; then
    {
      echo ""
      echo "=============================================="
      echo "   ✦ Star Panel Installer / 一键安装程序"
      echo "=============================================="
      echo "  请选择语言 / Please select language:"
      echo "    1) 简体中文 (默认 / Default)"
      echo "    2) English"
      echo ""
    } >/dev/tty
  else
    echo ""
    echo "=============================================="
    echo "   ✦ Star Panel Installer / 一键安装程序"
    echo "=============================================="
    echo "  请选择语言 / Please select language:"
    echo "    1) 简体中文 (默认 / Default)"
    echo "    2) English"
    echo ""
  fi

  local choice
  choice="$(ask_input "请输入选项 / Enter choice [1/2] (default 1): " "1")"
  case "$choice" in
    2|en|EN|english|English) UI_LANG="en" ;;
    *) UI_LANG="zh" ;;
  esac
}

choose_language

# Bilingual message catalog
t() {
  local key="$1"
  if [ "$UI_LANG" = "en" ]; then
    case "$key" in
      banner) echo "✦ Star Panel One-Click Installer" ;;
      proxy_detected) echo "Proxy environment detected:" ;;
      gh_proxy_detected) echo "GitHub download proxy prefix:" ;;
      sudo_prompt) echo "Detected running via sudo (original user: ${SUDO_USER}). Confirm installing in root mode to /opt/star-panel? [y/N]: " ;;
      sudo_chose_root) echo "Confirmed root mode: installing into /opt/star-panel (system service)." ;;
      sudo_chose_user) echo "Declined root mode: installing into user directory (${INSTALL_DIR}) owned by ${TARGET_USER} with a system-level systemd service." ;;
      direct_root) echo "Running as root: installing into /opt/star-panel." ;;
      non_root_user) echo "Running as non-root user (${TARGET_USER}): installing into user directory (${INSTALL_DIR})." ;;
      dir_prompt) echo "Install directory [${INSTALL_DIR}]: " ;;
      port_prompt) echo "Listening port [${PORT}]: " ;;
      detected_platform) echo "Detected platform:" ;;
      unsupported_platform) echo "Unsupported OS or architecture:" ;;
      need_downloader) echo "Error: neither curl nor wget is installed." ;;
      fetching_latest) echo "Fetching latest release version from GitHub (${REPO})..." ;;
      latest_failed) echo "Failed to query latest GitHub release. Check network/proxy or specify --version vX.Y.Z." ;;
      downloading) echo "Downloading Star Panel ${VERSION}..." ;;
      verifying_sha) echo "Verifying SHA256 checksum..." ;;
      sha_ok) echo "SHA256 checksum verified." ;;
      sha_mismatch) echo "ERROR: SHA256 checksum mismatch! Aborting installation." ;;
      sha_skip) echo "Warning: checksums.txt unavailable or checksum tool missing; skipping checksum verification." ;;
      installing_files) echo "Installing binary to ${INSTALL_DIR} (data directory: ${DATA_DIR})..." ;;
      using_local_bin) echo "Installing from local binary: ${LOCAL_BINARY}" ;;
      svc_conflict_notice) echo "Detected existing star-panel.service used by another user/instance (${EXISTING_SVC_OWNER}); using ${SVC_NAME} instead." ;;
      systemd_installed_sys) echo "System service configured and started: ${SVC_NAME} (run as: ${TARGET_USER})" ;;
      systemd_manual_hint) echo "Not running with sudo (user-level systemd services are not used). Run the following commands to configure the system-level service (${SVC_NAME}):" ;;
      install_done) echo "Star Panel installed successfully!" ;;
      summary_dir) echo "Install directory:" ;;
      summary_data) echo "Data directory:" ;;
      summary_svc) echo "System service:" ;;
      summary_url) echo "Access URL:" ;;
      summary_cmd) echo "Manual start:" ;;
      summary_reset) echo "Auth recovery:" ;;
      uninstall_start) echo "Uninstalling Star Panel from ${INSTALL_DIR}..." ;;
      uninstall_svc_removed) echo "Removed system service: ${SVC_NAME}" ;;
      uninstall_svc_manual) echo "Detected system service ${SVC_NAME} (${UNIT_PATH}). Remove it with sudo:" ;;
      uninstall_data_prompt) echo "Also remove data directory (${DATA_DIR}) including database and settings? [y/N]: " ;;
      uninstall_done) echo "Star Panel has been uninstalled." ;;
      *) echo "$key" ;;
    esac
  else
    case "$key" in
      banner) echo "✦ Star Panel 一键安装程序" ;;
      proxy_detected) echo "检测到代理环境变量：" ;;
      gh_proxy_detected) echo "检测到 GitHub 下载代理前缀：" ;;
      sudo_prompt) echo "检测到当前正在以 sudo 运行（原用户：${SUDO_USER}），是否确认以 root 模式安装（存于 /opt/star-panel）？[y/N]: " ;;
      sudo_chose_root) echo "已确认 root 模式：将安装至 /opt/star-panel 并配置系统级服务。" ;;
      sudo_chose_user) echo "未启用 root 模式：将安装至用户目录（${INSTALL_DIR}），归属用户 ${TARGET_USER}，并自动配置系统级 systemd 服务。" ;;
      direct_root) echo "当前为 root 用户：将安装至 /opt/star-panel。" ;;
      non_root_user) echo "当前为普通用户（${TARGET_USER}）：将安装至用户文件夹（${INSTALL_DIR}）。" ;;
      dir_prompt) echo "安装目录（直接回车使用默认 ${INSTALL_DIR}）: " ;;
      port_prompt) echo "监听端口（直接回车使用默认 ${PORT}）: " ;;
      detected_platform) echo "检测到系统平台：" ;;
      unsupported_platform) echo "暂不支持该操作系统或架构：" ;;
      need_downloader) echo "错误：系统未安装 curl 或 wget，无法下载安装包。" ;;
      fetching_latest) echo "正在从 GitHub（${REPO}）获取最新版本..." ;;
      latest_failed) echo "获取最新版本失败，请检查网络或代理环境变量，或通过 --version vX.Y.Z 指定版本。" ;;
      downloading) echo "正在下载 Star Panel ${VERSION}..." ;;
      verifying_sha) echo "正在校验 SHA256 哈希值..." ;;
      sha_ok) echo "SHA256 校验通过。" ;;
      sha_mismatch) echo "错误：SHA256 校验失败，安装包可能已损坏，已终止安装。" ;;
      sha_skip) echo "提示：未获取到 checksums.txt 或缺少校验工具，跳过哈希校验。" ;;
      installing_files) echo "正在安装程序至 ${INSTALL_DIR}（数据目录：${DATA_DIR}）..." ;;
      using_local_bin) echo "使用本地二进制安装：${LOCAL_BINARY}" ;;
      svc_conflict_notice) echo "检测到 star-panel.service 已被其他用户或实例占用（${EXISTING_SVC_OWNER}），自动改用服务名：${SVC_NAME}" ;;
      systemd_installed_sys) echo "已自动配置并启动系统级服务：${SVC_NAME}（运行用户：${TARGET_USER}）" ;;
      systemd_manual_hint) echo "当前未使用 sudo 运行（不再配置用户级服务）。如需配置系统级后台服务（${SVC_NAME}），请手动执行以下命令：" ;;
      install_done) echo "Star Panel 安装完成！" ;;
      summary_dir) echo "程序目录：" ;;
      summary_data) echo "数据目录：" ;;
      summary_svc) echo "系统服务：" ;;
      summary_url) echo "访问地址：" ;;
      summary_cmd) echo "手动启动：" ;;
      summary_reset) echo "登录恢复：" ;;
      uninstall_start) echo "正在卸载 ${INSTALL_DIR} 中的 Star Panel..." ;;
      uninstall_svc_removed) echo "已移除系统级服务：${SVC_NAME}" ;;
      uninstall_svc_manual) echo "检测到系统级服务 ${SVC_NAME}（${UNIT_PATH}），请使用 sudo 执行以下命令手动移除：" ;;
      uninstall_data_prompt) echo "是否同时删除数据目录（${DATA_DIR}，包含账号与设置）？[y/N]: " ;;
      uninstall_done) echo "Star Panel 卸载完成。" ;;
      *) echo "$key" ;;
    esac
  fi
}

info() { printf "\033[1;34m==>\033[0m %s\n" "$*"; }
ok()   { printf "\033[1;32m ✓ \033[0m %s\n" "$*"; }
warn() { printf "\033[1;33m ! \033[0m %s\n" "$*"; }
err()  { printf "\033[1;31m ✗ \033[0m %s\n" "$*" >&2; }

# Resolve home directory for a given username safely
resolve_user_home() {
  local uname="$1"
  local h=""
  if command -v getent >/dev/null 2>&1; then
    h="$(getent passwd "$uname" | cut -d: -f6 || true)"
  fi
  if [ -z "$h" ] && command -v dscl >/dev/null 2>&1; then
    h="$(dscl . -read "/Users/$uname" NFSHomeDirectory 2>/dev/null | awk '{print $2}' || true)"
  fi
  if [ -z "$h" ]; then
    h="$(eval echo "~$uname" 2>/dev/null || echo "/home/$uname")"
  fi
  echo "$h"
}

resolve_user_group() {
  local uname="$1"
  id -gn "$uname" 2>/dev/null || echo "$uname"
}

unit_owner_user() {
  local ufile="$1"
  local u
  u="$(awk -F= '/^[[:space:]]*User[[:space:]]*=/{sub(/^[[:space:]]+/, "", $2); sub(/[[:space:]]+$/, "", $2); print $2; exit}' "$ufile" 2>/dev/null || true)"
  if [ -z "$u" ]; then
    echo "root"
  else
    echo "$u"
  fi
}

unit_exec_start() {
  local ufile="$1"
  awk -F= '/^[[:space:]]*ExecStart[[:space:]]*=/{sub(/^[[:space:]]+/, "", $2); sub(/[[:space:]]+$/, "", $2); split($2, a, /[[:space:]]+/); print a[1]; exit}' "$ufile" 2>/dev/null || true
}

# Resolve system-level systemd service name:
#   - Default: star-panel.service
#   - If star-panel.service already exists for another user/instance, switch to <username>-starpanel.service
resolve_service_name() {
  local safe_user alt_name default_name default_path alt_path existing_owner existing_exec
  safe_user="$(printf '%s' "$TARGET_USER" | tr -c '[:alnum:]_.-' '-' | sed -E 's/^-+//; s/-+$//')"
  [ -z "$safe_user" ] && safe_user="user"
  default_name="star-panel.service"
  alt_name="${safe_user}-starpanel.service"
  default_path="${SYSTEMD_DIR}/${default_name}"
  alt_path="${SYSTEMD_DIR}/${alt_name}"

  SVC_CONFLICT=0
  EXISTING_SVC_OWNER=""

  # If this user already has a dedicated <username>-starpanel.service, reuse it on upgrade/uninstall
  if [ -f "$alt_path" ]; then
    if [ -r "$alt_path" ]; then
      existing_owner="$(unit_owner_user "$alt_path")"
      existing_exec="$(unit_exec_start "$alt_path")"
      if [ "$existing_owner" = "$TARGET_USER" ] || [ "$existing_exec" = "${INSTALL_DIR}/star-panel" ]; then
        SVC_NAME="$alt_name"
        UNIT_PATH="$alt_path"
        return 0
      fi
    else
      SVC_NAME="$alt_name"
      UNIT_PATH="$alt_path"
      return 0
    fi
  fi

  # Otherwise check whether star-panel.service is free or owned by the same user
  if [ ! -e "$default_path" ]; then
    SVC_NAME="$default_name"
    UNIT_PATH="$default_path"
    return 0
  fi

  if [ ! -r "$default_path" ]; then
    SVC_CONFLICT=1
    EXISTING_SVC_OWNER="unknown"
    SVC_NAME="$alt_name"
    UNIT_PATH="$alt_path"
    return 0
  fi

  existing_owner="$(unit_owner_user "$default_path")"
  existing_exec="$(unit_exec_start "$default_path")"

  if [ "$existing_owner" = "$TARGET_USER" ]; then
    if [ -z "$existing_exec" ] || [[ "$existing_exec" == *star-panel* ]]; then
      SVC_NAME="$default_name"
      UNIT_PATH="$default_path"
      return 0
    fi
  fi

  SVC_CONFLICT=1
  EXISTING_SVC_OWNER="$existing_owner"
  SVC_NAME="$alt_name"
  UNIT_PATH="$alt_path"
}

render_systemd_unit() {
  if [ "$INSTALL_MODE" = "root" ]; then
    cat <<EOF
[Unit]
Description=Star Panel Server Management Console
Documentation=https://github.com/${REPO}
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=${INSTALL_DIR}
Environment=STAR_PANEL_HOST=${HOST}
Environment=STAR_PANEL_PORT=${PORT}
Environment=STAR_PANEL_DATA_DIR=${DATA_DIR}
ExecStart=${INSTALL_DIR}/star-panel
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF
  else
    cat <<EOF
[Unit]
Description=Star Panel Server Management Console (${TARGET_USER})
Documentation=https://github.com/${REPO}
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${TARGET_USER}
Group=${TARGET_GROUP}
WorkingDirectory=${INSTALL_DIR}
Environment=HOME=${TARGET_HOME}
Environment=STAR_PANEL_HOST=${HOST}
Environment=STAR_PANEL_PORT=${PORT}
Environment=STAR_PANEL_DATA_DIR=${DATA_DIR}
ExecStart=${INSTALL_DIR}/star-panel
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF
  fi
}

echo ""
info "$(t banner)"

# Print detected proxy settings so user has clear feedback
proxy_summary=""
[ -n "${HTTPS_PROXY:-}" ] && proxy_summary="${proxy_summary}HTTPS_PROXY=${HTTPS_PROXY} "
[ -n "${HTTP_PROXY:-}" ] && proxy_summary="${proxy_summary}HTTP_PROXY=${HTTP_PROXY} "
[ -n "${ALL_PROXY:-}" ] && proxy_summary="${proxy_summary}ALL_PROXY=${ALL_PROXY} "
if [ -n "$proxy_summary" ]; then
  info "$(t proxy_detected) ${proxy_summary}"
fi
if [ -n "$GH_PROXY" ]; then
  info "$(t gh_proxy_detected) ${GH_PROXY}"
fi

# Step 2: Determine Install Mode & Target Directory (sudo / root / non-root rules)
INSTALL_MODE="user"
TARGET_USER="$(id -un)"
TARGET_GROUP="$(id -gn)"
TARGET_HOME="$HOME"
IS_SUDO_RUN=0

if [ "$(id -u)" -eq 0 ] && [ -n "${SUDO_USER:-}" ] && [ "$SUDO_USER" != "root" ]; then
  IS_SUDO_RUN=1
  SUDO_HOME="$(resolve_user_home "$SUDO_USER")"
  ans="$ROOT_MODE_FLAG"
  if [ -z "$ans" ]; then
    ans="$(ask_input "$(t sudo_prompt)" "n")"
  fi
  case "$ans" in
    y|Y|yes|YES|true|1)
      INSTALL_MODE="root"
      TARGET_USER="root"
      TARGET_GROUP="$(resolve_user_group root)"
      TARGET_HOME="/root"
      INSTALL_DIR="${CUSTOM_INSTALL_DIR:-/opt/star-panel}"
      info "$(t sudo_chose_root)"
      ;;
    *)
      INSTALL_MODE="user"
      TARGET_USER="$SUDO_USER"
      TARGET_GROUP="$(resolve_user_group "$SUDO_USER")"
      TARGET_HOME="$SUDO_HOME"
      INSTALL_DIR="${CUSTOM_INSTALL_DIR:-${TARGET_HOME}/star-panel}"
      info "$(t sudo_chose_user)"
      ;;
  esac
elif [ "$(id -u)" -eq 0 ]; then
  INSTALL_MODE="root"
  TARGET_USER="root"
  TARGET_GROUP="$(resolve_user_group root)"
  TARGET_HOME="/root"
  INSTALL_DIR="${CUSTOM_INSTALL_DIR:-/opt/star-panel}"
  info "$(t direct_root)"
else
  INSTALL_MODE="user"
  TARGET_USER="$(id -un)"
  TARGET_GROUP="$(id -gn)"
  TARGET_HOME="$HOME"
  INSTALL_DIR="${CUSTOM_INSTALL_DIR:-${TARGET_HOME}/star-panel}"
  info "$(t non_root_user)"
fi

if [ -z "$CUSTOM_INSTALL_DIR" ] && [ "$UNINSTALL_MODE" -eq 0 ]; then
  user_dir="$(ask_input "$(t dir_prompt)" "$INSTALL_DIR")"
  if [ -n "$user_dir" ]; then
    INSTALL_DIR="${user_dir/#\~/$TARGET_HOME}"
  fi
fi

DATA_DIR="${INSTALL_DIR}/data"
resolve_service_name

# Handle Uninstall
if [ "$UNINSTALL_MODE" -eq 1 ]; then
  info "$(t uninstall_start)"
  if [ -f "$UNIT_PATH" ]; then
    unit_matches=0
    if [ -r "$UNIT_PATH" ]; then
      u_owner="$(unit_owner_user "$UNIT_PATH")"
      u_exec="$(unit_exec_start "$UNIT_PATH")"
      if [ "$u_owner" = "$TARGET_USER" ] || [ "$u_exec" = "${INSTALL_DIR}/star-panel" ]; then
        unit_matches=1
      fi
    fi
    if [ "$unit_matches" -eq 1 ]; then
      if [ "$(id -u)" -eq 0 ]; then
        if [ "$SYSTEMD_DIR" = "/etc/systemd/system" ] && command -v systemctl >/dev/null 2>&1; then
          systemctl disable --now "$SVC_NAME" 2>/dev/null || true
        fi
        rm -f "$UNIT_PATH"
        if [ "$SYSTEMD_DIR" = "/etc/systemd/system" ] && command -v systemctl >/dev/null 2>&1; then
          systemctl daemon-reload 2>/dev/null || true
        fi
        ok "$(t uninstall_svc_removed)"
      else
        warn "$(t uninstall_svc_manual)"
        echo "  sudo systemctl disable --now ${SVC_NAME} && sudo rm -f ${UNIT_PATH} && sudo systemctl daemon-reload"
      fi
    fi
  fi
  rm -f "${INSTALL_DIR}/star-panel"
  if [ -d "$DATA_DIR" ]; then
    rm_data="$(ask_input "$(t uninstall_data_prompt)" "n")"
    case "$rm_data" in
      y|Y|yes|YES) rm -rf "$INSTALL_DIR" ;;
      *) ;;
    esac
  else
    rmdir "$INSTALL_DIR" 2>/dev/null || true
  fi
  ok "$(t uninstall_done)"
  exit 0
fi

# Step 3: Detect OS & Arch
RAW_OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
RAW_ARCH="$(uname -m)"
case "$RAW_OS" in
  linux)  OS_NAME="linux" ;;
  darwin) OS_NAME="darwin" ;;
  *) err "$(t unsupported_platform) ${RAW_OS}/${RAW_ARCH}"; exit 1 ;;
esac
case "$RAW_ARCH" in
  x86_64|amd64)  ARCH_NAME="amd64" ;;
  aarch64|arm64) ARCH_NAME="arm64" ;;
  armv7l|armv7)  ARCH_NAME="armv7" ;;
  *) err "$(t unsupported_platform) ${RAW_OS}/${RAW_ARCH}"; exit 1 ;;
esac
info "$(t detected_platform) ${OS_NAME}/${ARCH_NAME}"

# HTTP downloader respecting proxy environment variables
http_get() {
  local url="$1"
  local out_file="$2"
  if command -v curl >/dev/null 2>&1; then
    if [ -n "$out_file" ]; then
      curl -fsSL --retry 3 --connect-timeout 15 -o "$out_file" "$url"
    else
      curl -fsSL --retry 3 --connect-timeout 15 "$url"
    fi
  elif command -v wget >/dev/null 2>&1; then
    local wget_args=(-q --tries=3 --timeout=15)
    if [ -n "${HTTPS_PROXY:-${HTTP_PROXY:-${ALL_PROXY:-}}}" ]; then
      wget_args+=(-e use_proxy=yes)
    fi
    if [ -n "$out_file" ]; then
      wget "${wget_args[@]}" -O "$out_file" "$url"
    else
      wget "${wget_args[@]}" -O - "$url"
    fi
  else
    err "$(t need_downloader)"
    exit 1
  fi
}

apply_gh_proxy() {
  local raw_url="$1"
  if [ -n "$GH_PROXY" ]; then
    local prefix="${GH_PROXY%/}"
    echo "${prefix}/${raw_url}"
  else
    echo "$raw_url"
  fi
}

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

# Step 4: Obtain Binary (local --binary or GitHub Release)
if [ -n "$LOCAL_BINARY" ]; then
  if [ ! -f "$LOCAL_BINARY" ]; then
    err "Local binary not found: ${LOCAL_BINARY}"
    exit 1
  fi
  info "$(t using_local_bin)"
  cp "$LOCAL_BINARY" "${TMP_DIR}/star-panel"
  chmod +x "${TMP_DIR}/star-panel"
else
  if [ "$VERSION" = "latest" ]; then
    info "$(t fetching_latest)"
    API_URL="https://api.github.com/repos/${REPO}/releases/latest"
    RELEASE_JSON="$(http_get "$API_URL" "" 2>/dev/null || true)"
    VERSION="$(printf '%s' "$RELEASE_JSON" | grep -m1 '"tag_name"' | sed -E 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/' || true)"
    if [ -z "$VERSION" ]; then
      err "$(t latest_failed)"
      exit 1
    fi
  fi

  ARCHIVE_NAME="star-panel-${VERSION}-${OS_NAME}-${ARCH_NAME}.tar.gz"
  DOWNLOAD_URL="$(apply_gh_proxy "https://github.com/${REPO}/releases/download/${VERSION}/${ARCHIVE_NAME}")"
  CHECKSUM_URL="$(apply_gh_proxy "https://github.com/${REPO}/releases/download/${VERSION}/checksums.txt")"

  info "$(t downloading) (${ARCHIVE_NAME})"
  http_get "$DOWNLOAD_URL" "${TMP_DIR}/${ARCHIVE_NAME}"

  if http_get "$CHECKSUM_URL" "${TMP_DIR}/checksums.txt" 2>/dev/null; then
    expected_sha="$(grep " ${ARCHIVE_NAME}\$" "${TMP_DIR}/checksums.txt" | awk '{print $1}' | head -n1 || true)"
    if [ -n "$expected_sha" ]; then
      info "$(t verifying_sha)"
      actual_sha=""
      if command -v sha256sum >/dev/null 2>&1; then
        actual_sha="$(sha256sum "${TMP_DIR}/${ARCHIVE_NAME}" | awk '{print $1}')"
      elif command -v shasum >/dev/null 2>&1; then
        actual_sha="$(shasum -a 256 "${TMP_DIR}/${ARCHIVE_NAME}" | awk '{print $1}')"
      fi
      if [ -n "$actual_sha" ]; then
        if [ "$actual_sha" != "$expected_sha" ]; then
          err "$(t sha_mismatch)"
          exit 1
        fi
        ok "$(t sha_ok)"
      else
        warn "$(t sha_skip)"
      fi
    fi
  else
    warn "$(t sha_skip)"
  fi

  mkdir -p "${TMP_DIR}/extracted"
  tar -xzf "${TMP_DIR}/${ARCHIVE_NAME}" -C "${TMP_DIR}/extracted"
  if [ ! -f "${TMP_DIR}/extracted/star-panel" ]; then
    err "Archive did not contain star-panel binary."
    exit 1
  fi
  mv "${TMP_DIR}/extracted/star-panel" "${TMP_DIR}/star-panel"
  chmod +x "${TMP_DIR}/star-panel"
fi

# Step 5: Ask Port & Install Files (preserving existing data/)
PORT="$(ask_input "$(t port_prompt)" "$PORT")"

info "$(t installing_files)"
mkdir -p "$INSTALL_DIR" "$DATA_DIR"

# Stop existing system service cleanly before replacing binary
if [ "$OS_NAME" = "linux" ] && [ "$(id -u)" -eq 0 ] && [ "$SYSTEMD_DIR" = "/etc/systemd/system" ] && command -v systemctl >/dev/null 2>&1; then
  if [ -f "$UNIT_PATH" ]; then
    systemctl stop "$SVC_NAME" 2>/dev/null || true
  fi
fi

install -m 0755 "${TMP_DIR}/star-panel" "${INSTALL_DIR}/star-panel"

if [ "$INSTALL_MODE" = "user" ] && [ "$IS_SUDO_RUN" -eq 1 ]; then
  chown -R "${TARGET_USER}:${TARGET_GROUP}" "$INSTALL_DIR"
fi

# Step 6: System-Level systemd Service Setup (no user-level systemd service)
SVC_CONFIGURED=0
if [ "$OS_NAME" = "linux" ] && [ "$INSTALL_SERVICE_FLAG" != "no" ]; then
  if [ "$SVC_CONFLICT" -eq 1 ]; then
    warn "$(t svc_conflict_notice)"
  fi

  if [ "$(id -u)" -eq 0 ]; then
    if [ "$SYSTEMD_DIR" != "/etc/systemd/system" ] || { command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; }; then
      mkdir -p "$SYSTEMD_DIR"
      render_systemd_unit >"$UNIT_PATH"
      chmod 0644 "$UNIT_PATH"
      if [ "$SYSTEMD_DIR" = "/etc/systemd/system" ] && command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
        systemctl daemon-reload
        systemctl enable --now "$SVC_NAME"
      fi
      SVC_CONFIGURED=1
      ok "$(t systemd_installed_sys)"
    fi
  else
    echo ""
    warn "$(t systemd_manual_hint)"
    echo ""
    echo "sudo tee ${UNIT_PATH} >/dev/null <<'EOF'"
    render_systemd_unit
    echo "EOF"
    echo "sudo systemctl daemon-reload"
    echo "sudo systemctl enable --now ${SVC_NAME}"
  fi
fi

echo ""
ok "$(t install_done)"
echo "  $(t summary_dir) ${INSTALL_DIR}"
echo "  $(t summary_data) ${DATA_DIR}"
if [ "$OS_NAME" = "linux" ] && [ "$INSTALL_SERVICE_FLAG" != "no" ]; then
  echo "  $(t summary_svc) ${SVC_NAME} (${UNIT_PATH})"
fi
echo "  $(t summary_url) http://127.0.0.1:${PORT}"
echo "  $(t summary_cmd) ${INSTALL_DIR}/star-panel --port ${PORT}"
echo "  $(t summary_reset) ${INSTALL_DIR}/star-panel reset-auth"
echo ""
