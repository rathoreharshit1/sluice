#!/bin/sh
# Installs Sluice for the current user on macOS or Linux (no sudo needed).
# Developed by Harshit Singh Rathore. MIT License.
#   sh install.sh
# Inside a source checkout with Go installed it builds Sluice; otherwise it downloads the
# latest release and checks its SHA-256 checksum first.
set -eu

REPO="${SLUICE_REPO:-https://github.com/rathoreharshit1/sluice}" # sample address: replace with the real repository
INSTALL_DIR="${SLUICE_INSTALL_DIR:-$HOME/.sluice/bin}"
HERE="$(cd "$(dirname "$0")" && pwd)"

mkdir -p "$INSTALL_DIR"
if [ -d "$HERE/cmd/sluice" ] && command -v go >/dev/null 2>&1; then
  echo "Building Sluice from source..."
  (cd "$HERE" && go build -trimpath -ldflags '-s -w' -o "$INSTALL_DIR/sluice" ./cmd/sluice)
else
  case "$(uname -s)" in Darwin) os=darwin ;; Linux) os=linux ;; *) echo "Unsupported system: $(uname -s)" >&2; exit 1 ;; esac
  case "$(uname -m)" in x86_64 | amd64) arch=amd64 ;; arm64 | aarch64) arch=arm64 ;; *) echo "Unsupported CPU: $(uname -m)" >&2; exit 1 ;; esac
  asset="sluice_${os}_${arch}.tar.gz"
  base="$REPO/releases/latest/download"
  work="$(mktemp -d)"
  trap 'rm -rf "$work"' EXIT
  echo "Downloading $asset ..."
  curl -fsSL "$base/$asset" -o "$work/$asset"
  curl -fsSL "$base/checksums.txt" -o "$work/checksums.txt"
  expected="$(grep "  $asset\$" "$work/checksums.txt" | cut -d' ' -f1)"
  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$work/$asset" | cut -d' ' -f1)"
  else
    actual="$(shasum -a 256 "$work/$asset" | cut -d' ' -f1)"
  fi
  if [ -z "$expected" ] || [ "$expected" != "$actual" ]; then
    echo "Checksum mismatch for $asset; nothing was installed." >&2
    exit 1
  fi
  tar -xzf "$work/$asset" -C "$work"
  cp "$work/sluice" "$INSTALL_DIR/sluice"
  chmod +x "$INSTALL_DIR/sluice"
fi

echo
"$INSTALL_DIR/sluice" version
echo
case ":$PATH:" in
  *":$INSTALL_DIR:"*) ;;
  *)
    echo "Add Sluice to your PATH by adding this line to ~/.profile (or ~/.zshrc), then restart your terminal and editor:"
    echo "  export PATH=\"\$PATH:$INSTALL_DIR\""
    ;;
esac
echo "Next: open a terminal in your project folder and run:  sluice init    (or  sluice ui  to use the browser page)"
