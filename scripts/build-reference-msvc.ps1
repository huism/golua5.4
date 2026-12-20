# build-reference-msvc.ps1 — build the official Lua 5.4.9 reference
# implementation natively on Windows with the MSVC toolchain.
#
# Why: lua.org distributes no official Windows binary, so the official
# Windows branch (LUA_USE_WINDOWS — auto-enabled for _WIN32, luaconf.h
# v5.4.9:50-51) had no empirical capture (registered boundaries:
# docs/compatibility/platform.md «已知平台边界», KI-053/KI-054). MSVC is
# the official Windows toolchain: building the fixed-version official
# source with it yields the authoritative Windows reference — reference
# hierarchy tier #1 (official implementation + official toolchain), per
# docs/compatibility/upstream.md.
#
# The build mirrors the official src/Makefile default CFLAGS
# (-O2 -DLUA_COMPAT_5_3). /MT (static CRT) keeps the reference binaries
# free of VCRUNTIME DLL dependencies so they run in arbitrary probe /
# CI contexts; all standard-library behavior is identical to /MD.
# Source lists are the official src/Makefile's: BASE_O (every l*.c
# except lua.c/luac.c) + lua.c -> lua.exe; + luac.c -> luac.exe.
#
# Usage:
#   powershell -NoProfile -ExecutionPolicy Bypass `
#     -File scripts/build-reference-msvc.ps1 [-RefDir DIR]
#   setup-reference.sh invokes this on Windows hosts (MINGW/MSYS/CYGWIN)
#   after the download + extract steps.
#
# Env overrides:
#   GOLUA54_REF_DIR   base directory of the reference checkout
#                     (default: $HOME/code/lua-ref)
#
# Exit codes: 0 = built + verified; 1 = environment/build/verify failure.

[CmdletBinding()]
param(
  [string]$RefDir = $(if ($env:GOLUA54_REF_DIR) { $env:GOLUA54_REF_DIR }
                      else { Join-Path $env:USERPROFILE "code\lua-ref" })
)

$ErrorActionPreference = "Stop"
$srcDir = Join-Path $RefDir "lua-5.4.9-src\lua-5.4.9\src"
if (-not (Test-Path (Join-Path $srcDir "lua.c"))) {
  Write-Error "reference source tree not found: $srcDir"
  Write-Error "run scripts/setup-reference.sh first (download + extract the official tarball)"
  exit 1
}

# --- locate the MSVC toolchain (vswhere; C++ x64/x86 toolset component) -----
$vswhere = Join-Path ${env:ProgramFiles(x86)} "Microsoft Visual Studio\Installer\vswhere.exe"
if (-not (Test-Path $vswhere)) {
  Write-Error "vswhere.exe not found - Visual Studio 2017+ with the 'Desktop development with C++' workload is required"
  exit 1
}
$vsPath = (& $vswhere -latest -products * -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath) |
  Select-Object -First 1
if ([string]::IsNullOrEmpty($vsPath)) {
  Write-Error "Visual Studio with the C++ toolset not found (vswhere matched no installation)"
  exit 1
}
$vcvars = Join-Path $vsPath "VC\Auxiliary\Build\vcvars64.bat"
if (-not (Test-Path $vcvars)) {
  Write-Error "vcvars64.bat not found: $vcvars"
  exit 1
}

