# Solo para CI (ci.yml): en una máquina desechable de Windows prueba el instalador gráfico en silencio (instalar, arrancar,
# actualizar encima y desinstalar) y install.ps1 contra la carpeta que se publicaría. No lo ejecutes en tu equipo.
#
#   packaging\windows\prueba-ci.ps1 -Anterior <setup.exe> -Nuevo <setup.exe> -Release <carpeta publicada>
param(
    [Parameter(Mandatory)][string]$Anterior,
    [Parameter(Mandatory)][string]$Nuevo,
    [Parameter(Mandatory)][string]$Release
)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
if ($env:GITHUB_ACTIONS -ne 'true') { throw 'Solo para GitHub Actions: instala y desinstala Colmena en este equipo.' }

$datos = Join-Path $env:LOCALAPPDATA 'Colmena'
$app = Join-Path $env:LOCALAPPDATA 'Programs\Colmena'
$exe = Join-Path $app 'colmena.exe'

function Invoke-Setup([string]$programa, [string[]]$opciones) {
    $p = Start-Process -FilePath $programa -ArgumentList (@('/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART') + $opciones) -PassThru -Wait
    if ($p.ExitCode -ne 0) { throw "$programa terminó con $($p.ExitCode)" }
}

# Arranca la Colmena instalada, espera a que conteste y la para.
function Test-Arranque([string]$programa, [string]$version) {
    $dice = & $programa version
    if ($dice -notlike "colmena $version *") { throw "Se esperaba la $version y dice: $dice" }
    $p = Start-Process -FilePath $programa -ArgumentList 'serve', '--listen', '127.0.0.1:8420' -WindowStyle Hidden -PassThru
    try {
        $listo = $false
        foreach ($i in 1..60) {
            if ($p.HasExited) { throw "Colmena $version se cerró sola ($($p.ExitCode))" }
            try {
                if ((Invoke-WebRequest -Uri 'http://127.0.0.1:8420/api/health' -UseBasicParsing -TimeoutSec 2).StatusCode -eq 200) { $listo = $true; break }
            } catch { Start-Sleep -Seconds 1 }
        }
        if (-not $listo) { throw "Colmena $version no contestó en /api/health" }
        Write-Host "Colmena $version atiende."
    } finally {
        if (-not $p.HasExited) { Stop-Process -Id $p.Id -Force; $p.WaitForExit() }
    }
}

function Assert-Datos {
    foreach ($f in 'colmena.db', 'marca') {
        if (-not (Test-Path -LiteralPath (Join-Path $datos $f))) { throw "Se perdieron los datos: falta $f" }
    }
}

# Espera a que desaparezca un archivo: los desinstaladores terminan de borrar desde otro proceso.
function Wait-Borrado([string]$ruta) {
    foreach ($i in 1..60) {
        if (-not (Test-Path -LiteralPath $ruta)) { return }
        Start-Sleep -Seconds 1
    }
    throw "Sigue ahí: $ruta"
}

Write-Host '== Instalador: instalar en silencio'
$tareas = '/CURRENTUSER', '/MERGETASKS="!inicio,!redjuego,!escritorio"'
Invoke-Setup $Anterior $tareas
Test-Arranque $exe '0.0.1'
Set-Content -LiteralPath (Join-Path $datos 'marca') -Value 'x'
Assert-Datos

Write-Host '== Instalador: actualizar encima'
Invoke-Setup $Nuevo $tareas
Test-Arranque $exe '0.0.2'
Assert-Datos

Write-Host '== Instalador: desinstalar'
Invoke-Setup (Join-Path $app 'unins000.exe') @()
Wait-Borrado $exe
Assert-Datos

Write-Host '== install.ps1 con lo que publica la release'
# Con Windows PowerShell 5.1, como lo ejecuta quien lo descarga.
powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $Release 'install.ps1') -BaseUrl (Resolve-Path $Release).Path
if ($LASTEXITCODE -ne 0) { throw 'install.ps1 falló' }
foreach ($f in 'colmena.exe', 'colmena-app.exe', 'integracion.ps1', 'uninstall.ps1', 'colmena.ico') {
    if (-not (Test-Path -LiteralPath (Join-Path $app $f))) { throw "install.ps1 no dejó $f" }
}
Test-Arranque $exe '0.0.2'

powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $app 'uninstall.ps1')
if ($LASTEXITCODE -ne 0) { throw 'uninstall.ps1 falló' }
Wait-Borrado $exe
Assert-Datos
Write-Host 'Todo correcto.'
