#!/bin/sh
set -eu

main() {
  releases="${OMNIDIM_RELEASES_URL:-https://github.com/Omnidim/omnidim-cli/releases}"
  folder="${OMNIDIM_INSTALL_DIR:-$HOME/.local/bin}"

  case "$(uname -s)" in
    Darwin) os=darwin ;;
    Linux) os=linux ;;
    *) fail "This script supports macOS and Linux." ;;
  esac
  case "$(uname -m)" in
    arm64 | aarch64) arch=arm64 ;;
    x86_64 | amd64) arch=amd64 ;;
    *) fail "There is no build for $(uname -m)." ;;
  esac

  if [ -n "${OMNIDIM_VERSION:-}" ]; then
    from="$releases/download/v${OMNIDIM_VERSION#v}"
  else
    from="$releases/latest/download"
  fi

  archive="omnidim_${os}_${arch}.tar.gz"
  work="$(mktemp -d)"
  trap 'rm -rf "$work"' EXIT

  echo "Downloading omnidim for $os $arch"
  curl -fsSL "$from/$archive" -o "$work/$archive" || fail "The download failed: $from/$archive"
  curl -fsSL "$from/checksums.txt" -o "$work/checksums.txt" || fail "The checksum download failed."

  expected="$(awk -v name="$archive" '$2 == name { print $1 }' "$work/checksums.txt")"
  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$work/$archive" | awk '{ print $1 }')"
  else
    actual="$(shasum -a 256 "$work/$archive" | awk '{ print $1 }')"
  fi
  [ -n "$expected" ] && [ "$expected" = "$actual" ] || fail "The download does not match its checksum. Nothing was installed."

  tar -xzf "$work/$archive" -C "$work" omnidim
  mkdir -p "$folder"
  cp "$work/omnidim" "$folder/.omnidim.new"
  chmod 755 "$folder/.omnidim.new"
  installed="$("$folder/.omnidim.new" --version)" || {
    rm -f "$folder/.omnidim.new"
    fail "The downloaded program does not run on this computer. Nothing was installed."
  }
  mv -f "$folder/.omnidim.new" "$folder/omnidim"

  echo "Installed $installed in $folder"
  case ":$PATH:" in
    *":$folder:"*) echo "Next: omnidim setup" ;;
    *)
      echo "Add it to your PATH, then open a new terminal:"
      echo "  export PATH=\"$folder:\$PATH\""
      echo "Next: omnidim setup"
      ;;
  esac
}

fail() {
  echo "Error: $1" >&2
  exit 1
}

main "$@"
