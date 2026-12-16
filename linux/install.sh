#!/bin/sh
# Pocket MC Proxy kurulumu: mimariyi bulur, ~/.local/bin altına koyar. Root gerekmez, her dağıtımda çalışır.
# Kullanım:  sh install.sh   (aynı klasörde pocketmc-proxy-linux-<mimari> dosyaları olmalı)
set -e
case "$(uname -m)" in
  x86_64|amd64) A=amd64;; aarch64|arm64) A=arm64;; armv7*|armv8l|arm) A=armv7;;
  riscv64) A=riscv64;; i386|i486|i586|i686) A=386;; *) echo "Desteklenmeyen mimari: $(uname -m)"; exit 1;;
esac
D=$(dirname "$0")
for N in proxy:pocketmc-proxy pocketmc:pocketmc; do
  K=${N%%:*}; O=${N##*:}; if [ "$K" = proxy ]; then S="$D/pocketmc-proxy-linux-$A"; else S="$D/pocketmc-linux-$A"; fi
  [ -f "$S" ] || { echo "Dosya yok: $S"; continue; }
  B="${PREFIX:-$HOME/.local}/bin"; mkdir -p "$B"; cp "$S" "$B/$O" && chmod +x "$B/$O"; echo "Kuruldu: $B/$O"
done
B="${PREFIX:-$HOME/.local}/bin"
echo "Sunucu:  pocketmc   (arayüz http://127.0.0.1:8080)"; echo "Proxy:   pocketmc-proxy   (arayüz http://127.0.0.1:8765)"
case ":$PATH:" in *":$B:"*) ;; *) echo "Not: $B PATH'te değil; tam yolla çalıştır ya da PATH'e ekle.";; esac
exit 0
