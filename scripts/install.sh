#!/bin/sh
# Offline only; Python is used for safe archive reads and atomic replacement.
set -eu
case "$(uname -s)" in
  Linux|Darwin) ;;
  *) printf '%s\n' 'Use install.ps1 on Windows; supported POSIX hosts: Linux/macOS.' >&2; exit 1 ;;
esac
command -v python3 >/dev/null 2>&1 || { printf '%s\n' 'Python 3.9+ is required for installation only.' >&2; exit 1; }
SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
exec python3 "$SCRIPT_DIR/install.py" "$@"
