#!/usr/bin/env bash
# setup.sh - Bootstrap instalador de DSH Sidebar Wake para Linux y macOS
# Uso: curl -fsSL https://raw.githubusercontent.com/alzari555/dsh-sidebar/main/setup.sh | bash

set -e

echo -e "\033[1;36m=========================================\033[0m"
echo -e "\033[1;36m    Instalador DSH Sidebar Bridge (Unix)  \033[0m"
echo -e "\033[1;36m=========================================\033[0m"

# 1. Determinar SO y arquitectura
OS="$(uname -s)"
ARCH="$(uname -m)"

case "$OS" in
  Linux*)  TARGET_OS="linux" ;;
  Darwin*) TARGET_OS="darwin" ;;
  *) echo -e "\033[1;31mSO no soportado: $OS\033[0m"; exit 1 ;;
esac

case "$ARCH" in
  x86_64|amd64) TARGET_ARCH="x64" ;;
  arm64|aarch64) TARGET_ARCH="arm64" ;;
  *) echo -e "\033[1;31mArquitectura no soportada: $ARCH\033[0m"; exit 1 ;;
esac

DSH_HOME="${DSH_HOME:-$HOME/.dsh}"
BIN_DIR="$DSH_HOME/bin"
HOST_BIN="$BIN_DIR/dsh-wake"
MANIFEST_NAME="dsh_wake.json"

mkdir -p "$BIN_DIR"

RAW_REPO_URL="https://raw.githubusercontent.com/alzari555/dsh-sidebar/main/dist/${TARGET_OS}-${TARGET_ARCH}/dsh-wake"
DOWNLOAD_URL="https://github.com/alzari555/dsh-sidebar/releases/latest/download/dsh-wake-${TARGET_OS}-${TARGET_ARCH}"

echo -e "\033[1;33m[1/3] Descargando puente dsh-wake (${TARGET_OS}-${TARGET_ARCH})...\033[0m"
DOWNLOAD_OK=0

if command -v curl >/dev/null 2>&1; then
  curl -fsSL "$RAW_REPO_URL" -o "$HOST_BIN" && DOWNLOAD_OK=1 || \
  curl -fsSL "$DOWNLOAD_URL" -o "$HOST_BIN" && DOWNLOAD_OK=1 || true
elif command -v wget >/dev/null 2>&1; then
  wget -qO "$HOST_BIN" "$RAW_REPO_URL" && DOWNLOAD_OK=1 || \
  wget -qO "$HOST_BIN" "$DOWNLOAD_URL" && DOWNLOAD_OK=1 || true
fi

if [ $DOWNLOAD_OK -ne 1 ] || [ ! -s "$HOST_BIN" ]; then
  echo -e "\033[0;31mFallo al descargar desde GitHub.\033[0m"
  exit 1
fi

chmod +x "$HOST_BIN"

# 2. Rutas del manifiesto según el SO
echo -e "\033[1;33m[2/3] Registrando host de Firefox (Native Messaging)...\033[0m"

MANIFEST_CONTENT=$(cat <<EOF
{
  "name": "dsh_wake",
  "description": "DeepSeek Harness Firefox Sidebar Bridge",
  "path": "$HOST_BIN",
  "type": "stdio",
  "allowed_extensions": [
    "dsh-sidebar-wake@local.addon"
  ]
}
EOF
)

if [ "$TARGET_OS" = "darwin" ]; then
  BASE_DIRS=(
    "$HOME/Library/Application Support/Mozilla/NativeMessagingHosts"
    "$HOME/Library/Application Support/zen/NativeMessagingHosts"
    "$HOME/Library/Application Support/LibreWolf/NativeMessagingHosts"
    "$HOME/Library/Application Support/Waterfox/NativeMessagingHosts"
  )
else
  BASE_DIRS=(
    "$HOME/.mozilla/native-messaging-hosts"
    "$HOME/.zen/native-messaging-hosts"
    "$HOME/.librewolf/native-messaging-hosts"
    "$HOME/.waterfox/native-messaging-hosts"
  )
fi

for DIR in "${BASE_DIRS[@]}"; do
  # Siempre creamos la carpeta para Mozilla, para otros navegadores si existe la app o carpeta padre
  PARENT_DIR=$(dirname "$DIR")
  if [ -d "$PARENT_DIR" ] || [[ "$DIR" == *"Mozilla"* ]] || [[ "$DIR" == *".mozilla"* ]]; then
    mkdir -p "$DIR"
    echo "$MANIFEST_CONTENT" > "$DIR/$MANIFEST_NAME"
    echo -e "  -> Registrado en $DIR/$MANIFEST_NAME"
  fi
done

echo -e "\033[1;33m[3/3] Verificando instalacion...\033[0m"
if [ -f "$HOST_BIN" ]; then
  echo -e "  -> Puente instalado en: $HOST_BIN"
fi

echo -e "\n\033[1;32m=========================================================\033[0m"
echo -e "\033[1;32m [OK] DSH Sidebar configurado exitosamente!              \033[0m"
echo -e "\033[1;32m Ya podes volver a Firefox y la barra se activara sola.  \033[0m"
echo -e "\033[1;32m=========================================================\033[0m"
