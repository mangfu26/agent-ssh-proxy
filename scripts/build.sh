#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
all_platforms=false
skip_frontend=false
for arg in "$@"; do
  case "$arg" in
    --all) all_platforms=true ;;
    --skip-frontend) skip_frontend=true ;;
    *) echo "Usage: bash scripts/build.sh [--all] [--skip-frontend]" >&2; exit 2 ;;
  esac
done

if [[ "$skip_frontend" == false ]]; then
  (cd web && npm ci && npm run build)
fi

export CGO_ENABLED=0
mkdir -p dist
if [[ "$all_platforms" == true ]]; then
  targets=(windows/amd64 windows/arm64 linux/amd64 linux/arm64 darwin/amd64 darwin/arm64)
else
  targets=("$(go env GOHOSTOS)/$(go env GOHOSTARCH)")
fi

# 命名契约：二进制文件名固定为 agent-ssh-proxy（Windows 加 .exe），
# 禁止追加平台、架构或版本号后缀；平台信息只放在 dist/ 下的子目录名中。
# CI（.github/workflows/check.yml）会校验产物文件名，改动前先同步该检查。
binary_name="agent-ssh-proxy"
for target in "${targets[@]}"; do
  export GOOS="${target%/*}" GOARCH="${target#*/}"
  suffix=""
  [[ "$GOOS" != windows ]] || suffix=".exe"
  output="dist/${GOOS}-${GOARCH}/${binary_name}${suffix}"
  echo "Building $output"
  mkdir -p "dist/${GOOS}-${GOARCH}"
  go build -trimpath -ldflags '-s -w' -o "$output" ./cmd/agent-ssh-proxy
done