# --- import the vcvars64 environment ---------------------------------------
# Temp-bat pattern (probe-verified 2026-12-21): version-independent quoting
# across PowerShell 5.1/7 — the bat lives in a space-free directory, so the
# cmd.exe invocation needs no quote escaping; the bat itself quotes the
# vcvars path natively.
$batDir = $env:ProgramData
if (-not $batDir -or -not (Test-Path $batDir)) { $batDir = $env:TEMP }
$tmpBat = Join-Path $batDir "golua54-vcvars-$PID.bat"
# The 2>nul swallows the vcvarsall-internal vswhere.exe probe noise
# (observed 2026-12-21: a non-fatal "'vswhere.exe' is not recognized"
# stderr line; INCLUDE/LIB/PATH import correctly regardless — the
# cl.exe availability check below guards a real import failure).
Set-Content -Path $tmpBat -Value "@call `"$vcvars`" >nul 2>nul`r`nset" -Encoding ASCII
try {
  $envLines = cmd.exe /c $tmpBat
} finally {
  Remove-Item $tmpBat -Force -ErrorAction SilentlyContinue
}
foreach ($line in $envLines) {
  if ($line -match '^([^=]+)=(.*)$') {
    Set-Item -Path "env:$($matches[1])" -Value $matches[2]
  }
}
if (-not (Get-Command cl.exe -ErrorAction SilentlyContinue)) {
  Write-Error "cl.exe not available after the vcvars64 import"
  exit 1
}
# cl.exe with no arguments writes its banner to stderr; under
# $ErrorActionPreference=Stop a redirected native stderr would throw
# (the PS 5.1 NativeCommandError trap) — relax locally for the probe.
$prevEAP = $ErrorActionPreference
$ErrorActionPreference = "Continue"
$clVersion = (& cl.exe 2>$null | Select-Object -First 1)
$ErrorActionPreference = $prevEAP
if (-not $clVersion) { $clVersion = "cl.exe available (vcvars64 imported)" }
Write-Output "compiler: $clVersion"

# --- compile + link (official src/Makefile source lists) ---------------------
Push-Location $srcDir
try {
  $cflags = @("/nologo", "/O2", "/W3", "/MT", "/DLUA_COMPAT_5_3", "/c")
  $baseSrc = @(Get-ChildItem -Filter "l*.c" |
    Where-Object { $_.Name -ne "lua.c" -and $_.Name -ne "luac.c" } |
    Select-Object -ExpandProperty Name)
  # BASE_O = CORE_O (20) + LIB_O (12) = 32 (official src/Makefile; the
  # tarball is SHA256-pinned, so an exact count catches tree drift).
  if ($baseSrc.Count -ne 32) {
    Write-Error "unexpected source set: $($baseSrc.Count) base files (official Makefile BASE_O is 32)"
    exit 1
  }

  & cl.exe @cflags @baseSrc "lua.c" "luac.c"
  if ($LASTEXITCODE -ne 0) {
    Write-Error "compilation failed (rc=$LASTEXITCODE)"
    exit 1
  }

  $baseObj = @($baseSrc | ForEach-Object { [IO.Path]::GetFileNameWithoutExtension($_) + ".obj" })
  & cl.exe "/nologo" "/Fe:lua.exe" "lua.obj" @baseObj
  if ($LASTEXITCODE -ne 0 -or -not (Test-Path "lua.exe")) {
    Write-Error "lua.exe link failed (rc=$LASTEXITCODE)"
    exit 1
  }
  & cl.exe "/nologo" "/Fe:luac.exe" "luac.obj" @baseObj
  if ($LASTEXITCODE -ne 0 -or -not (Test-Path "luac.exe")) {
    Write-Error "luac.exe link failed (rc=$LASTEXITCODE)"
    exit 1
  }

  # intermediates stay out of the reference tree
  Remove-Item $baseObj -Force
  Remove-Item "lua.obj", "luac.obj" -Force -ErrorAction SilentlyContinue

  # --- verify ----------------------------------------------------------------
  $luaExe = Join-Path $srcDir "lua.exe"
  $luacExe = Join-Path $srcDir "luac.exe"
  $ver = (& $luaExe -v)
  if ($LASTEXITCODE -ne 0 -or "$ver" -notmatch [regex]::Escape("Lua 5.4.9")) {
    Write-Error "verification failed: lua.exe -v -> `"$ver`" (rc=$LASTEXITCODE)"
    exit 1
  }
  Write-Output $ver
  $smoke = (& $luaExe -e "print(1+1)")
  if ("$smoke" -ne "2") {
    Write-Error "verification failed: lua.exe -e print(1+1) -> `"$smoke`""
    exit 1
  }
  $lver = (& $luacExe -v)
  if ($LASTEXITCODE -ne 0) {
    Write-Error "verification failed: luac.exe -v (rc=$LASTEXITCODE)"
    exit 1
  }
  Write-Output "reference ready (MSVC x64, /MT):"
  Write-Output "  lua:   $luaExe"
  Write-Output "  luac:  $luacExe"
  exit 0
} finally {
  Pop-Location
}