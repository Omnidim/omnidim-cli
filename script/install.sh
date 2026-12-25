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
  download=""
  drawing=""
  choose_look
  trap clean_up EXIT
  trap 'exit 130' INT
  trap 'exit 143' TERM HUP

  fetch "$from/$archive" "$work/$archive" || fail "The download failed: $from/$archive"
  get "$from/checksums.txt" -o "$work/checksums.txt" || fail "The checksum download failed."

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

  say "Installed $installed in $(short "$folder")"
  case ":$PATH:" in
    *":$folder:"*) ;;
    *)
      say ""
      say "Run this once, then open a new terminal:"
      say "  $(path_command)"
      ;;
  esac
  say ""
  say "Next: omnidim setup"
}

say() {
  if [ "$look" = plain ] || [ -z "$1" ]; then echo "$1"; else echo "  $1"; fi
}

short() {
  case "$1" in
    "$HOME"/*) printf '%s/%s\n' '~' "${1#"$HOME"/}" ;;
    *) echo "$1" ;;
  esac
}

path_command() {
  case "$folder" in
    "$HOME"/*) place="\$HOME/${folder#"$HOME"/}" ;;
    *) place="$folder" ;;
  esac
  case "${SHELL:-}" in
    */fish) echo "fish_add_path \"$place\"" ;;
    */zsh) echo "echo 'export PATH=\"$place:\$PATH\"' >> ~/.zshrc" ;;
    */bash)
      if [ "$os" = darwin ]; then profile=.bash_profile; else profile=.bashrc; fi
      echo "echo 'export PATH=\"$place:\$PATH\"' >> ~/$profile"
      ;;
    *) echo "echo 'export PATH=\"$place:\$PATH\"' >> ~/.profile" ;;
  esac
}

choose_look() {
  if [ ! -t 1 ] || [ "${TERM:-dumb}" = dumb ]; then
    look=plain
    return
  fi
  size="$( (stty size </dev/tty) 2>/dev/null || echo "0 0")"
  case "${LC_ALL:-${LC_CTYPE:-${LANG:-}}}" in
    *UTF-8* | *utf-8* | *UTF8* | *utf8*) ;;
    *) size="0 0" ;;
  esac
  if [ -z "${NO_COLOR:-}" ] && [ "${size% *}" -ge 14 ] && [ "${size#* }" -ge 79 ]; then
    look=logo
  else
    look=bar
  fi
}

get() {
  curl_once "$@" && return 0
  status=$?
  [ "$status" != 22 ] || return "$status"
  curl_once "$@"
}

curl_once() {
  curl -fsSL --connect-timeout 5 --speed-limit 1 --speed-time 30 "$@"
}

fetch() {
  if [ "$look" = plain ]; then
    echo "Downloading omnidim for $os $arch"
    get "$1" -o "$2" || return 1
    return 0
  fi
  : >"$2"
  : >"$work/headers"
  (
    code=0
    get "$1" -D "$work/headers" -o "$2" 2>"$work/errors" || code=$?
    echo "$code" >"$work/code.new"
    mv "$work/code.new" "$work/code"
  ) &
  download=$!
  printf '\033[?25l'
  draw "$2" &
  drawing=$!
  wait "$drawing" || true
  drawing=""
  printf '\033[?25h'
  wait "$download" || true
  download=""
  [ "$(cat "$work/code")" = 0 ] || {
    cat "$work/errors" >&2
    return 1
  }
}

clean_up() {
  [ -z "$download" ] || {
    pkill -P "$download" 2>/dev/null || true
    kill "$download" 2>/dev/null || true
  }
  [ -z "$drawing" ] || {
    echo 130 >"$work/code"
    wait "$drawing" 2>/dev/null || true
  }
  [ "$look" = plain ] || printf '\033[?25h'
  rm -rf "$work"
}

