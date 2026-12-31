# Compila Colmena y deja en dist\ todo lo que se publica en una release:
#   - binarios: Windows amd64 (con su aplicación, colmena-app), Linux amd64/arm64 y, si compilan, macOS arm64/amd64
#   - la versión portable de Windows (zip)
#   - el relay (colmena-relay) y la central del bot compartido (colmena-bot) para Linux amd64/arm64, con sus instaladores
#   - los scripts de instalación (install.sh, colmena.service, install.ps1...)
#   - con -Instalador, el instalador de Windows (necesita Inno Setup 6)
#   - con -Paquetes, los .deb y .rpm (necesita nfpm)
#   - SHA256SUMS con la huella de todo lo anterior
#
# Uso: scripts\build.ps1 [-Version 0.1.0] [-Instalador] [-Paquetes] [-Salida dist]
# Si web\build existe, la interfaz va incluida; si no, sale con la página de reserva.
# Con COLMENA_GOOGLE_CLIENT_ID y COLMENA_GOOGLE_CLIENT_SECRET, colmena lleva la credencial de Google; con las
# COLMENA_GOOGLE_DESKTOP_CLIENT_ID y _SECRET, además la de «App de escritorio».
# Con COLMENA_DROPBOX_KEY y COLMENA_ONEDRIVE_CLIENT_ID, las apps de las copias en Dropbox y OneDrive (docs/NUBES.md).
# Con COLMENA_BOT_ADDRESS, COLMENA_BOT_KEY y COLMENA_BOT_INVITE, la central del bot de Discord compartido (docs/BOT-COMPARTIDO.md).
param(
    [ValidatePattern('^[A-Za-z0-9.+-]+$')][string]$Version = '0.1.0-dev',
    [switch]$Instalador,
    [switch]$Paquetes,
    [string]$Salida = 'dist'
)
$ErrorActionPreference = 'Stop'
$raiz = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$entorno = $env:CGO_ENABLED, $env:GOOS, $env:GOARCH
Push-Location $raiz
try {
    if (-not (Test-Path 'web/build/index.html')) { Write-Warning 'No hay web/build; se incluye la página de reserva.' }
    New-Item -ItemType Directory -Force $Salida | Out-Null
    $dist = (Resolve-Path $Salida).Path
    $producidos = [System.Collections.Generic.List[string]]::new()

    # Las credenciales de Google solo van en colmena; sin ellas compila igual y no habrá botón de Google.
    $google = ''
    foreach ($c in @(
            @{ Variable = 'COLMENA_GOOGLE_CLIENT'; Id = 'clientID'; Secreto = 'clientSecret'; Aviso = 'Sin credencial de Google; «Entrar con Google» quedará oculto.' },
            @{ Variable = 'COLMENA_GOOGLE_DESKTOP_CLIENT'; Id = 'desktopClientID'; Secreto = 'desktopClientSecret'; Aviso = 'Sin credencial de escritorio de Google; entrar con Google pedirá siempre un código.' })) {
        $id = [Environment]::GetEnvironmentVariable("$($c.Variable)_ID")
        $secreto = [Environment]::GetEnvironmentVariable("$($c.Variable)_SECRET")
        if (-not ($id -or $secreto)) { Write-Warning $c.Aviso; continue }
        if ($id -cnotmatch '^[0-9]+-[a-z0-9]+\.apps\.googleusercontent\.com\z' -or $secreto -cnotmatch '^[A-Za-z0-9_-]+\z') {
            throw "$($c.Variable)_ID o $($c.Variable)_SECRET no son válidos (van los dos o ninguno)"
        }
        $paquete = 'github.com/skulls562/colmena/internal/google'
        $google += " -X $paquete.$($c.Id)=$id -X $paquete.$($c.Secreto)=$secreto"
    }

    # Las apps de Dropbox y OneDrive para las copias (sin secreto); sin ellas compila igual.
    $nubes = ''
    foreach ($c in @(
            @{ Variable = 'COLMENA_DROPBOX_KEY'; Nombre = 'dropboxKey'; Forma = '^[a-z0-9]{10,32}\z' },
            @{ Variable = 'COLMENA_ONEDRIVE_CLIENT_ID'; Nombre = 'onedriveClientID'; Forma = '^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}\z' })) {
        $valor = [Environment]::GetEnvironmentVariable($c.Variable)
        if (-not $valor) { continue }
        if ($valor -cnotmatch $c.Forma) { throw "$($c.Variable) no es válido" }
        $nubes += " -X github.com/skulls562/colmena/internal/cloudauth.$($c.Nombre)=$valor"
    }

    # La central del bot de Discord compartido, si se quiere incluir una. No es un secreto. Sin ella compila igual y el bot
    # compartido no se ofrece.
    $bot = ''
    if ($env:COLMENA_BOT_ADDRESS -or $env:COLMENA_BOT_KEY -or $env:COLMENA_BOT_INVITE) {
        if ($env:COLMENA_BOT_ADDRESS -cnotmatch '^wss://[a-z0-9][a-z0-9.-]*(:[0-9]{1,5})?/colmena\z' -or $env:COLMENA_BOT_KEY -cnotmatch '^[A-Za-z0-9_-]{43}\z' -or
            "$env:COLMENA_BOT_INVITE" -cnotmatch '^(https://discord\.gg/[A-Za-z0-9-]{2,64})?\z') {
            throw 'COLMENA_BOT_ADDRESS, COLMENA_BOT_KEY o COLMENA_BOT_INVITE no son válidos (las dos primeras van juntas)'
        }
        $paquete = 'github.com/skulls562/colmena/internal/discord'
        $bot = " -X $paquete.hubAddress=$env:COLMENA_BOT_ADDRESS -X $paquete.hubKey=$env:COLMENA_BOT_KEY -X $paquete.hubInvite=$env:COLMENA_BOT_INVITE"
    }

    # 1. Binarios. Windows y Linux son obligatorios; macOS se intenta y se omite si no compila.
    $env:CGO_ENABLED = '0'
    foreach ($objetivo in 'windows/amd64', 'linux/amd64', 'linux/arm64', 'darwin/arm64', 'darwin/amd64') {
        $env:GOOS, $env:GOARCH = $objetivo -split '/'
        $nombre = "colmena-$env:GOOS-$env:GOARCH" + $(if ($env:GOOS -eq 'windows') { '.exe' })
        # go escribe los errores en stderr; con 'Stop' PowerShell 5.1 los trataría como excepciones.
        $antes = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
        $registro = & go build -trimpath -ldflags "-s -w -X main.version=$Version$google$nubes$bot" -o (Join-Path $dist $nombre) ./cmd/colmena 2>&1
        $codigo = $LASTEXITCODE
        $ErrorActionPreference = $antes
        if ($codigo -eq 0) {
            $producidos.Add($nombre); Write-Host (Join-Path $Salida $nombre)
        } elseif ($env:GOOS -eq 'darwin') {
            Write-Warning "macOS ($env:GOARCH) todavía no compila y se omite: $(($registro | Select-Object -First 1))"
            Remove-Item -LiteralPath (Join-Path $dist $nombre) -Force -ErrorAction SilentlyContinue
        } else {
            $registro | ForEach-Object { Write-Host $_ }
            throw "falló la compilación para $objetivo"
        }
    }
    # La aplicación de Windows: sin consola.
    $env:GOOS, $env:GOARCH = 'windows', 'amd64'
    $nombre = 'colmena-app-windows-amd64.exe'
    & go build -trimpath -ldflags '-s -w -H windowsgui' -o (Join-Path $dist $nombre) ./cmd/colmena-app
    if ($LASTEXITCODE -ne 0) { throw 'falló la compilación de la aplicación de Windows' }
    $producidos.Add($nombre); Write-Host (Join-Path $Salida $nombre)
    # El relay y la central del bot compartido son solo para servidores Linux.
    foreach ($programa in 'colmena-relay', 'colmena-bot') {
        foreach ($arch in 'amd64', 'arm64') {
            $env:GOOS, $env:GOARCH = 'linux', $arch
            $nombre = "$programa-linux-$arch"
            & go build -trimpath -ldflags "-s -w -X main.version=$Version" -o (Join-Path $dist $nombre) "./cmd/$programa"
            if ($LASTEXITCODE -ne 0) { throw "falló la compilación de $programa para linux/$arch" }
            $producidos.Add($nombre); Write-Host (Join-Path $Salida $nombre)
        }
    }
    $env:CGO_ENABLED, $env:GOOS, $env:GOARCH = $entorno

    # 2. Scripts de instalación (se verifican con SHA256SUMS igual que los binarios).
    foreach ($f in 'packaging/linux/install.sh', 'packaging/linux/uninstall.sh', 'packaging/linux/colmena.service',
        'packaging/linux/colmena-update.service', 'packaging/linux/colmena-update.path',
                   'packaging/windows/install.ps1', 'packaging/windows/uninstall.ps1',
                   'packaging/windows/integracion.ps1', 'packaging/windows/colmena.ico') {
        Copy-Item -LiteralPath $f -Destination $dist -Force
        $producidos.Add((Split-Path $f -Leaf))
    }
    foreach ($programa in 'relay', 'bot') {
        foreach ($par in @('install.sh', "install-$programa.sh"), @('uninstall.sh', "uninstall-$programa.sh"), @("colmena-$programa.service", "colmena-$programa.service")) {
            Copy-Item -LiteralPath (Join-Path "packaging/$programa" $par[0]) -Destination (Join-Path $dist $par[1]) -Force
            $producidos.Add($par[1])
        }
    }

    # 3. Versión portable de Windows.
    $portable = "colmena-$Version-windows-amd64-portable"
    $zip = Join-Path $dist "$portable.zip"
    $stage = Join-Path ([IO.Path]::GetTempPath()) ('colmena-' + [Guid]::NewGuid().ToString('N'))
    $carpeta = Join-Path $stage $portable
    New-Item -ItemType Directory -Path $carpeta | Out-Null
    try {
        Copy-Item (Join-Path $dist 'colmena-windows-amd64.exe') (Join-Path $carpeta 'colmena.exe')
        Copy-Item (Join-Path $dist 'colmena-app-windows-amd64.exe') (Join-Path $carpeta 'colmena-app.exe')
        Copy-Item 'LICENSE', 'THIRD_PARTY_LICENSES.md' $carpeta
        foreach ($f in 'Abrir-Colmena.cmd', 'LEEME.txt') { # los .cmd y .txt de Windows llevan CRLF
            $texto = (Get-Content -Raw -Encoding UTF8 (Join-Path 'packaging/windows/portable' $f)) -replace "`r?`n", "`r`n"
            [IO.File]::WriteAllText((Join-Path $carpeta $f), $texto, (New-Object Text.UTF8Encoding($false)))
        }
        if (Test-Path $zip) { Remove-Item $zip -Force }
        # A mano: CreateFromDirectory de Windows PowerShell 5.1 guarda las rutas con «\», que otros sistemas no entienden.
        Add-Type -AssemblyName System.IO.Compression, System.IO.Compression.FileSystem
        $archivo = [IO.Compression.ZipFile]::Open($zip, [IO.Compression.ZipArchiveMode]::Create)
        try {
            foreach ($f in Get-ChildItem $carpeta -File) {
                [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($archivo, $f.FullName, "$portable/$($f.Name)", [IO.Compression.CompressionLevel]::Optimal)
            }
        } finally {
            $archivo.Dispose()
        }
    } finally {
        Remove-Item -LiteralPath $stage -Recurse -Force -ErrorAction SilentlyContinue
    }
    $producidos.Add("$portable.zip"); Write-Host (Join-Path $Salida "$portable.zip")

    # 4. Instalador de Windows (Inno Setup).
    if ($Instalador) {
        $iscc = Get-Command ISCC.exe -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Source
        if (-not $iscc) {
            $iscc = @("${env:ProgramFiles(x86)}\Inno Setup 6\ISCC.exe", "$env:ProgramFiles\Inno Setup 6\ISCC.exe",
                      "$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe") | Where-Object { Test-Path $_ } | Select-Object -First 1
        }
        if (-not $iscc) { throw 'No se encontró Inno Setup 6 (ISCC.exe). Instálalo desde https://jrsoftware.org/isdl.php o quita -Instalador.' }
        $numerica = if ($Version -match '^(\d+)\.(\d+)\.(\d+)') { "$($Matches[1]).$($Matches[2]).$($Matches[3]).0" } else { throw "La versión debe empezar por X.Y.Z: $Version" }
        & $iscc "/DAppVersion=$Version" "/DAppVersionNum=$numerica" "/DSourceExe=$(Join-Path $dist 'colmena-windows-amd64.exe')" "/DSourceApp=$(Join-Path $dist 'colmena-app-windows-amd64.exe')" "/O$dist" 'packaging/windows/colmena.iss'
        if ($LASTEXITCODE -ne 0) { throw 'Inno Setup falló' }
        $producidos.Add("colmena-$Version-windows-amd64-setup.exe")
    }

    # 5. Paquetes .deb y .rpm.
    if ($Paquetes) {
        if (-not (Get-Command nfpm -ErrorAction SilentlyContinue)) { throw 'Falta nfpm (https://nfpm.goreleaser.com/install/); instálalo o quita -Paquetes.' }
        $pkg = Join-Path ([IO.Path]::GetTempPath()) ('colmena-pkg-' + [Guid]::NewGuid().ToString('N'))
        New-Item -ItemType Directory -Path $pkg | Out-Null
        try {
            $env:VERSION = $Version
            $env:COLMENA_DIST = $dist
            # Nombres con guion (no «~»): GitHub cambia algunos signos al subir un archivo y SHA256SUMS dejaría de coincidir.
            foreach ($arch in 'amd64', 'arm64') {
                $env:GOARCH = $arch
                $rpmArch = if ($arch -eq 'amd64') { 'x86_64' } else { 'aarch64' }
                foreach ($destino in @{ f = 'deb'; n = "colmena_${Version}_$arch.deb" }, @{ f = 'rpm'; n = "colmena-$Version.$rpmArch.rpm" }) {
                    & nfpm package -f packaging/linux/nfpm.yaml -p $destino.f -t (Join-Path $pkg $destino.n) | Out-Null
                    if ($LASTEXITCODE -ne 0) { throw "nfpm falló ($($destino.f), $arch)" }
                }
            }
            Get-ChildItem $pkg -File | ForEach-Object {
                Copy-Item $_.FullName $dist -Force
                $producidos.Add($_.Name); Write-Host (Join-Path $Salida $_.Name)
            }
        } finally {
            Remove-Item Env:VERSION, Env:COLMENA_DIST -ErrorAction SilentlyContinue
            $env:CGO_ENABLED, $env:GOOS, $env:GOARCH = $entorno
            Remove-Item -LiteralPath $pkg -Recurse -Force -ErrorAction SilentlyContinue
        }
    }

    # 6. Huellas SHA-256 («huella  nombre», como sha256sum -c), con saltos de línea LF.
    $nombres = $producidos.ToArray()
    [Array]::Sort($nombres, [StringComparer]::Ordinal)
    $lineas = $nombres | ForEach-Object {
        '{0}  {1}' -f (Get-FileHash -LiteralPath (Join-Path $dist $_) -Algorithm SHA256).Hash.ToLower(), $_
    }
    $sumas = Join-Path $dist 'SHA256SUMS'
    [IO.File]::WriteAllText($sumas, (($lineas -join "`n") + "`n"), (New-Object Text.UTF8Encoding($false)))
    Write-Host (Join-Path $Salida 'SHA256SUMS')
} finally {
    $env:CGO_ENABLED, $env:GOOS, $env:GOARCH = $entorno
    Pop-Location
}
