param(
    [switch]$AllPlatforms,
    [switch]$SkipFrontend,
    [string]$Version = ''
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$previous = Get-Location
$savedGoos = $env:GOOS
$savedGoarch = $env:GOARCH
$savedCgo = $env:CGO_ENABLED

try {
    Set-Location $root
    if (-not $SkipFrontend) {
        Push-Location (Join-Path $root 'web')
        try {
            npm ci
            if ($LASTEXITCODE -ne 0) { throw 'Frontend dependency installation failed.' }
            npm run build
            if ($LASTEXITCODE -ne 0) { throw 'Frontend build failed.' }
        } finally {
            Pop-Location
        }
    }

    $env:CGO_ENABLED = '0'
    New-Item -ItemType Directory -Force -Path (Join-Path $root 'dist') | Out-Null
    if ($AllPlatforms) {
        $targets = @(
            @('windows', 'amd64'), @('windows', 'arm64'),
            @('linux', 'amd64'), @('linux', 'arm64'),
            @('darwin', 'amd64'), @('darwin', 'arm64')
        )
    } else {
        $hostOS = go env GOHOSTOS
        if ($LASTEXITCODE -ne 0) { throw 'Cannot determine host OS.' }
        $hostArch = go env GOHOSTARCH
        if ($LASTEXITCODE -ne 0) { throw 'Cannot determine host architecture.' }
        $targets = ,@($hostOS.Trim(), $hostArch.Trim())
    }

    # 命名契约：二进制文件名固定为 agent-ssh-proxy（Windows 加 .exe），
    # 禁止追加平台、架构或版本号后缀；平台信息只放在 dist/ 下的子目录名中。
    # 发版流水线（.github/workflows/release.yml）会校验产物文件名，改动前先同步该检查。
    $binaryName = 'agent-ssh-proxy'
    # 默认使用 internal/core/types.go 中的 Version；传入 -Version 时按发版流水线的
    # 方式用 ldflags 覆盖，二进制启动横幅与 /healthz 会显示该版本。
    $ldflags = '-s -w'
    if (-not [string]::IsNullOrWhiteSpace($Version)) {
        $ldflags = "-s -w -X agent-ssh-proxy/internal/core.Version=$Version"
    }
    foreach ($target in $targets) {
        $env:GOOS = $target[0]
        $env:GOARCH = $target[1]
        $suffix = if ($env:GOOS -eq 'windows') { '.exe' } else { '' }
        $output = "dist/$($env:GOOS)-$($env:GOARCH)/$binaryName$suffix"
        Write-Host "Building $output"
        New-Item -ItemType Directory -Force -Path (Join-Path $root "dist/$($env:GOOS)-$($env:GOARCH)") | Out-Null
        go build -trimpath -ldflags $ldflags -o (Join-Path $root $output) ./cmd/agent-ssh-proxy
        if ($LASTEXITCODE -ne 0) { throw "Build failed: $output" }
    }
} finally {
    $env:GOOS = $savedGoos
    $env:GOARCH = $savedGoarch
    $env:CGO_ENABLED = $savedCgo
    Set-Location $previous
}
