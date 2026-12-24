# Revisa los scripts de PowerShell del repositorio: que se lean sin errores de sintaxis y que los
# que llevan tildes estén guardados en UTF-8 con BOM (Windows PowerShell 5.1 los lee mal sin él).
# Uso: scripts\check-scripts.ps1
$ErrorActionPreference = 'Stop'
$raiz = Join-Path $PSScriptRoot '..'
$archivos = Get-ChildItem -Path $raiz -Recurse -Include '*.ps1' -File |
    Where-Object { $_.FullName -notmatch '[\\/](node_modules|\.git|dist|build|\.svelte-kit)[\\/]' }
$fallos = 0
foreach ($archivo in $archivos) {
    $tokens = $null; $errores = $null
    [void][System.Management.Automation.Language.Parser]::ParseFile($archivo.FullName, [ref]$tokens, [ref]$errores)
    foreach ($e in $errores) {
        Write-Host ("{0}:{1}: {2}" -f $archivo.Name, $e.Extent.StartLineNumber, $e.Message) -ForegroundColor Red
        $fallos++
    }
    $bytes = [IO.File]::ReadAllBytes($archivo.FullName)
    $conBom = $bytes.Length -ge 3 -and $bytes[0] -eq 0xEF -and $bytes[1] -eq 0xBB -and $bytes[2] -eq 0xBF
    $noAscii = $bytes | Where-Object { $_ -gt 127 } | Select-Object -First 1
    if ($null -ne $noAscii -and -not $conBom) {
        Write-Host "$($archivo.Name): tiene caracteres no ASCII y le falta el BOM UTF-8" -ForegroundColor Red
        $fallos++
    }
}
if ($fallos) { throw "$fallos problema(s) en los scripts de PowerShell." }
Write-Host "Scripts de PowerShell correctos: $($archivos.Count) archivo(s)."
