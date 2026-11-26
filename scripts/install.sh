#!/bin/sh
# MAE installer. Usage: curl -sSL https://get.mae-cli.com | sh
#
# Optional environment variables:
#   MAE_VERSION      Install a specific version, e.g. MAE_VERSION=0.1.0-beta.1
#   MAE_INSTALL_DIR  Install location (default: $HOME/.local/bin)

set -eu

BASE="https://get.mae-cli.com/dl"
REPO="mae-cli/mae-core" # pins the cosign signing identity
BIN="mae"

say() { printf '%s\n' "$*"; }
err() { printf 'error: %s\n' "$*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || err "missing required tool: $1"; }

detect_os() {
  case "$(uname -s)" in
    Linux) echo linux ;;
    *) err "mae-core v0.1 is Linux-only (gVisor sandbox); got: $(uname -s)" ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    x86_64 | amd64) echo amd64 ;;
    arm64 | aarch64) echo arm64 ;;
    *) err "unsupported architecture: $(uname -m)" ;;
  esac
}

latest_version() {
  # capture first: POSIX sh has no pipefail, so `curl | tr` could hide a curl failure
  v=$(curl -fsSL "$BASE/latest.txt") || err "could not fetch latest version from $BASE/latest.txt"
  printf '%s' "$v" | tr -d '[:space:]'
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d' ' -f1
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | cut -d' ' -f1
  else
    err "need sha256sum or shasum to verify the download"
  fi
}

# Everything runs inside main, called on the last line, so a truncated
# download can never execute a half-written script.
main() {
  need curl
  need tar
  need uname
  need mktemp
  need install

  os=$(detect_os)
  arch=$(detect_arch)
  version="${MAE_VERSION:-$(latest_version)}"
  version="${version#v}"
  install_dir="${MAE_INSTALL_DIR:-$HOME/.local/bin}"

  archive="${BIN}_${version}_${os}_${arch}.tar.gz"

  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT

  say "Installing $BIN v$version ($os/$arch)"

  curl -fsSL "$BASE/$archive" -o "$tmp/$archive" || err "download failed: $BASE/$archive"
  curl -fsSL "$BASE/checksums.txt" -o "$tmp/checksums.txt" || err "could not download checksums.txt"

  if command -v cosign >/dev/null 2>&1; then
    curl -fsSL "$BASE/checksums.txt.bundle" -o "$tmp/checksums.txt.bundle" ||
      err "could not download checksums.txt.bundle"
    cosign verify-blob \
      --bundle "$tmp/checksums.txt.bundle" \
      --certificate-oidc-issuer https://token.actions.githubusercontent.com \
      --certificate-identity-regexp "https://github.com/${REPO}/" \
      "$tmp/checksums.txt" || err "signature verification failed, refusing to install"
    say "signature verified (cosign keyless, $REPO)"
  else
    say "warning: cosign not found; skipping signature check (sha256 is still verified)"
  fi

  expected=$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")
  [ -n "$expected" ] || err "no checksum listed for $archive"
  actual=$(sha256 "$tmp/$archive")
  [ "$expected" = "$actual" ] || err "checksum mismatch, refusing to install"

  tar -xzf "$tmp/$archive" -C "$tmp" "$BIN"
  mkdir -p "$install_dir"
  install -m 755 "$tmp/$BIN" "$install_dir/$BIN"

  say "Installed to $install_dir/$BIN"
  case ":$PATH:" in
    *":$install_dir:"*) ;;
    *) say "Add it to your PATH: export PATH=\"$install_dir:\$PATH\"" ;;
  esac
  say "Run: $BIN --version"

  # Prerequisites are never auto-installed; we only point at them.
  if ! command -v ollama >/dev/null 2>&1; then
    say "note: ollama not found - mae-core needs it for local model serving (https://ollama.com/download) and at least one model pulled"
  fi
  if ! command -v podman >/dev/null 2>&1; then
    say "note: podman not found - needed for sandboxed code execution, run_code/run_file (https://docs.podman.io/en/latest/installation.html)"
  fi
}

main "$@"