# ✦ Star Panel (Go)

单二进制、零运行时依赖的服务器管理面板（Go + React + Tailwind CSS），原生支持 **Arch (`pacman`) / APT (`Debian/Ubuntu`) / RPM (`RHEL/Rocky/Alma/Fedora/openSUSE`)**、**Caddy**、**Docker & Podman**、**systemd**、**WebShell**、**文件管理** 与 **OIDC SSO**。

## 核心功能

- **便携单目录数据**：前端静态资源与 Nerd Font 终端图标字体内嵌于单个 Go 二进制中；所有数据库、密钥、配置与快照默认保存在程序同目录的 `data/` 文件夹下（支持 `STAR_PANEL_DATA_DIR` 或 `--data-dir` 覆盖），并与原 Python 版 SQLite/Fernet/scrypt 数据格式完全兼容。
- **网站管理（Caddy）**：直接读写 `/etc/caddy/Caddyfile`（未启用 sudo 时只读，提权后可修改与重载），支持可视化表单、单站 Caddyfile 代码块编辑、完整 Caddyfile 编辑、`caddy fmt` 格式化、`caddy adapt` 语法校验、全局配置块 `{ ... }` 管理、自动备份快照与回滚。
- **容器管理（Docker + Podman）**：自动探测 Unix Socket 与 CLI（支持 Rootless Podman 与 sudo Docker），管理容器、实时日志、Exec 终端、Compose Stacks、镜像、网络与存储卷。
- **服务管理（systemd）**：支持 `--system` 与 `--user` 作用域，启停/重启/开机自启、Drop-in 覆写（`99-star-panel.conf`）、新建服务与 Journald 实时日志流。
- **软件包管理（Arch / APT / RPM）**：原生对接 `pacman`、`apt`/`dpkg`、`dnf`/`yum`/`rpm`、`zypper`。
- **WebShell 在线终端**：基于 `xterm.js`（WebGL + Unicode11 + 内置 `Symbols Nerd Font Mono` WOFF2）与真实 PTY，自动注入 UTF-8 Locale 与增量 UTF-8 解码，完整显示 Oh-My-Zsh / Powerlevel10k / Powerline 图标。
- **文件管理**：在线编辑、上传下载、权限 `chmod`、压缩/解压（带 ZipSlip 路径穿越防护）、递归搜索、书签固定与 sudo 提权读写。
- **实用小工具**：系统包管理器换源（Arch / APT / RPM，自动备份与一键恢复）、语言包管理器换源（pip / uv / npm / Go / Cargo）与镜像测速、Docker Daemon 代理（systemd Drop-in）与 `daemon.json` 镜像加速、用户/系统级 Shell 代理与连通性测试、网络诊断（TCP/DNS/HTTP/Ping/出口 IP）及主机名/时区/Swap/`/etc/hosts` 管理。
- **OIDC SSO 与 sudo 提权**：完整支持 OpenID Connect 1.0（PKCE S256 + JWKS 验签 + 邮箱/域名/分组白名单）及顶栏一键 sudo 提权（自动识别免密 sudo，密码仅暂存会话内存）。

## 一键安装

```bash
curl -fsSL https://raw.githubusercontent.com/staredge-studio/star-panel/main/install.sh | bash
```

- **中英文交互**：启动时询问选择简体中文或 English（也可通过 `--lang zh|en` 或 `STAR_PANEL_LANG` 指定）。
- **安装路径与系统服务规则**（统一使用系统级 systemd 服务，不再使用用户级 `--user` 服务）：
  - 使用 `sudo` 运行时：询问是否确认以 root 模式安装到 `/opt/star-panel`；若选择安装到普通用户目录（`~/star-panel`），仍会自动配置系统级 systemd 服务（以目标用户身份运行）。
  - 直接以 `root` 运行：安装至 `/opt/star-panel` 并自动配置系统级 systemd 服务。
  - 未使用 `sudo` 的普通用户运行：安装至用户目录下（`~/star-panel`），并在安装完成后输出完整的系统级 systemd 服务配置命令供手动执行。
  - **多用户服务名冲突处理**：默认服务名为 `star-panel.service`；若检测到 `/etc/systemd/system/star-panel.service` 已被其他用户或实例占用，则自动改用 `<username>-starpanel.service`。
- **代理支持**：自动识别 `HTTP_PROXY` / `HTTPS_PROXY` / `ALL_PROXY` / `NO_PROXY`（大小写均支持），亦支持 `--proxy` 及 `GITHUB_PROXY` 下载加速前缀。

## 本地构建与发布

```bash
# 构建前端（输出至 internal/web/dist 供 go:embed 内嵌）
cd frontend && npm ci && npm run build && cd ..

# 编译 Go 单二进制
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o star-panel ./cmd/star-panel

# 运行（默认数据目录：<二进制同目录>/data）
./star-panel --port 8090

# 运行测试
go test -v ./...
```

推送形如 `v1.0.0` 的 Git Tag 即可触发 [`.github/workflows/release.yml`](.github/workflows/release.yml) 自动构建前端与 Linux 多架构 Go 二进制（`linux/amd64`、`linux/arm64`、`linux/armv7`），上传构建产物并生成 `checksums.txt` 发布 GitHub Release；向主分支推送代码也会触发 [`.github/workflows/ci.yml`](.github/workflows/ci.yml) 执行测试并上传 Linux 构建产物。
