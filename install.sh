#!/usr/bin/env bash
set -euo pipefail

repo=https://github.com/duongbui234/telegram-mcp-go
download=(curl --fail --silent --show-error --location --proto '=https' --proto-redir '=https')
case "$(uname -s)" in
    Linux) platform=linux ;;
    Darwin) platform=darwin ;;
    *) echo 'Use install.ps1 on Windows.' >&2; exit 1 ;;
esac
case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) echo 'Telegram MCP Go supports x64 and ARM64.' >&2; exit 1 ;;
esac

tmp="$(mktemp -d)"
bin="$HOME/.local/bin"
staged=
trap 'rm -rf -- "$tmp"; if [[ -n "$staged" ]]; then rm -f -- "$staged"; fi' EXIT
latest="$("${download[@]}" -o /dev/null -w '%{url_effective}' "$repo/releases/latest")"
tag="${latest##*/}"
if [[ "$latest" != "$repo/releases/tag/$tag" || ! "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo 'Could not find the latest stable Telegram MCP Go release.' >&2
    exit 1
fi

name="telegram-mcp-go-$platform-$arch"
echo "Downloading Telegram MCP Go $tag ($platform $arch)…"
"${download[@]}" -o "$tmp/$name.zip" "$repo/releases/download/$tag/$name.zip"
"${download[@]}" -o "$tmp/SHA256SUMS" "$repo/releases/download/$tag/SHA256SUMS"
expected="$(awk -v name="$name.zip" '$2 == name || $2 == "*" name { print $1 }' "$tmp/SHA256SUMS")"
if command -v sha256sum >/dev/null; then
    actual="$(sha256sum "$tmp/$name.zip" | awk '{print $1}')"
else
    actual="$(shasum -a 256 "$tmp/$name.zip" | awk '{print $1}')"
fi
if [[ ! "$expected" =~ ^[[:xdigit:]]{64}$ || "$actual" != "$expected" ]]; then
    echo 'The downloaded ZIP did not match SHA256SUMS.' >&2
    exit 1
fi

mkdir -p "$bin"
staged="$(mktemp "$bin/.telegram-mcp-go.XXXXXXXX")"
if ! unzip -p "$tmp/$name.zip" "$name/telegram-mcp-go" >"$staged" 2>/dev/null; then
    unzip -p "$tmp/$name.zip" telegram-mcp-go >"$staged"
fi
chmod 755 "$staged"
if ! "$staged" menu --help 2>&1 | grep -F 'telegram-mcp-go menu [' >/dev/null; then
    echo "Release $tag does not include the interactive menu yet." >&2
    exit 1
fi
if [[ -d "$bin/telegram-mcp-go" ]]; then
    echo "A directory already exists at $bin/telegram-mcp-go." >&2
    exit 1
fi
mv -f -- "$staged" "$bin/telegram-mcp-go"
staged=

# These are the startup files used by the respective shells on a fresh terminal.
marker='# Telegram MCP Go PATH'
if [[ ":${PATH}:" != *":$bin:"* ]]; then
    tg_shell="${SHELL:-sh}"
    case "${tg_shell##*/}" in
        fish)
            profile="${XDG_CONFIG_HOME:-$HOME/.config}/fish/conf.d/telegram-mcp-go.fish"
            mkdir -p "$(dirname "$profile")"
            if ! grep -Fq "$marker" "$profile" 2>/dev/null; then
                printf '\n%s\n%s\n' "$marker" 'contains -- "$HOME/.local/bin" $PATH; or set -gx PATH "$HOME/.local/bin" $PATH' >> "$profile"
            fi
            ;;
        *)
            case "${tg_shell##*/}" in
                zsh) profiles=("${ZDOTDIR:-$HOME}/.zshrc") ;;
                bash)
                    login="$HOME/.profile"
                    for candidate in "$HOME/.bash_profile" "$HOME/.bash_login"; do
                        if [[ -f "$candidate" ]]; then login="$candidate"; break; fi
                    done
                    profiles=("$HOME/.bashrc" "$login")
                    ;;
                *) profiles=("$HOME/.profile") ;;
            esac
            for profile in "${profiles[@]}"; do
                if ! grep -Fq "$marker" "$profile" 2>/dev/null; then
                    printf '\n%s\n%s\n' "$marker" 'case ":$PATH:" in *":$HOME/.local/bin:"*) ;; *) export PATH="$HOME/.local/bin:$PATH";; esac' >> "$profile"
                fi
            done
            ;;
    esac
fi
printf '\nInstalled %s in %s\nOpen a new terminal and run: telegram-mcp-go\nTiếng Việt: telegram-mcp-go menu --vi\n' "$tag" "$bin"
