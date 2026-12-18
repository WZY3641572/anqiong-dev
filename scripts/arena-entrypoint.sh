#!/bin/sh
# 黯穹 Arena 沙箱入口守护：进程异常退出时自动重启（比赛期间平台不提供人工调试）。
# 沙箱冻结/解冻由平台保留进程与文件系统；若进程意外退出，本循环负责拉起，
# 状态持久化在 $ANQIONG_DATA_DIR 的 SQLite 中，重启后以平台状态为准恢复。
set -u
DATA_DIR="${ANQIONG_DATA_DIR:-/app/data}"
mkdir -p "$DATA_DIR"
export ANQIONG_DATA_DIR="$DATA_DIR"

while true; do
  if [ "${ARENA_ROLE:-auto}" = "web" ] || { [ "${ARENA_ROLE:-auto}" = "auto" ] && [ -z "${ARENA_SCHEDULER_BASE_URL:-}" ]; }; then
    /app/anqiong -addr "${ANQIONG_BIND:-0.0.0.0:8787}" -data "$DATA_DIR"
  else
    /app/anqiong arena -data "$DATA_DIR"
  fi
  code=$?
  echo "[arena-supervisor] anqiong exited code=$code; restarting in 2s" >&2
  sleep 2
done