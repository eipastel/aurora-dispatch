#!/bin/sh
# Installs or updates aurora-dispatch on macOS and Linux.
#
#   curl -fsSL https://thyagopastel.com/mcp/aurora-dispatch/install.sh | sh
#
# It downloads the latest release for this machine, verifies its checksum,
# puts the binary in ~/.local/bin and, when Claude Code is installed,
# registers the MCP server. It also installs opencode, the worker harness,
# when it is missing. Run it again to update. Settings in ~/.aurora-dispatch
# are never touched.
#
# Optional environment variables:
#   AURORA_INSTALL_DIR   install somewhere else
#   AURORA_SKIP_SETUP=1  only install the binary (no MCP registration, no opencode)
set -eu

repo="eipastel/aurora-dispatch"
dir="${AURORA_INSTALL_DIR:-$HOME/.local/bin}"

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) echo "Unsupported system: $(uname -s). On Windows use install.ps1." >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) echo "Unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac

echo "Looking up the latest release..."
tag=$(curl -fsSL "https://api.github.com/repos/$repo/releases/latest" | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n 1)
[ -n "$tag" ] || { echo "Could not find the latest release." >&2; exit 1; }
version=${tag#v}
asset="aurora-dispatch_${version}_${os}_${arch}.tar.gz"
base="https://github.com/$repo/releases/download/$tag"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

echo "Downloading $asset..."
curl -fsSL "$base/$asset" -o "$work/$asset"
curl -fsSL "$base/checksums.txt" -o "$work/checksums.txt"

expected=$(grep " $asset\$" "$work/checksums.txt" | cut -d' ' -f1)
[ -n "$expected" ] || { echo "No checksum listed for $asset." >&2; exit 1; }
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$work/$asset" | cut -d' ' -f1)
else
  actual=$(shasum -a 256 "$work/$asset" | cut -d' ' -f1)
fi
[ "$expected" = "$actual" ] || { echo "Checksum mismatch for $asset; not installing." >&2; exit 1; }

tar -xzf "$work/$asset" -C "$work"
mkdir -p "$dir"
mv -f "$work/aurora-dispatch" "$dir/aurora-dispatch"
chmod +x "$dir/aurora-dispatch"
echo "Installed aurora-dispatch $version in $dir"

[ "${AURORA_SKIP_SETUP:-}" = "1" ] && exit 0

case ":$PATH:" in
  *":$dir:"*) ;;
  *) echo "Add $dir to your PATH to run aurora-dispatch from a terminal." ;;
esac

if command -v claude >/dev/null 2>&1; then
  claude mcp remove aurora-dispatch -s user >/dev/null 2>&1 || true
  claude mcp add aurora-dispatch -s user -- "$dir/aurora-dispatch"
  echo "Registered the MCP server with Claude Code. Open a new Claude Code session to use it."
else
  echo "Claude Code was not found. Register it in your MCP client with the command: $dir/aurora-dispatch"
fi

if ! command -v opencode >/dev/null 2>&1 && [ ! -x "$HOME/.opencode/bin/opencode" ]; then
  echo "Installing opencode (the worker harness)..."
  # A failure here only warns: aurora-dispatch itself is already installed.
  curl -fsSL https://opencode.ai/install | bash || true
  if [ -x "$HOME/.opencode/bin/opencode" ]; then
    echo "Installed opencode. Open a new terminal to use it."
  else
    echo "Could not install opencode. Install it from https://opencode.ai to run tasks on models other than Claude accounts."
  fi
fi
echo "Next: log in to your model providers (opencode auth login), then ask your agent to connect your models."
