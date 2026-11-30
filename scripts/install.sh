#!/bin/sh
# MAE installer. Usage: curl -sSL https://get.mae-cli.com | sh
# Cluster (paid) edition is served signed-only at https://get.mae-cli.com/cluster
#
# Optional environment variables:
#   MAE_VERSION      Install a specific version, e.g. MAE_VERSION=0.1.0-beta.1
#   MAE_INSTALL_DIR  Install location (default: $HOME/.local/bin)
#   MAE_BASE         Download mirror (default depends on edition, see below)
#   MAE_EDITION      core (default) | cluster — normally set by install-cluster.sh
#   MAE_LATEST_URL / MAE_ARCHIVE_URL / MAE_CHECKSUMS_URL / MAE_SIG_URL
#                    Per-file URL overrides (used by the site-rendered cluster
#                    installer to bake in short-lived presigned URLs).

set -eu

BIN="mae"
EDITION="${MAE_EDITION:-core}"

say() { printf '%s\n' "$*"; }
err() { printf 'error: %s\n' "$*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || err "missing required tool: $1"; }

# Per-edition download base + cosign signing-identity pin (each edition's
# release is signed by its own repo).
case "$EDITION" in
  core)    REPO="mae-cli/mae-core";    BASE="${MAE_BASE:-https://get.mae-cli.com/dl}" ;;
  cluster) REPO="mae-cli/mae-cluster"; BASE="${MAE_BASE:-https://get.mae-cli.com/cluster}" ;;
  *) err "unknown MAE_EDITION '$EDITION' (want: core | cluster)" ;;
esac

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
  # MAE_LATEST_URL overrides the endpoint (site-rendered cluster installer bakes
  # in a short-lived presigned URL for the signed /cluster/ prefix).
  url="${MAE_LATEST_URL:-$BASE/latest.txt}"
  v=$(curl -fsSL "$url") || err "could not fetch latest version from $url"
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

  # Per-file URL overrides: the site-rendered cluster installer sets these to
  # short-lived presigned URLs (the /cluster/ prefix rejects unsigned requests).
  archive_url="${MAE_ARCHIVE_URL:-$BASE/$archive}"
  checksums_url="${MAE_CHECKSUMS_URL:-$BASE/checksums.txt}"
  sig_url="${MAE_SIG_URL:-$BASE/checksums.txt.sigstore.json}"

  say "==> mae v$version ($EDITION edition, $os/$arch)"
  say "    download: $archive_url"

  curl -fsSL "$archive_url" -o "$tmp/$archive" || err "download failed: $archive_url"
  curl -fsSL "$checksums_url" -o "$tmp/checksums.txt" || err "could not download checksums.txt"

  if command -v cosign >/dev/null 2>&1; then
    curl -fsSL "$sig_url" -o "$tmp/checksums.txt.sigstore.json" ||
      err "could not download checksums.txt.sigstore.json"
    cosign verify-blob \
      --bundle "$tmp/checksums.txt.sigstore.json" \
      --certificate-oidc-issuer https://token.actions.githubusercontent.com \
      --certificate-identity-regexp "https://github.com/${REPO}/" \
      "$tmp/checksums.txt" || err "signature verification failed, refusing to install"
    say "    signature: verified (cosign keyless, $REPO)"
  else
    say "    signature: skipped (cosign not installed); sha256 still verified below"
  fi

  expected=$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")
  [ -n "$expected" ] || err "no checksum listed for $archive"
  actual=$(sha256 "$tmp/$archive")
  [ "$expected" = "$actual" ] || err "checksum mismatch, refusing to install"
  say "    checksum: verified (sha256)"

  tar -xzf "$tmp/$archive" -C "$tmp" "$BIN"
  mkdir -p "$install_dir"
  install -m 755 "$tmp/$BIN" "$install_dir/$BIN"

  say "==> installed $install_dir/$BIN"
  case ":$PATH:" in
    *":$install_dir:"*) ;;
    *) say "    PATH: not on it yet - add with: export PATH=\"$install_dir:\$PATH\"" ;;
  esac

  say "==> next steps"
  say "    $BIN --version    # confirm the install"
  say "    $BIN --help       # CLI reference"
  say "    prerequisites (checked, never auto-installed):"
  if command -v ollama >/dev/null 2>&1; then
    say "      [ok]      ollama"
  else
    say "      [missing] ollama - required: mae-core routes all model calls through a"
    say "                local ollama server. Install: https://ollama.com/download"
    say "                then pull a model, e.g.: ollama pull qwen3.5:4b"
  fi
  if command -v podman >/dev/null 2>&1; then
    say "      [ok]      podman"
  else
    say "      [missing] podman - required for sandboxed code execution (run_code / run_file)"
    say "                Install: https://docs.podman.io/en/latest/installation.html"
  fi
}

main "$@"