draw() {
  case "${COLORTERM:-}" in
    *truecolor* | *24bit*) teal='38;2;19;180;174' ;;
    *) teal=36 ;;
  esac
  logo | LC_ALL=C awk -v look="$look" -v teal="$teal" -v file="$1" -v headers="$work/headers" -v code="$work/code" '
    { art[NR] = $0 }

    function read_size(  line, bytes) {
      line = "wc -c < \"" file "\""
      line | getline bytes
      close(line)
      return bytes + 0
    }

    function read_total(  line, bytes) {
      while ((getline line < headers) > 0)
        if (tolower(line) ~ /^content-length:/) {
          sub(/^[^:]*: */, "", line)
          bytes = line + 0
        }
      close(headers)
      return bytes
    }

    function finished(  line, found) {
      found = (getline line < code) > 0
      close(code)
      if (found) result = line + 0
      return found
    }

    function style(column, brand, lit, glow) {
      if (column <= lit - 3) return brand ? teal : "0"
      if (column <= lit) return "1;" teal
      if (glow && column > glow - 5 && column <= glow) return teal
      return "2"
    }

    function paint(text, lit, glow,  i, c, out, now, last, brand, column) {
      out = "  "
      for (i = 1; i <= length(text); i++) {
        c = substr(text, i, 1)
        if (c == "{" || c == "}") { brand = c == "{"; continue }
        if (c == "\342") { c = substr(text, i, 3); i += 2 }
        column++
        now = style(column, brand, lit, glow)
        if (c != " " && now != last) { out = out "\033[0;" now "m"; last = now }
        out = out c
      }
      return out "\033[0m\033[K\n"
    }

    function bar(share,  i, out) {
      for (i = 1; i <= 24; i++) out = out (i <= share * 24 ? "#" : "-")
      return "[" out "] "
    }

    function status(share) {
      if (!total || !size) return "Connecting"
      return sprintf("Downloading  %.1f of %.1f MB  %d%%", share * total / 1000000, total / 1000000, share * 100)
    }

    function frame(share, tick,  i, out, glow) {
      if (look == "bar") {
        printf "\r  %s%s\033[K", bar(share), status(share)
      } else {
        glow = share > 0 ? 0 : tick * 2 % (width + 20)
        out = tick ? "\033[" (NR + 1) "A" : "\n"
        for (i = 1; i <= NR; i++) out = out paint(art[i], share >= 1 ? width + 3 : share * width, glow)
        printf "%s\n  %s\033[K", out, status(share)
        printf "\r"
      }
      fflush()
    }

    END {
      width = 76
      for (tick = 0; ; tick++) {
        done = done || finished()
        size = read_size()
        if (!total) total = read_total()
        share = total ? size / total : 0
        if (share > 1) share = 1
        shown += (share - shown) * 0.3
        if (share - shown < 0.01) shown = share
        if (done && result) break
        frame(shown, tick)
        if (done && (shown >= 1 || !total)) break
        system("sleep 0.04")
      }
      printf "\r\033[K"
    }
  '
}

logo() {
  cat <<'EOF'
                       ⢀⣴⣶⣿⣿⣿⣿⣶⣤⡀
                       ⠚⠋⠉   ⠉⠙⣿⣷⡀
 {⣠⣶⠾⠿⢶⣦⡄ ⢰⣶⣦   ⣠⣶⡆ ⣶⣶⡀  ⢰⣶ ⢰⣶  }⠸⣿⡇⢰⣶ ⣶⣆  ⣰⣶ ⣶⡶⠶⠶⠶⢰⣶⡀  ⣶ ⣴⡾⠷⣶ ⢰⡆ ⣠⡶⠿⢷⣦ ⢰⣶⡄  ⣶
{⣼⡿⠁   ⠙⣿⡆⢸⣿⠻⣷⡀⣴⡿⣿⡇ ⣿⡟⢿⣦ ⢸⣿ ⢸⣿   }⣿⡇⢸⣿ ⣿⢻⣆⣰⡟⣿ ⣿⣇⣀⣀⡀⢸⣿⢿⣄ ⣿ ⣿⣄⣀  ⢸⡇⢸⡟   ⢹⣇⢸⣿⢿⣄ ⣿
{⢿⣧    ⢀⣿⡇⢸⣿ ⠙⣿⠏ ⣿⡇ ⣿⡇ ⠻⣷⣼⣿ ⢸⣿  }⢰⣿⡇⢸⣿ ⣿ ⢻⡟ ⣿ ⣿⡟⠛⠛⠃⢸⣿⠈⢻⣆⣿ ⠈⠙⠛⢿⡄⢸⡇⢸⣇   ⢸⡟⢸⣿⠈⢻⣆⣿
{⠈⠻⣷⣤⣤⣴⡿⠋ ⢸⣿     ⣿⡇ ⣿⡇  ⠈⢿⣿ ⢸⣿  }⣼⡿⠁⢸⣿ ⣿    ⣿ ⣿⣧⣤⣤⣤⢸⣿  ⠻⣿ ⢷⣦⣤⣾⠃⢸⡇⠈⠻⣦⣤⣴⠿⠁⢸⣿  ⠻⣿
   {⠈⠉⠁                       }⣠⡾⠟⠁                        ⠈⠉       ⠉⠁
EOF
}

fail() {
  echo "Error: $1" >&2
  exit 1
}

main "$@"
