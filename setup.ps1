# setup.ps1 - Bootstrap instalador de DSH Sidebar Wake para Windows
# Uso: irm https://raw.githubusercontent.com/alzari555/dsh-sidebar/main/setup.ps1 | iex

$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

Write-Host "=========================================" -ForegroundColor Cyan
Write-Host "    Instalador DSH Sidebar Bridge (Win)   " -ForegroundColor Cyan
Write-Host "=========================================" -ForegroundColor Cyan

# 1. Rutas base
$dshHome = if ($env:DSH_HOME) { $env:DSH_HOME } else { Join-Path $env:USERPROFILE ".dsh" }
$binDir = Join-Path $dshHome "bin"
$hostExe = Join-Path $binDir "dsh-wake.exe"
$manifestPath = Join-Path $binDir "dsh_wake.json"

if (-not (Test-Path $binDir)) {
    New-Item -ItemType Directory -Path $binDir -Force | Out-Null
}

# 2. Arquitectura
$arch = if ([System.Environment]::Is64BitOperatingSystem) {
    if ($env:PROCESSOR_ARCHITECTURE -match "ARM") { "arm64" } else { "x64" }
} else {
    "x86"
}

if ($arch -eq "x86") {
    Write-Error "Arquitectura de 32 bits no soportada."
    return
}

# URLs posibles: primero en el repo (rama main), y como alternativa en Releases
$rawRepoUrl = "https://raw.githubusercontent.com/alzari555/dsh-sidebar/main/dist/win32-$arch/dsh-wake.exe"
$releaseUrl = "https://github.com/alzari555/dsh-sidebar/releases/latest/download/dsh-wake-win-$arch.exe"

Write-Host "[1/3] Descargando puente dsh-wake ($arch)..." -ForegroundColor Yellow

$downloadOk = $false
try {
    Invoke-WebRequest -Uri $rawRepoUrl -OutFile $hostExe -UseBasicParsing
    $downloadOk = $true
} catch {
    try {
        Invoke-WebRequest -Uri $releaseUrl -OutFile $hostExe -UseBasicParsing
        $downloadOk = $true
    } catch {}
}

if (-not $downloadOk -or -not (Test-Path $hostExe) -or (Get-Item $hostExe).Length -lt 1000) {
    # Fallback si se ejecuta desde una copia local del repositorio
    $localDist = Join-Path (Get-Location) "dist\win32-$arch\dsh-wake.exe"
    if (Test-Path $localDist) {
        Write-Host "  -> Usando binario local dist\win32-$arch\dsh-wake.exe..." -ForegroundColor DarkGray
        Copy-Item -Path $localDist -Destination $hostExe -Force
    } else {
        Write-Error "No se pudo descargar el puente dsh-wake ($arch) desde GitHub."
        return
    }
}

# 3. Registrar Native Messaging en Firefox
Write-Host "[2/3] Registrando host de Firefox (Native Messaging)..." -ForegroundColor Yellow

# Escapar barras invertidas para JSON
$escapedExe = $hostExe.Replace("\", "\\")
$manifestContent = @"
{
  "name": "dsh_wake",
  "description": "DeepSeek Harness Firefox Sidebar Bridge",
  "path": "$escapedExe",
  "type": "stdio",
  "allowed_extensions": [
    "dsh-sidebar-wake@local.addon"
  ]
}
"@

[System.IO.File]::WriteAllText($manifestPath, $manifestContent, [System.Text.Encoding]::UTF8)

# Escribir en el Registro de Windows (HKCU)
$regKey = "HKCU:\Software\Mozilla\NativeMessagingHosts\dsh_wake"
if (-not (Test-Path $regKey)) {
    New-Item -Path $regKey -Force | Out-Null
}
Set-ItemProperty -Path $regKey -Name "(Default)" -Value $manifestPath

# 4. Asegurar perfiles de navegadores basados en Firefox (Zen, LibreWolf, Waterfox)
$otherKeys = @(
    "HKCU:\Software\Zen Browser\NativeMessagingHosts\dsh_wake",
    "HKCU:\Software\LibreWolf\NativeMessagingHosts\dsh_wake",
    "HKCU:\Software\Waterfox\NativeMessagingHosts\dsh_wake"
)
foreach ($k in $otherKeys) {
    try {
        if (-not (Test-Path $k)) { New-Item -Path $k -Force | Out-Null }
        Set-ItemProperty -Path $k -Name "(Default)" -Value $manifestPath -ErrorAction SilentlyContinue
    } catch {}
}

Write-Host "[3/3] Verificando instalación..." -ForegroundColor Yellow
if (Test-Path $hostExe) {
    Write-Host "  -> Puente instalado en: $hostExe" -ForegroundColor DarkGray
    Write-Host "  -> Manifiesto registrado en: $manifestPath" -ForegroundColor DarkGray
}

Write-Host ""
Write-Host "=========================================================" -ForegroundColor Green
Write-Host " [OK] DSH Sidebar configurado exitosamente!              " -ForegroundColor Green
Write-Host " Ya podes volver a Firefox y la barra se activara sola.  " -ForegroundColor Green
Write-Host "=========================================================" -ForegroundColor Green
