# Instala Colmena en Windows sin el instalador gráfico. No hace falta ser administrador.
#
#   irm https://github.com/skulls562/colmena/releases/latest/download/install.ps1 -OutFile install.ps1
#   powershell -ExecutionPolicy Bypass -File .\install.ps1 [-Inicio] [-RedLocal] [-Https] [-TodosLosUsuarios]
#
# Descarga la versión publicada, comprueba su huella SHA-256 contra el archivo SHA256SUMS de la
# misma versión, copia Colmena y su aplicación, crea el acceso directo «Colmena» en el menú Inicio y, si lo
# pides, el inicio automático al abrir sesión (tarea programada, no un servicio de Windows).
[CmdletBinding()]
param(
    # «latest» o un número como 0.1.0.
    [string]$Version = 'latest',
    [string]$Repo = 'skulls562/colmena',
    # Por defecto %LOCALAPPDATA%\Programs\Colmena (sin administrador); con -TodosLosUsuarios, Archivos de programa.
    [string]$Destino = '',
    [switch]$TodosLosUsuarios,
    # Iniciar Colmena al abrir sesión.
    [switch]$Inicio,
    # Escuchar en toda la red local y abrir el puerto en el Firewall (solo redes privadas). Necesita administrador.
    [switch]$RedLocal,
    # Cifrar con un certificado propio (--https); recomendado con -RedLocal. El navegador avisará la primera vez.
    [switch]$Https,
    # Carpeta para los servidores nuevos, por ejemplo D:\Servidores; nueva o vacía. Sin esto, dentro de los datos de Colmena.
    [string]$CarpetaServidores = '',
    [ValidateRange(1024, 65535)][int]$Puerto = 8420,
    # Usar un colmena.exe que ya tienes en lugar de descargarlo (no se comprueba la huella), con el
    # colmena-app-windows-amd64.exe que haya a su lado.
    [string]$Binario = '',
    # Usar los scripts de apoyo (integracion.ps1, uninstall.ps1) y el icono que están junto a este
    # script, en una copia del repositorio. Sin esto, o -Binario, se descargan y se comprueban con SHA256SUMS.
    [switch]$Local,
    # Para pruebas: otra carpeta o dirección con los archivos de la versión.
    [string]$BaseUrl = ''
)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'   # la barra de progreso hace muy lenta la descarga en PowerShell 5.1
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

function Test-Administrador {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    ([Security.Principal.WindowsPrincipal]$id).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
}

if ($env:PROCESSOR_ARCHITECTURE -notin 'AMD64', 'ARM64') { throw "Arquitectura no compatible: $env:PROCESSOR_ARCHITECTURE (solo 64 bits)." }
if (($TodosLosUsuarios -or $RedLocal) -and -not (Test-Administrador)) {
    throw '-TodosLosUsuarios y -RedLocal necesitan una consola de PowerShell abierta como administrador.'
}
if ($Version -ne 'latest' -and $Version -notmatch '^[0-9]+\.[0-9]+\.[0-9]+([-+][A-Za-z0-9.+-]+)?$') { throw "Versión no válida: $Version" }
if ($Repo -notmatch '^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$') { throw "Repositorio no válido: $Repo" }
if (-not $Destino) {
    $Destino = if ($TodosLosUsuarios) { Join-Path $env:ProgramFiles 'Colmena' } else { Join-Path $env:LOCALAPPDATA 'Programs\Colmena' }
}

