package controller

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/memory-co/agentuse/internal/protocol"
	"github.com/memory-co/agentuse/internal/proxywire"
	"github.com/memory-co/agentuse/internal/workspace"
)

func deviceSetupCommand(server, pin, key, id, targetSN string) string {
	scope := ""
	if workspace.OrDefault(id) != workspace.DefaultID {
		scope = " WORKSPACE_ID=" + shellArg(id)
	}
	if targetSN != "" {
		scope += " AGENTUSE_NODE_SN=" + shellArg(targetSN)
	}
	return fmt.Sprintf("curl -fsSL %s | TOKEN=%s SERVER_PIN=%s%s bash -s -- --register",
		shellArg(server+"/setup.sh"), shellArg(key), shellArg(pin), scope)
}

func shellArg(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}

// setupScript 安装 Client。页面使用 --register 完成注册和后台启动。
// __SERVER__ 在返回时替换成服务地址。
const setupScript = `#!/usr/bin/env bash
# agentuse daemon 安装脚本
# 用法: bash setup.sh 安装；bash setup.sh --service 启动已注册的 Client。
set -euo pipefail

SERVER=__SERVER__
INSTALL_DIR="${AGENTUSE_INSTALL_DIR:-$HOME/.agentuse/bin}"
BIN="$INSTALL_DIR/agentuse"
PROXY="$INSTALL_DIR/agentuse-proxy"

# Only the installer receives TOKEN in its environment. Pass it to the Client on stdin.
device_key="${TOKEN:-}"
unset TOKEN

say() { printf '\033[1;34m[agentuse]\033[0m %s\n' "$*"; }
die() { printf '\033[1;31m[agentuse]\033[0m %s\n' "$*" >&2; exit 1; }

case "$(uname -s)" in
  Linux) OS=linux ;;
  Darwin) OS=darwin ;;
  *) die "暂不支持的系统: $(uname -s)" ;;
esac

compatible_client() {
  [ -x "$BIN" ] && [ "$("$BIN" --protocol 2>/dev/null)" = "` + protocol.ExecutionProtocol + `" ]
}

compatible_proxy() {
  [ -x "$PROXY" ] && [ "$("$PROXY" --protocol 2>/dev/null)" = "` + proxywire.Protocol + `" ]
}

install_client() {
  command -v curl >/dev/null || die "需要 curl"

  case "$(uname -m)" in
    x86_64|amd64) ARCH=amd64 ;;
    arm64|aarch64) ARCH=arm64 ;;
    *) die "暂不支持的架构: $(uname -m)" ;;
  esac

  mkdir -p "$INSTALL_DIR"
  say "下载 agentuse ($OS/$ARCH) ..."
  if ! curl -fsSL "$SERVER/download/agentuse-$OS-$ARCH" -o "$BIN.tmp"; then
    rm -f "$BIN.tmp"
    if command -v go >/dev/null; then
      say "服务上没有 $OS/$ARCH 的二进制，改用 go install 本地编译 ..."
      GOBIN="$INSTALL_DIR" go install github.com/memory-co/agentuse/client/cmd/agentuse@latest
    else
      die "下载失败：服务上没有 $OS/$ARCH 的二进制(请管理员 make dist 后用 agentuse-server start -dist 指定目录)"
    fi
  else
    chmod +x "$BIN.tmp"
    mv "$BIN.tmp" "$BIN"
  fi
  compatible_client || die "Client 协议版本不匹配，请检查 Server 上的安装包"
  if curl -fsSL "$SERVER/download/agentuse-proxy-$OS-$ARCH" -o "$PROXY.tmp"; then
    chmod +x "$PROXY.tmp"
    mv "$PROXY.tmp" "$PROXY"
    compatible_proxy || die "代理协议版本不匹配，请检查 Server 上的安装包"
    say "已安装独立端口代理。可在节点页启用本机 HTTP 端口预览。"
  else
    rm -f "$PROXY.tmp"
    say "未下载到 agentuse-proxy，端口预览不可用，其他功能不受影响。"
  fi
  say "Client 已安装到 $BIN。"
}

case "${1:-}" in
  "")
    install_client
    exit 0 ;;
  --register)
    [ -n "$device_key" ] || die "缺少 TOKEN，请在节点页面中复制完整的注册命令"
    if ! compatible_client || ! compatible_proxy; then install_client; fi
    register_args=(--server "$SERVER" --server-pin "${SERVER_PIN:-}")
    if [ -n "${WORKSPACE_ID:-}" ]; then
      register_args+=(--workspace "$WORKSPACE_ID")
    fi
    printf '%s\n' "$device_key" | "$BIN" register "${register_args[@]}"
    unset device_key
    ;;
  --service)
    [ -x "$BIN" ] || die "请先运行 bash setup.sh 安装 Client"
    [ -d "$HOME/.agentuse/profiles" ] || die "请先完成 agentuse register"
    ;;
  *) die "用法: bash setup.sh [--register|--service]" ;;
esac

LOG="$HOME/.agentuse/daemon.log"
if [ "$OS" = darwin ]; then
  PLIST="$HOME/Library/LaunchAgents/dev.agentuse.daemon.plist"
  mkdir -p "$(dirname "$PLIST")"
  cat >"$PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>dev.agentuse.daemon</string>
  <key>ProgramArguments</key><array><string>$BIN</string><string>daemon</string></array>
  <key>EnvironmentVariables</key><dict><key>PATH</key><string>$PATH</string></dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>$LOG</string>
  <key>StandardErrorPath</key><string>$LOG</string>
</dict></plist>
EOF
  launchctl unload "$PLIST" 2>/dev/null || true
  launchctl load -w "$PLIST"
  say "已用 launchd 启动，日志: $LOG"
elif command -v systemctl >/dev/null && systemctl --user show-environment >/dev/null 2>&1; then
  UNIT="$HOME/.config/systemd/user/agentuse-daemon.service"
  mkdir -p "$(dirname "$UNIT")"
  cat >"$UNIT" <<EOF
[Unit]
Description=agentuse daemon
After=network-online.target

[Service]
ExecStart=$BIN daemon
Environment=PATH=$PATH
Restart=always
RestartSec=5

[Install]
WantedBy=default.target
EOF
  systemctl --user daemon-reload
  systemctl --user enable agentuse-daemon.service >/dev/null
  systemctl --user restart agentuse-daemon.service
  say "已用 systemd --user 启动，查看日志: journalctl --user -u agentuse-daemon -f"
  command -v loginctl >/dev/null && loginctl enable-linger "$(id -un)" 2>/dev/null || true
else
  PIDFILE="$HOME/.agentuse/daemon.pid"
  if [ -f "$PIDFILE" ]; then
    pid="$(cat "$PIDFILE")"
    if [[ "$pid" =~ ^[1-9][0-9]*$ ]] && [ "$pid" -gt 1 ] && [ "$(ps -p "$pid" -o args= 2>/dev/null)" = "$BIN daemon" ]; then
      kill -TERM "$pid" 2>/dev/null || true
      for ((attempt=0; attempt<50; attempt++)); do
        [ "$(ps -p "$pid" -o args= 2>/dev/null)" = "$BIN daemon" ] || break
        sleep 0.1
      done
      [ "$attempt" -lt 50 ] || die "Client 未能正常退出，请查看 $LOG"
    fi
  fi
  nohup "$BIN" daemon </dev/null >>"$LOG" 2>&1 &
  echo $! >"$PIDFILE"
  say "已在后台启动(pid $(cat "$PIDFILE")),日志: $LOG"
  say "注意：没有 systemd/launchd,重启电脑后需要手动运行: $BIN daemon"
fi

say "完成！回到 agentuse 页面，选择这台电脑上要开启的 harness。"
`

