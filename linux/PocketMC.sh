#!/bin/sh
# PocketMC.sh: tek dosyalık başlatıcı. Her Linux'ta (glibc/musl, x86_64/arm64/armv7/riscv64/386), root gerekmez.
#   sh PocketMC.sh              sunucuyu (Pocket MC J) başlat -> arayüz http://127.0.0.1:8080
#   sh PocketMC.sh proxy        arkadaş olarak bağlanma (Pocket MC Proxy) -> arayüz http://127.0.0.1:8765
#   sh PocketMC.sh update       dosyaları yeniden indir (güncelle)
#   sh PocketMC.sh remove       kurulan dosyaları sil (dünyalar/ayarlar kalır)
# İlk çalıştırmada doğru dosyayı kendisi indirip doğrular; sonrakilerde doğrudan açar.
set -e
BASE="${POCKETMC_URL:-https://github.com/maynamepadric/pocketmc-tools/releases/download/linux-latest}"
HOME_DIR="${POCKETMC_HOME:-${XDG_DATA_HOME:-$HOME/.local/share}/pocketmc}"
BIN="$HOME_DIR/bin"

case "${POCKETMC_ARCH:-$(uname -m)}" in
  x86_64|amd64) A=amd64;; aarch64|arm64|armv8*) A=arm64;; armv7*|armv6*|arm) A=armv7;;
  riscv64) A=riscv64;; i386|i486|i586|i686|x86) A=386;;
  *) echo "Desteklenmeyen işlemci: $(uname -m)"; exit 1;;
esac
# 64 bit çekirdek + 32 bit kullanıcı alanı (bazı telefonlarda): 32 bit dosya kullan
[ "$A" = arm64 ] && [ "$(getconf LONG_BIT 2>/dev/null)" = 32 ] && A=armv7

UPDATE=0
case "${1:-server}" in
  proxy) KIND=PocketMCProxy; [ $# -gt 0 ] && shift;;
  update) rm -rf "$BIN"; UPDATE=1; KIND=PocketMC; [ $# -gt 0 ] && shift;;
  remove) rm -rf "$BIN"; echo "Silindi: $BIN (dünyalar ve ayarlar $HOME_DIR içinde duruyor)"; exit 0;;
  server) KIND=PocketMC; [ $# -gt 0 ] && shift;;
  -h|--help|help) sed -n 2,8p "$0"; exit 0;;
  *) KIND=PocketMC;;
esac
FILE="$KIND-linux-$A"
EXE="$BIN/$FILE"

fetch() {  # fetch URL DEST
  if command -v curl >/dev/null 2>&1; then curl -fL -# --retry 5 --retry-delay 2 -C - -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then wget -c -q --show-progress -O "$2" "$1" 2>/dev/null || wget -c -O "$2" "$1"
  else echo "curl ya da wget gerekli (Alpine: apk add curl ca-certificates)"; return 1; fi
}

if [ ! -x "$EXE" ]; then
  mkdir -p "$BIN"
  SELF_DIR=$(cd "$(dirname "$0")" && pwd)
  if [ -f "$SELF_DIR/$FILE" ]; then            # yanında hazır dosya varsa indirme
    cp "$SELF_DIR/$FILE" "$EXE"
  else
    echo "İlk kurulum: $FILE indiriliyor ($A)…"
    fetch "$BASE/$FILE" "$EXE.part" || { echo "İndirilemedi: $BASE/$FILE"; rm -f "$EXE.part"; exit 1; }
    if fetch "$BASE/SHA256SUMS" "$BIN/SHA256SUMS" >/dev/null 2>&1 && command -v sha256sum >/dev/null 2>&1; then
      WANT=$(grep " $FILE\$" "$BIN/SHA256SUMS" | cut -d' ' -f1)
      GOT=$(sha256sum "$EXE.part" | cut -d' ' -f1)
      if [ -n "$WANT" ] && [ "$WANT" != "$GOT" ]; then echo "DOĞRULAMA BAŞARISIZ (sha256 uyuşmuyor). Dosya silindi, tekrar deneyin."; rm -f "$EXE.part"; exit 1; fi
      echo "Doğrulandı ✓"
    else echo "Uyarı: sha256 doğrulaması yapılamadı."; fi
    mv "$EXE.part" "$EXE"
  fi
  chmod +x "$EXE"
fi
if [ "$UPDATE" = 1 ]; then
  # güncelleme: sunucu + proxy dosyalarını da yenile
  for K in PocketMC PocketMCProxy; do F="$K-linux-$A"; [ -x "$BIN/$F" ] || { fetch "$BASE/$F" "$BIN/$F.part" && mv "$BIN/$F.part" "$BIN/$F" && chmod +x "$BIN/$F"; } || true; done
  echo "Güncellendi ✓"; exit 0
fi
exec "$EXE" "$@"
