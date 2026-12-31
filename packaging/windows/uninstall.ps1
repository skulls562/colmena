# Desinstala Colmena instalada con install.ps1. NO borra tus datos (servidores, mundos, cuentas)
# salvo que lo pidas con -BorrarDatos. Las carpetas que elegiste para tus servidores no se borran nunca.
#
#   powershell -ExecutionPolicy Bypass -File "%LOCALAPPDATA%\Programs\Colmena\uninstall.ps1" [-BorrarDatos]
[CmdletBinding()]
param(
    # Carpeta donde se instaló; por defecto, la de este mismo script.
    [string]$Destino,
    # Borra también la carpeta de datos (%LOCALAPPDATA%\Colmena o la de -Datos). No se puede deshacer.
    [switch]$BorrarDatos,
    [string]$Datos = (Join-Path $env:LOCALAPPDATA 'Colmena'),
    # No preguntar al borrar los datos.
    [switch]$Si,
    # Puerto del panel (0 lo deduce del acceso directo o usa 8420).
    [ValidateRange(0, 65535)][int]$Puerto = 0
)
$ErrorActionPreference = 'Stop'
# Aquí y no como valor por defecto: con -File, Windows PowerShell 5.1 aún tiene $PSScriptRoot vacío en param().
if (-not $Destino) { $Destino = $PSScriptRoot }
if (-not $Destino -or -not (Test-Path -LiteralPath (Join-Path $Destino 'colmena.exe'))) {
    throw "No hay una instalación de Colmena en '$Destino'. Usa -Destino <carpeta>."
}
$Destino = (Resolve-Path -LiteralPath $Destino).Path
$exe = Join-Path $Destino 'colmena.exe'

# Cierra la ventana y apaga este Colmena guardando los mundos.
$app = Join-Path $Destino 'colmena-app.exe'
if ($Puerto -eq 0) {
    $Puerto = 8420
    $shell = New-Object -ComObject WScript.Shell
    foreach ($menu in [Environment]::GetFolderPath('Programs'), [Environment]::GetFolderPath('CommonPrograms')) {
        $atajo = Join-Path $menu 'Colmena.lnk'
        if (Test-Path -LiteralPath $atajo) {
            $lnk = $shell.CreateShortcut($atajo)
            if ($lnk.TargetPath -eq $app -and $lnk.Arguments -match '(?:--listen\s+\S*:|--port\s+)(\d+)') {
                $Puerto = [int]$Matches[1]
                break
            }
        }
    }
}
if (Test-Path -LiteralPath $app) { Start-Process -FilePath $app -ArgumentList '--quit', '--stop', '--port', $Puerto -Wait }
$enMarcha = Get-Process -Name colmena -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exe }
if ($enMarcha) { throw 'Colmena está en marcha. Para sus servidores desde el panel y ciérrala antes de desinstalar.' }

$integracion = Join-Path $Destino 'integracion.ps1'
& $integracion -Accion QuitarTarea
try { & $integracion -Accion QuitarRegla } catch { Write-Warning "No se quitó la regla del Firewall: $($_.Exception.Message)" }

foreach ($menu in [Environment]::GetFolderPath('Programs'), [Environment]::GetFolderPath('CommonPrograms')) {
    foreach ($nombre in 'Colmena.lnk', 'Abrir Colmena.lnk') {
        $atajo = Join-Path $menu $nombre
        if (Test-Path -LiteralPath $atajo) { Remove-Item -LiteralPath $atajo -Force -ErrorAction SilentlyContinue }
    }
}

if ($BorrarDatos) {
    if (Test-Path -LiteralPath $Datos) {
        if (-not $Si) {
            $r = Read-Host "Se borrará '$Datos' con los servidores y mundos que guardas ahí y las cuentas. Escribe BORRAR para confirmar"
            if ($r -cne 'BORRAR') { throw 'Cancelado: no se borró nada más.' }
        }
        Remove-Item -LiteralPath $Datos -Recurse -Force
        Write-Host "Datos borrados: $Datos"
    }
} else {
    Write-Host "Tus datos se conservan en: $Datos"
}

# Este script vive dentro de la carpeta que se va a borrar: se programa el borrado al terminar.
$destinoSeguro = "'" + [regex]::Replace($Destino, "['\u2018-\u201b]", '$0$0') + "'"
$limpieza = "Start-Sleep -Seconds 2; Remove-Item -LiteralPath $destinoSeguro -Recurse -Force -ErrorAction SilentlyContinue"
$encoded = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($limpieza))
Start-Process -FilePath (Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe') `
    -ArgumentList '-NoProfile', '-NonInteractive', '-WindowStyle', 'Hidden', '-EncodedCommand', $encoded -WindowStyle Hidden
Write-Host 'Colmena desinstalada.'