if (-not $BaseUrl) {
    $BaseUrl = if ($Version -eq 'latest') { "https://github.com/$Repo/releases/latest/download" } else { "https://github.com/$Repo/releases/download/v$Version" }
}
$tmp = Join-Path ([IO.Path]::GetTempPath()) ('colmena-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tmp | Out-Null

try {
    function Get-Archivo([string]$nombre) {
        $salida = Join-Path $tmp $nombre
        if ($BaseUrl -match '^https?://') { Invoke-WebRequest -Uri "$BaseUrl/$nombre" -OutFile $salida -UseBasicParsing }
        else { Copy-Item -LiteralPath (Join-Path $BaseUrl $nombre) -Destination $salida }
        $salida
    }

    # SHA256SUMS se descarga la primera vez que hace falta comprobar algo.
    $sumas = $null
    function Get-Verificado([string]$nombre) {
        if ($null -eq $script:sumas) {
            Write-Host 'Descargando SHA256SUMS...'
            $script:sumas = @{}
            foreach ($linea in Get-Content -LiteralPath (Get-Archivo 'SHA256SUMS')) {
                if ($linea -match '^([0-9a-fA-F]{64}) [ *](.+)$') { $script:sumas[$Matches[2]] = $Matches[1].ToLower() }
            }
        }
        if (-not $script:sumas.ContainsKey($nombre)) { throw "$nombre no aparece en SHA256SUMS; no se instala." }
        $ruta = Get-Archivo $nombre
        $real = (Get-FileHash -LiteralPath $ruta -Algorithm SHA256).Hash.ToLower()
        if ($real -ne $script:sumas[$nombre]) { throw "La huella de $nombre no coincide (esperada $($script:sumas[$nombre]), real $real). No se instala." }
        $ruta
    }

    # Los scripts de apoyo vienen de la misma versión y se comprueban como el binario. Solo se usan los de al
    # lado si lo pides (-Local o -Binario): un archivo suelto en la carpeta (por ejemplo, Descargas) no es de fiar.
    function Get-Apoyo([string]$nombre) {
        if (($Local -or $Binario) -and $PSScriptRoot) {
            $ruta = Join-Path $PSScriptRoot $nombre
            if (Test-Path -LiteralPath $ruta) { return $ruta }
        }
        Get-Verificado $nombre
    }

    if ($Binario) {
        if (-not (Test-Path -LiteralPath $Binario -PathType Leaf)) { throw "No existe $Binario" }
        $exeOrigen = $Binario
        $appOrigen = Join-Path (Split-Path (Resolve-Path -LiteralPath $Binario).Path) 'colmena-app-windows-amd64.exe'
        if (-not (Test-Path -LiteralPath $appOrigen -PathType Leaf)) { throw "Falta $appOrigen" }
    } else {
        Write-Host 'Descargando Colmena y comprobando su huella...'
        $exeOrigen = Get-Verificado 'colmena-windows-amd64.exe'
        $appOrigen = Get-Verificado 'colmena-app-windows-amd64.exe'
    }
    $scripts = 'integracion.ps1', 'uninstall.ps1', 'colmena.ico' | ForEach-Object { @{ Nombre = $_; Ruta = (Get-Apoyo $_) } }

    $exeDestino = Join-Path $Destino 'colmena.exe'
    $appDestino = Join-Path $Destino 'colmena-app.exe'
    $enMarcha = Get-Process -Name colmena -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exeDestino }
    if ($enMarcha) { throw "Colmena está en marcha desde $exeDestino. Para sus servidores desde el panel y ciérrala antes de actualizar." }

    New-Item -ItemType Directory -Force -Path $Destino | Out-Null
    if (Test-Path -LiteralPath $appDestino) { # la ventana no guarda nada: se cierra sola
        Start-Process -FilePath $appDestino -ArgumentList '--quit', '--port', $Puerto -Wait
        Start-Sleep -Seconds 1
    }
    Copy-Item -LiteralPath $exeOrigen -Destination $exeDestino -Force
    Copy-Item -LiteralPath $appOrigen -Destination $appDestino -Force
    Remove-Item -LiteralPath (Join-Path $Destino 'abrir-colmena.ps1') -Force -ErrorAction SilentlyContinue # el de antes
    foreach ($s in $scripts) { Copy-Item -LiteralPath $s.Ruta -Destination (Join-Path $Destino $s.Nombre) -Force }
    Write-Host "Colmena instalada en $Destino"

    $escucha = if ($RedLocal) { "0.0.0.0:$Puerto" } else { "127.0.0.1:$Puerto" }
    $integracion = Join-Path $Destino 'integracion.ps1'
    $url = if ($Https) { "https://127.0.0.1:$Puerto" } else { "http://127.0.0.1:$Puerto" }
    $opcionesServe = "serve --listen $escucha" + $(if ($Https) { ' --https' })

    $menu = if ($TodosLosUsuarios) { [Environment]::GetFolderPath('CommonPrograms') } else { [Environment]::GetFolderPath('Programs') }
    Remove-Item -LiteralPath (Join-Path $menu 'Abrir Colmena.lnk') -Force -ErrorAction SilentlyContinue # el de antes
    $atajo = (New-Object -ComObject WScript.Shell).CreateShortcut((Join-Path $menu 'Colmena.lnk'))
    $atajo.TargetPath = $appDestino
    $atajo.Arguments = "--listen $escucha" + $(if ($Https) { ' --https' })
    $atajo.WorkingDirectory = $Destino
    $atajo.Description = 'Tus servidores de juegos'
    $atajo.Save()
    Write-Host 'Acceso directo «Colmena» creado en el menú Inicio.'

    if ($CarpetaServidores) {
        & $exeDestino folder --set $CarpetaServidores
        if ($LASTEXITCODE -ne 0) { Write-Warning 'Colmena queda instalado con la carpeta de siempre; elige otra en Administración > Carpetas.' }
    }
    if ($Inicio) { & $integracion -Accion CrearTarea -Exe $exeDestino -Argumentos $opcionesServe }
    if ($RedLocal) { & $integracion -Accion CrearRegla -Exe $exeDestino -Puerto $Puerto }

    Write-Host ''
    Write-Host "Listo. Abre «Colmena» desde el menú Inicio o ve a $url"
    Write-Host 'La primera vez te pedirá crear el administrador (solo desde este equipo).'
    Write-Host "Para desinstalar: powershell -ExecutionPolicy Bypass -File `"$(Join-Path $Destino 'uninstall.ps1')`""
} finally {
    Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
}
