# Abre Colmena en el navegador. Si todavía no está en marcha, la arranca (oculta) antes.
# Es lo que ejecuta el acceso directo «Abrir Colmena» y el Abrir-Colmena.cmd de la versión portable.
[CmdletBinding()]
param(
    [string]$Exe = (Join-Path $PSScriptRoot 'colmena.exe'),
    # Carpeta de datos; vacío usa la habitual (%LOCALAPPDATA%\Colmena). La versión portable pasa la suya.
    [string]$Datos = '',
    [ValidateRange(1024, 65535)][int]$Puerto = 8420,
    # Dónde escuchar al arrancar; por defecto solo este equipo. 0.0.0.0:8420 abre a la red local.
    [string]$Escucha = '',
    # Solo arranca Colmena (sin abrir el navegador); útil en pruebas y scripts.
    [switch]$SinNavegador
)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$url = "http://127.0.0.1:$Puerto"

function Test-Colmena {
    try { (Invoke-WebRequest -Uri "$url/api/health" -UseBasicParsing -TimeoutSec 2).StatusCode -eq 200 } catch { $false }
}

function Show-Error([string]$texto) {
    Add-Type -AssemblyName System.Windows.Forms
    [void][System.Windows.Forms.MessageBox]::Show($texto, 'Colmena', 'OK', 'Error')
}

if (-not (Test-Colmena)) {
    if (-not (Test-Path -LiteralPath $Exe -PathType Leaf)) { Show-Error "No se encuentra colmena.exe en:`n$Exe"; exit 1 }
    if (-not $Escucha) { $Escucha = "127.0.0.1:$Puerto" }
    $opciones = "serve --listen $Escucha"
    if ($Datos) { $opciones += " --data `"$Datos`"" }
    Start-Process -FilePath $Exe -ArgumentList $opciones -WorkingDirectory (Split-Path $Exe) -WindowStyle Hidden
    $listo = $false
    for ($i = 0; $i -lt 40 -and -not $listo; $i++) {
        Start-Sleep -Milliseconds 500
        $listo = Test-Colmena
    }
    if (-not $listo) {
        Show-Error "Colmena no respondió en $url.`nQuizá ya hay otro Colmena abierto con otro puerto, o la carpeta de datos no se puede usar."
        exit 1
    }
}
if (-not $SinNavegador) { Start-Process $url }
