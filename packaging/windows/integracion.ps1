# Integración de Colmena con Windows: inicio con la sesión y regla del Firewall.
# Lo usan el instalador (colmena.iss) y install.ps1/uninstall.ps1. No necesita administrador
# salvo para la regla del Firewall.
#
#   integracion.ps1 -Accion CrearTarea  -Exe C:\ruta\colmena.exe [-Argumentos 'serve --listen 0.0.0.0:8420']
#   integracion.ps1 -Accion QuitarTarea
#   integracion.ps1 -Accion CrearRegla  -Exe C:\ruta\colmena.exe [-Puerto 8420]
#   integracion.ps1 -Accion QuitarRegla
#   integracion.ps1 -Accion Estado
#
# Colmena todavía no es un servicio de Windows: se inicia como programa normal, oculto,
# con una tarea programada «al iniciar sesión» del usuario actual.
[CmdletBinding()]
param(
    [Parameter(Mandatory)][ValidateSet('CrearTarea', 'QuitarTarea', 'CrearRegla', 'QuitarRegla', 'Estado')][string]$Accion,
    [string]$Exe,
    [string]$Argumentos = 'serve',
    [ValidateRange(1024, 65535)][int]$Puerto = 8420,
    [string]$Nombre = 'Colmena'
)
$ErrorActionPreference = 'Stop'
$reglaNombre = "$Nombre (red local)"
$atajoInicio = Join-Path ([Environment]::GetFolderPath('Startup')) "$Nombre.lnk"

function Test-Administrador {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    ([Security.Principal.WindowsPrincipal]$id).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

function Resolve-Ejecutable {
    if (-not $Exe -or -not (Test-Path -LiteralPath $Exe -PathType Leaf)) { throw "Indica con -Exe la ruta de colmena.exe (no existe: '$Exe')." }
    (Resolve-Path -LiteralPath $Exe).Path
}

function New-AccionColmena([string]$ruta) {
    $comando = "& '" + $ruta.Replace("'", "''") + "' $Argumentos"
    $powershell = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
    $linea = '-NoProfile -NonInteractive -WindowStyle Hidden -ExecutionPolicy Bypass -Command "' + $comando.Replace('"', '\"') + '"'
    New-ScheduledTaskAction -Execute $powershell -Argument $linea -WorkingDirectory (Split-Path $ruta)
}

function Install-TareaInicio {
    $ruta = Resolve-Ejecutable
    # Solo opciones de Colmena: letras, números y los signos de «--listen 0.0.0.0:8420» o «--data "C:\ruta"».
    # Se comprueba antes del try: un valor no válido nunca debe llegar al acceso directo de respaldo.
    if ($Argumentos -notmatch '^[\w\s:.\-"\\/]*$') { throw "Argumentos no válidos: $Argumentos" }
    $usuario = [Security.Principal.WindowsIdentity]::GetCurrent().Name
    try {
        $accion = New-AccionColmena $ruta
        $disparador = New-ScheduledTaskTrigger -AtLogOn -User $usuario
        # Sin límite de tiempo (por defecto Windows cierra las tareas a las 72 h) y con reintentos si cae.
        $ajustes = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -AllowStartIfOnBatteries `
            -DontStopIfGoingOnBatteries -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1) `
            -MultipleInstances IgnoreNew -StartWhenAvailable
        $principal = New-ScheduledTaskPrincipal -UserId $usuario -LogonType Interactive -RunLevel Limited
        Register-ScheduledTask -TaskName $Nombre -Action $accion -Trigger $disparador -Settings $ajustes `
            -Principal $principal -Description 'Inicia Colmena, el gestor de servidores de juegos, al abrir sesión.' -Force | Out-Null
        if (Test-Path -LiteralPath $atajoInicio) { Remove-Item -LiteralPath $atajoInicio -Force }
        Write-Host "Tarea programada '$Nombre' creada: Colmena se inicia al abrir sesión ($usuario)."
    } catch {
        # Algunas cuentas no pueden crear tareas con disparador de sesión sin ser administradoras.
        Write-Warning "No se pudo crear la tarea programada ($($_.Exception.Message)). Se usa la carpeta Inicio."
        $shell = New-Object -ComObject WScript.Shell
        $atajo = $shell.CreateShortcut($atajoInicio)
        $atajo.TargetPath = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
        $atajo.Arguments = '-NoProfile -NonInteractive -WindowStyle Hidden -ExecutionPolicy Bypass -Command "& ''' + $ruta.Replace("'", "''") + "' $Argumentos" + '"'
        $atajo.WorkingDirectory = Split-Path $ruta
        $atajo.WindowStyle = 7
        $atajo.Save()
        Write-Host "Acceso directo de inicio creado: $atajoInicio"
    }
}

function Uninstall-TareaInicio {
    if (Get-ScheduledTask -TaskName $Nombre -ErrorAction SilentlyContinue) {
        Unregister-ScheduledTask -TaskName $Nombre -Confirm:$false
        Write-Host "Tarea programada '$Nombre' eliminada."
    }
    if (Test-Path -LiteralPath $atajoInicio) {
        Remove-Item -LiteralPath $atajoInicio -Force
        Write-Host 'Acceso directo de inicio eliminado.'
    }
}

function Install-Regla {
    if (-not (Test-Administrador)) { throw 'La regla del Firewall necesita permisos de administrador.' }
    $ruta = Resolve-Ejecutable
    Get-NetFirewallRule -DisplayName $reglaNombre -ErrorAction SilentlyContinue | Remove-NetFirewallRule
    # Solo redes privadas y solo equipos de la misma subred; nunca desde Internet.
    New-NetFirewallRule -DisplayName $reglaNombre -Direction Inbound -Action Allow -Program $ruta -Protocol TCP `
        -LocalPort $Puerto -Profile Private -RemoteAddress LocalSubnet `
        -Description 'Permite abrir el panel de Colmena desde otros equipos de la red local.' | Out-Null
    Write-Host "Regla del Firewall '$reglaNombre' creada (TCP $Puerto, red privada, solo subred local)."
}

function Uninstall-Regla {
    $reglas = Get-NetFirewallRule -DisplayName $reglaNombre -ErrorAction SilentlyContinue
    if (-not $reglas) { return }
    if (-not (Test-Administrador)) { throw 'Quitar la regla del Firewall necesita permisos de administrador.' }
    $reglas | Remove-NetFirewallRule
    Write-Host "Regla del Firewall '$reglaNombre' eliminada."
}

switch ($Accion) {
    'CrearTarea'  { Install-TareaInicio }
    'QuitarTarea' { Uninstall-TareaInicio }
    'CrearRegla'  { Install-Regla }
    'QuitarRegla' { Uninstall-Regla }
    'Estado' {
        $t = Get-ScheduledTask -TaskName $Nombre -ErrorAction SilentlyContinue
        Write-Host ('Tarea programada: ' + $(if ($t) { $t.State } else { 'no existe' }))
        Write-Host ('Acceso directo en Inicio: ' + $(if (Test-Path -LiteralPath $atajoInicio) { 'sí' } else { 'no' }))
        Write-Host ('Regla del Firewall: ' + $(if (Get-NetFirewallRule -DisplayName $reglaNombre -ErrorAction SilentlyContinue) { 'sí' } else { 'no' }))
    }
}
