#!/usr/bin/env bash
# install.sh --uninstall のテスト (ネットワークは使わない)
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
INSTALL_SH="$SCRIPT_DIR/install.sh"

TMP_ROOT="$(mktemp -d)"
trap 'rm -rf "$TMP_ROOT"' EXIT

export HOME="$TMP_ROOT/home"
export GONAKO_INSTALL_DIR="$TMP_ROOT/bin"
# macOS でも本物の /Applications を触らないよう、配置先も一時ディレクトリにする
export GONAKO_APPLICATIONS_DIR="$TMP_ROOT/Applications"
mkdir -p "$HOME" "$GONAKO_INSTALL_DIR" "$GONAKO_APPLICATIONS_DIR"

fail() {
  echo "失敗: $*" >&2
  exit 1
}

# ダミーのインストール状態を作る
printf '#!/bin/sh\nexit 0\n' > "$GONAKO_INSTALL_DIR/gonako"
chmod 755 "$GONAKO_INSTALL_DIR/gonako"
printf 'dummy' > "$TMP_ROOT/gui-target"
ln -s "$TMP_ROOT/gui-target" "$GONAKO_INSTALL_DIR/gonako-gui"
printf 'keep' > "$GONAKO_INSTALL_DIR/keep.txt"

# 1回目: gonako と gonako-gui だけが消える
bash "$INSTALL_SH" --uninstall >/dev/null || fail "1回目のアンインストールが失敗した"
[ ! -e "$GONAKO_INSTALL_DIR/gonako" ] || fail "gonako が残っている"
[ ! -e "$GONAKO_INSTALL_DIR/gonako-gui" ] && [ ! -L "$GONAKO_INSTALL_DIR/gonako-gui" ] || fail "gonako-gui が残っている"
[ -f "$GONAKO_INSTALL_DIR/keep.txt" ] || fail "無関係な keep.txt が消えた"
[ -d "$GONAKO_INSTALL_DIR" ] || fail "インストール先ディレクトリが消えた"
[ -f "$TMP_ROOT/gui-target" ] || fail "リンク先の実体まで消えた"

# 2回目: 何もなくても成功する (冪等)
out="$(bash "$INSTALL_SH" --uninstall)" || fail "2回目のアンインストールが失敗した"
case "$out" in
  *インストールされていません*) ;;
  *) fail "2回目に「インストールされていません」が表示されない" ;;
esac

# 未知のオプションは失敗する
if bash "$INSTALL_SH" --unknown-option >/dev/null 2>&1; then
  fail "未知のオプションが成功してしまった"
fi

# --help は成功し、--uninstall の説明を含む
help_out="$(bash "$INSTALL_SH" --help)" || fail "--help が失敗した"
case "$help_out" in
  *--uninstall*) ;;
  *) fail "--help に --uninstall が含まれない" ;;
esac

# gonako がディレクトリの場合は消さず、失敗扱いにする (別の一時ディレクトリで隔離)
ISO_BIN="$TMP_ROOT/iso-bin"
mkdir -p "$ISO_BIN/gonako"
printf 'x' > "$ISO_BIN/gonako/inner.txt"
if GONAKO_INSTALL_DIR="$ISO_BIN" bash "$INSTALL_SH" --uninstall >/dev/null 2>&1; then
  fail "gonako がディレクトリのときに成功してしまった"
fi
[ -f "$ISO_BIN/gonako/inner.txt" ] || fail "gonako ディレクトリが消されてしまった"

# GONAKO_INSTALL_DIR 未指定: $HOME/.local/bin のダミーが消える
# (対象には /usr/local/bin も含まれるため、そこに実物がある環境ではこのケースを丸ごと飛ばす)
if [ -e "/usr/local/bin/gonako" ] || [ -L "/usr/local/bin/gonako" ] || [ -e "/usr/local/bin/gonako-gui" ] || [ -L "/usr/local/bin/gonako-gui" ]; then
  echo "スキップ: /usr/local/bin に実物があるため未指定ケースは実行しない"
else
  mkdir -p "$HOME/.local/bin"
  printf '#!/bin/sh\nexit 0\n' > "$HOME/.local/bin/gonako"
  (unset GONAKO_INSTALL_DIR; bash "$INSTALL_SH" --uninstall >/dev/null 2>&1) || true
  [ ! -e "$HOME/.local/bin/gonako" ] || fail "未指定ケースで ~/.local/bin/gonako が残っている"
fi

echo "OK: install.sh --uninstall のテストにすべて成功しました"
