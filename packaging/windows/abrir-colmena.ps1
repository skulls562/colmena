# Abre Colmena en el navegador. Si todavía no está en marcha, la arranca (oculta) antes.
# Es lo que ejecuta el acceso directo «Abrir Colmena» y el Abrir-Colmena.cmd de la versión portable.
[CmdletBinding()]
param(
    # colmena.exe; vacío usa el que está junto a este script.
    [string]$Exe = '',
    # Carpeta de datos; vacío usa la habitual (%LOCALAPPDATA%\Colmena). La versión portable pasa la suya.
    [string]$Datos = '',
    [ValidateRange(1024, 65535)][int]$Puerto = 8420,
    # Dónde escuchar al arrancar; por defecto solo este equipo. 0.0.0.0:8420 abre a la red local.
    [string]$Escucha = '',
    # Arrancarla con --https. El navegador avisará de que no conoce el certificado: docs/INSTALACION.md, «HTTPS propio».
    [switch]$Https,
    # Solo arranca Colmena (sin abrir el navegador); útil en pruebas y scripts.
    [switch]$SinNavegador
)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$url = "http://127.0.0.1:$Puerto"
# Aquí y no como valor por defecto: con -File, en param() Windows PowerShell 5.1 aún no sabe $PSScriptRoot.
if (-not $Exe) { $Exe = Join-Path $PSScriptRoot 'colmena.exe' }

# Lo que escucha donde llega el navegador y no es un Colmena de esta misma cuenta. Cualquier otra cuenta del
# equipo puede ocupar antes el puerto e imitar la página de entrada para quedarse la contraseña. De un proceso
# ajeno, Windows no dice el dueño: sin respuesta, no es de fiar.
function Get-Ajeno([switch]$DebeHaber) {
    $yo = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
    $oyentes = Get-NetTCPConnection -State Listen -LocalPort $Puerto -ErrorAction SilentlyContinue |
        Where-Object { $_.LocalAddress -in '127.0.0.1', '0.0.0.0', '::' }
    if ($DebeHaber -and -not $oyentes) { return 'no se sabe cuál' }
    foreach ($id in $oyentes.OwningProcess | Select-Object -Unique) {
        $proceso = Get-CimInstance Win32_Process -Filter "ProcessId=$id" -ErrorAction SilentlyContinue
        if (-not $proceso) { return "proceso $id" }
        $sid = (Invoke-CimMethod -InputObject $proceso -MethodName GetOwnerSid -ErrorAction SilentlyContinue).Sid
        if ($sid -ne $yo -or $proceso.Name -notlike 'colmena*.exe') { return "$($proceso.Name), proceso $id" }
    }
}

function Assert-Propio([switch]$DebeHaber) {
    $ajeno = Get-Ajeno -DebeHaber:$DebeHaber
    if (-not $ajeno) { return }
    Show-Error ("En el puerto $Puerto escucha un programa que no es tu Colmena ($ajeno). No se abre: podría ser una página " +
        "falsa que imite la entrada para quedarse tu contraseña.`n`nSi es el Colmena de otra cuenta de este equipo, o lo abriste " +
        "como administrador, entra tú en $url.")
    exit 1
}

# Colmena puede estar en marcha con o sin HTTPS, lo diga o no este acceso directo. Cuando cifra, contesta 400 a una
# petición sin cifrar: así se sabe sin tener que fiarse aquí del certificado. De quién es el puerto lo mira Assert-Propio.
function Test-Colmena {
    $script:url = "http://127.0.0.1:$Puerto"
    try { return (Invoke-WebRequest -Uri "$url/api/health" -UseBasicParsing -TimeoutSec 2).StatusCode -eq 200 }
    catch { if ([int]$_.Exception.Response.StatusCode -ne 400) { return $false } }
    $script:url = "https://127.0.0.1:$Puerto"
    $true
}

function Show-Error([string]$texto) {
    Add-Type -AssemblyName System.Windows.Forms
    [void][System.Windows.Forms.MessageBox]::Show($texto, 'Colmena', 'OK', 'Error')
}

Assert-Propio
if (-not (Test-Colmena)) {
    if (-not (Test-Path -LiteralPath $Exe -PathType Leaf)) { Show-Error "No se encuentra colmena.exe en:`n$Exe"; exit 1 }
    if (-not $Escucha) { $Escucha = "127.0.0.1:$Puerto" }
    $opciones = "serve --listen $Escucha"
    if ($Https) { $opciones += ' --https' }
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
Assert-Propio -DebeHaber # otra vez: pudo ocuparlo otro mientras arrancaba
if (-not $SinNavegador) { Start-Process $url }