func (s *Server) handleSetupScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(strings.ReplaceAll(setupScript, "__SERVER__", shellArg(s.cfg.PublicURL))))
}

var binNameRe = regexp.MustCompile(`^(agentuse|agentuse-proxy)-(linux|darwin)-(amd64|arm64)$`)

// Platforms 是 setup.sh 支持下载的平台。
var Platforms = []string{"linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64"}

// MissingDist 返回 dir 里缺二进制的平台。
func MissingDist(dir string) []string {
	var missing []string
	for _, p := range Platforms {
		if dir == "" || !fileExists(filepath.Join(dir, "agentuse-"+p)) || !fileExists(filepath.Join(dir, "agentuse-proxy-"+p)) {
			missing = append(missing, p)
		}
	}
	return missing
}

// handleDownload 从 DistDir 提供用户电脑上的 agentuse 二进制。
func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	m := binNameRe.FindStringSubmatch(name)
	if m == nil {
		http.NotFound(w, r)
		return
	}
	path := ""
	if s.cfg.DistDir != "" {
		if p := filepath.Join(s.cfg.DistDir, name); fileExists(p) {
			path = p
		}
	}
	if path == "" {
		http.Error(w, "no binary for "+m[2]+"/"+m[3], http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+m[1]+`"`)
	http.ServeFile(w, r, path)
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
