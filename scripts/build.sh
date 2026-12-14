#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."
all_platforms=false
skip_frontend=false
version=""
usage() {
  echo "Usage: bash scripts/build.sh [--all] [--skip-frontend] [--version <ver>]" >&2
  exit 2
}
while [[ $# -gt 0 ]]; do
  case "$1" in
    --all) all_platforms=true ;;
    --skip-frontend) skip_frontend=true ;;
    --version)
      [[ $# -ge 2 && -n "$2" ]] || usage
      version="$2"
      shift
      ;;
    *) usage ;;
  esac
  shift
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
# 发版流水线（.github/workflows/release.yml）会校验产物文件名，改动前先同步该检查。
binary_name="agent-ssh-proxy"
# 默认使用 internal/core/types.go 中的 Version；传入 --version 时按发版流水线的
# 方式用 ldflags 覆盖，二进制启动横幅与 /healthz 会显示该版本。
ldflags='-s -w'
if [[ -n "$version" ]]; then
  ldflags="-s -w -X agent-ssh-proxy/internal/core.Version=${version}"
fi
for target in "${targets[@]}"; do
  export GOOS="${target%/*}" GOARCH="${target#*/}"
  suffix=""
  [[ "$GOOS" != windows ]] || suffix=".exe"
  output="dist/${GOOS}-${GOARCH}/${binary_name}${suffix}"
  echo "Building $output"
  mkdir -p "dist/${GOOS}-${GOARCH}"
  go build -trimpath -ldflags "$ldflags" -o "$output" ./cmd/agent-ssh-proxy
done
