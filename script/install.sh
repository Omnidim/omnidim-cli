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
  transfer=""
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
  upgrade=no
  if [ -x "$folder/omnidim" ] || command -v omnidim >/dev/null 2>&1; then
    if signed_in || [ -n "${OMNIDIM_API_KEY:-}" ]; then upgrade=yes; fi
  fi
  mv -f "$folder/.omnidim.new" "$folder/omnidim"

  say "Installed $installed in $(short "$folder")"
  next="omnidim setup"
  if [ "$upgrade" = yes ]; then
    next=""
  elif can_ask; then
    next=""
    say ""
    trap : INT
    [ "$look" != logo ] || export OMNIDIM_LOGO_SHOWN=1
    "$folder/omnidim" setup </dev/tty || signed_in || next="omnidim setup"
  fi
  case ":$PATH:" in
    *":$folder:"*) ;;
    *)
      say ""
      case "${folder#"$HOME"/}" in
        *[!A-Za-z0-9/._\ -]*) say "Add this folder to your PATH: $folder" ;;
        *)
          say "Run this once, then open a new terminal:"
          say "  $(path_command)"
          ;;
      esac
      ;;
  esac
  [ -z "$next" ] || {
    say ""
    say "Next: $next"
  }
}

signed_in() {
  [ -s "$HOME/.config/omnidim/credentials" ]
}

can_ask() {
  [ "$look" != plain ] && [ -t 2 ] && [ -z "${CI:-}${SUDO_USER:-}${OMNIDIM_NO_SETUP:-}" ] && (: </dev/tty) 2>/dev/null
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
    */fish)
      echo "fish_add_path \"$place\""
      return
      ;;
    */zsh) profile=.zshrc ;;
    */bash) profile="$(bash_profile)" ;;
    *) profile=.profile ;;
  esac
  echo "echo 'export PATH=\"$place:\$PATH\"' >> ~/$profile"
}

bash_profile() {
  if [ "$os" = linux ]; then
    echo .bashrc
    return
  fi
  for name in .bash_profile .bash_login .profile; do
    if [ -f "$HOME/$name" ]; then
      echo "$name"
      return
    fi
  done
  echo .bash_profile
}

choose_look() {
  if [ ! -t 1 ] || [ "${TERM:-dumb}" = dumb ]; then
    look=plain
    return
  fi
  size="$( (stty size </dev/tty) 2>/dev/null || echo "0 0")"
  columns="${size#* }"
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
  transfer_with 5 "$@" && return 0
  status=$?
  [ "$status" != 22 ] || return "$status"
  transfer_with 30 "$@"
}

transfer_with() {
  limit="$1"
  shift
  curl -fsSL --connect-timeout "$limit" --speed-limit 1 --speed-time 30 "$@" &
  transfer=$!
  status=0
  wait "$transfer" || status=$?
  transfer=""
  return "$status"
}

stop_transfer() {
  [ -z "$transfer" ] || kill "$transfer" 2>/dev/null || true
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
    trap - EXIT
    trap 'stop_transfer; exit 143' TERM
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
  stop_transfer
  [ -z "$download" ] || {
    kill "$download" 2>/dev/null || true
    wait "$download" 2>/dev/null || true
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
  logo | LC_ALL=C DOWNLOAD="$1" HEADERS="$work/headers" CODE="$work/code" awk -v look="$look" -v teal="$teal" -v columns="$columns" '
    BEGIN { headers = ENVIRON["HEADERS"]; code = ENVIRON["CODE"] }
    { art[NR] = $0 }

    function read_size(  line, bytes) {
      line = "wc -c < \"$DOWNLOAD\""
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
      if (columns < 64) return sprintf("Downloading  %d%%", share * 100)
      return sprintf((again ? "Trying again" : "Downloading") "  %.1f of %.1f MB  %d%%", share * total / 1000000, total / 1000000, share * 100)
    }

    function frame(share, tick,  i, out, glow) {
      if (look == "bar") {
        printf "\r  %s%s\033[K", (columns < 64 ? "" : bar(share)), status(share)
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
        if (size < before) again = 1
        before = size
        if (!total) total = read_total()
        share = total ? size / total : 0
        if (share > 1 || (done && !result)) share = 1
        shown += (share - shown) * 0.3
        if (share - shown < 0.01) shown = share
        if (done && result) break
        frame(shown, tick)
        if (done && shown >= 1) break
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
