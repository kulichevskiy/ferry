#!/bin/sh
# Ferry v0.1.1 installer for macOS and Linux. Verify this script before use.
# Fetch only signed builds. No changes to services, shell profiles or folders.
set -eu

fail() { printf 'ferry: %s\n' "$*" >&2; exit 1; }

fetch() {
    case "$source" in
        https://*) curl -q --proto '=https' --proto-redir '=https' --fail --silent \
            --show-error --location --retry 2 -o "$work/$1" "$source/$1" ;;
        *://*) fail 'Use an HTTPS mirror or a local directory.' ;;
        *) cp "$source/$1" "$work/$1" ;;
    esac
}

main() {
    version=v0.1.1
    source="https://github.com/kulichevskiy/ferry/releases/download/$version"
    directory="$HOME/.local/bin"
    replace=no
    while [ "$#" -gt 0 ]; do
        case "$1" in
            --bin) [ -n "${2:-}" ] || fail 'Missing --bin directory'; directory=$2; shift 2 ;;
            --from) [ -n "${2:-}" ] || fail 'Missing --from source'; source=$2; shift 2 ;;
            --replace) replace=yes; shift ;;
            --help|-h)
                echo 'Usage: sh install.sh [--bin DIR] [--from HTTPS_URL_OR_DIR] [--replace]'
                echo 'Installs Ferry v0.1.1 in ~/.local/bin. Stop Ferry before replacing it.'
                exit 0 ;;
            *) fail "Unknown option: $1" ;;
        esac
    done
    case "$directory" in /*) ;; *) directory="$PWD/$directory" ;; esac
    case "$source" in /*|*://*) ;; *) source="$PWD/$source" ;; esac
    target="$directory/ferry"
    if [ -e "$target" ] || [ -L "$target" ]; then
        [ -f "$target" ] && [ ! -L "$target" ] || fail "Refusing to overwrite $target"
        [ "$replace" = yes ] || fail "Already installed at $target. Stop Ferry and use --replace to update."
    fi
    case "$(uname -s)-$(uname -m)" in
        Darwin-arm64) platform=darwin-arm64 ;;
        Darwin-x86_64) platform=darwin-amd64 ;;
        Linux-x86_64|Linux-amd64) platform=linux-amd64 ;;
        Linux-aarch64|Linux-arm64) platform=linux-arm64 ;;
        *) fail 'Supported platforms: macOS or Linux on arm64 or x86_64.' ;;
    esac
    archive="ferry-$version-$platform.zip"
    for tool in ssh-keygen unzip; do
        command -v "$tool" >/dev/null || fail "Missing command: $tool"
    done
    umask 077
    work=$(mktemp -d "${TMPDIR:-/tmp}/ferry.XXXXXXXX")
    stage=
    trap 'if [ -n "$stage" ]; then rm -f "$stage"; fi; rm -rf "$work"' EXIT
    trap 'exit 1' HUP INT TERM
    printf '%s\n' 'ferry ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAl8JmaZIFPSQJ+SOIew5nzwQgorptjrUJbvOis7Ulbw' > "$work/allowed_signers"
    fetch SHA256SUMS
    fetch SHA256SUMS.sig
    ssh-keygen -Y verify -f "$work/allowed_signers" -I ferry -n ferry-release \
        -s "$work/SHA256SUMS.sig" < "$work/SHA256SUMS" || fail 'Release signature verification failed.'
    fetch "$archive"
    if command -v sha256sum >/dev/null; then
        digest=$(sha256sum < "$work/$archive")
    else
        digest=$(shasum -a 256 < "$work/$archive")
    fi
    grep -Fxq "${digest%% *}  $archive" "$work/SHA256SUMS" || fail 'Archive checksum verification failed.'
    mkdir -p "$directory"
    stage=$(mktemp "$directory/.ferry-install.XXXXXXXX")
    unzip -p "$work/$archive" ferry > "$stage"
    chmod 755 "$stage"
    "$stage" version --json
    if [ "$replace" = yes ]; then
        mv -f "$stage" "$target"
    else
        ln "$stage" "$target" || fail "Cannot install at $target"
        rm -f "$stage"
    fi
    stage=
    printf 'Installed %s\n' "$target"
    case ":$PATH:" in
        *":$directory:"*) echo 'Next: ferry help start' ;;
        *) printf 'Next: "%s" help start\n' "$target" ;;
    esac
}
main "$@"
