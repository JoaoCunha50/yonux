#!/bin/sh
set -eu

fail() {
    printf 'yonux: %s\n' "$*" >&2
    exit 1
}

fetch() {
    curl -fsSL --proto '=https' --proto-redir '=https' "$@"
}

install_release() {
    [ "$(uname -m)" = x86_64 ] || fail "Only x86_64 is supported."
    for tool in curl gpg pacman sudo; do
        command -v "$tool" >/dev/null || fail "Missing dependency: $tool"
    done

    releases=https://github.com/JoaoCunha50/yonux/releases
    fingerprint=5E0E738683BA74163F5613F89B1696B186875767
    latest=$(fetch -o /dev/null -w '%{url_effective}' "$releases/latest")
    tag=${latest#"$releases/tag/"}
    printf '%s\n' "$tag" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' ||
        fail "Could not resolve a stable Yonux release."

    package="yonux-${tag#v}-1-x86_64.pkg.tar.zst"
    assets="$releases/download/$tag"
    tmp=$(mktemp -d)
    trap 'rm -rf -- "$tmp"' EXIT

    fetch -o "$tmp/$package" "$assets/$package"
    fetch -o "$tmp/package.sig" "$assets/$package.sig"
    fetch -o "$tmp/yonux.asc" "$assets/yonux.asc"

    mkdir -m 700 "$tmp/gnupg"
    GNUPGHOME="$tmp/gnupg" gpg --no-options --batch --import "$tmp/yonux.asc"
    keys=$(GNUPGHOME="$tmp/gnupg" gpg --no-options --batch --with-colons --list-keys)
    primary=$(printf '%s\n' "$keys" |
        awk -F: '$1 == "pub" { primary = 1 } $1 == "fpr" && primary { print $10; primary = 0 }')
    [ "$primary" = "$fingerprint" ] || fail "Unexpected signing key."
    GNUPGHOME="$tmp/gnupg" gpg --no-options --batch --verify "$tmp/package.sig" "$tmp/$package"

    sudo pacman -U -- "$tmp/$package" </dev/tty

    if [ -f "${XDG_STATE_HOME:-$HOME/.local/state}/yonux/source.json" ]; then
        printf '%s\n' 'Package installed. Your checkout is still active; run yonux use-package to switch.'
        return
    fi

    unset YONUX_BASE
    /usr/bin/yonux install
}

main() {
    [ "$(id -u)" -ne 0 ] || fail "Run as your regular user, without sudo."

    case "$0" in
        install.sh|*/install.sh)
            repo=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
            if [ -e "$repo/.git" ] && [ -f "$repo/yonux/cli/go.mod" ]; then
                command -v go >/dev/null || fail "Go is required to install from a checkout."
                exec go -C "$repo/yonux/cli" run ./cmd dev-apply --from "$repo"
            fi
            ;;
    esac

    install_release
}

main
