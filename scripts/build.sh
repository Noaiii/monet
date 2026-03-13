#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd -- "${script_dir}/.." && pwd)"

output="${OUTPUT:-${repo_root}/monet}"
package_path="${PACKAGE:-./cmd/monet}"
go_cache="${GOCACHE:-/tmp/monet-go-build-cache}"

mkdir -p "${go_cache}"
mkdir -p "$(dirname -- "${output}")"

echo "building ${package_path} -> ${output}"
(
	cd "${repo_root}"
	env GOCACHE="${go_cache}" go build -o "${output}" "${package_path}"
)
echo "build complete: ${output}"
