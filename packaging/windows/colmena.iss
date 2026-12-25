; Instalador de Colmena para Windows (Inno Setup 6.3 o posterior).
;
; Compilar (después de scripts\build.ps1, que deja dist\colmena-windows-amd64.exe):
;     ISCC.exe /DAppVersion=0.1.0 /DAppVersionNum=0.1.0.0 packaging\windows\colmena.iss
; o simplemente:  scripts\build.ps1 -Version 0.1.0 -Instalador
; El resultado queda en dist\colmena-<versión>-windows-amd64-setup.exe
;
; Modos: al ejecutarlo pregunta «para todos los usuarios» (administrador, Archivos de programa)
; o «solo para mí» (sin administrador, %LOCALAPPDATA%\Programs\Colmena).
; Colmena todavía no implementa el protocolo de servicios de Windows: el inicio automático es una
; tarea programada «al iniciar sesión» (ver integracion.ps1).

#ifndef AppVersion
  #define AppVersion "0.1.0-dev"
#endif
#ifndef AppVersionNum
  #define AppVersionNum "0.1.0.0"
#endif
#ifndef SourceExe
  #define SourceExe "..\..\dist\colmena-windows-amd64.exe"
#endif
#define PuertoPanel "8420"

[Setup]
AppId={{59E75750-D359-4948-A5FD-EB6A4C019091}
AppName=Colmena
AppVersion={#AppVersion}
AppVerName=Colmena {#AppVersion}
AppPublisher=Colmena contributors
AppPublisherURL=https://github.com/skulls562/colmena
AppSupportURL=https://github.com/skulls562/colmena/issues
DefaultDirName={autopf}\Colmena
DefaultGroupName=Colmena
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
LicenseFile=..\..\LICENSE
OutputDir=..\..\dist
OutputBaseFilename=colmena-{#AppVersion}-windows-amd64-setup
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
SetupIconFile=colmena.ico
UninstallDisplayIcon={app}\colmena.ico
VersionInfoVersion={#AppVersionNum}
VersionInfoDescription=Instalador de Colmena
; Si colmena.exe está en marcha, Windows pide cerrarla antes de reemplazarla.
CloseApplications=yes
RestartApplications=no

[Languages]
Name: "spanish"; MessagesFile: "compiler:Languages\Spanish.isl"

[Tasks]
Name: "inicio"; Description: "Iniciar Colmena al abrir sesión en Windows (tarea programada)"; GroupDescription: "Opciones:"
Name: "redlocal"; Description: "Permitir acceso desde la red local (abre el puerto {#PuertoPanel} en el Firewall, solo redes privadas)"; GroupDescription: "Opciones:"; Check: IsAdminInstallMode; Flags: unchecked
Name: "escritorio"; Description: "Crear un acceso directo en el escritorio"; GroupDescription: "Opciones:"; Flags: unchecked

[Files]
Source: "{#SourceExe}"; DestDir: "{app}"; DestName: "colmena.exe"; Flags: ignoreversion
Source: "abrir-colmena.ps1"; DestDir: "{app}"; Flags: ignoreversion
Source: "colmena.ico"; DestDir: "{app}"; Flags: ignoreversion
Source: "integracion.ps1"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\THIRD_PARTY_LICENSES.md"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\Abrir Colmena"; Filename: "{sys}\WindowsPowerShell\v1.0\powershell.exe"; Parameters: "-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File ""{app}\abrir-colmena.ps1""{code:EscuchaParam}"; IconFilename: "{app}\colmena.ico"; Comment: "Abre Colmena en http://127.0.0.1:{#PuertoPanel}"
Name: "{autodesktop}\Abrir Colmena"; Filename: "{sys}\WindowsPowerShell\v1.0\powershell.exe"; Parameters: "-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File ""{app}\abrir-colmena.ps1""{code:EscuchaParam}"; IconFilename: "{app}\colmena.ico"; Comment: "Abre Colmena en http://127.0.0.1:{#PuertoPanel}"; Tasks: escritorio

[Run]
; La tarea se crea como el usuario que ejecutó el instalador (no como el administrador elevado).
Filename: "{sys}\WindowsPowerShell\v1.0\powershell.exe"; Parameters: "-NoProfile -ExecutionPolicy Bypass -File ""{app}\integracion.ps1"" -Accion CrearTarea -Exe ""{app}\colmena.exe"" -Argumentos ""{code:ServeArgs}"""; StatusMsg: "Creando la tarea de inicio..."; Flags: runhidden runasoriginaluser waituntilterminated; Tasks: inicio
Filename: "{sys}\WindowsPowerShell\v1.0\powershell.exe"; Parameters: "-NoProfile -ExecutionPolicy Bypass -File ""{app}\integracion.ps1"" -Accion CrearRegla -Exe ""{app}\colmena.exe"" -Puerto {#PuertoPanel}"; StatusMsg: "Creando la regla del Firewall..."; Flags: runhidden waituntilterminated; Tasks: redlocal
Filename: "{sys}\WindowsPowerShell\v1.0\powershell.exe"; Parameters: "-NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File ""{app}\abrir-colmena.ps1""{code:EscuchaParam}"; Description: "Abrir Colmena ahora"; Flags: postinstall nowait skipifsilent runasoriginaluser runhidden

[UninstallDelete]
; La versión anterior que guarda «colmena update».
Type: files; Name: "{app}\colmena-anterior.exe"

[UninstallRun]
Filename: "{sys}\WindowsPowerShell\v1.0\powershell.exe"; Parameters: "-NoProfile -ExecutionPolicy Bypass -File ""{app}\integracion.ps1"" -Accion QuitarTarea"; RunOnceId: "QuitarTareaColmena"; Flags: runhidden waituntilterminated
Filename: "{sys}\WindowsPowerShell\v1.0\powershell.exe"; Parameters: "-NoProfile -ExecutionPolicy Bypass -File ""{app}\integracion.ps1"" -Accion QuitarRegla"; RunOnceId: "QuitarReglaColmena"; Flags: runhidden waituntilterminated

[Code]
const
  DatosSubcarpeta = 'Colmena';

// Con «acceso desde la red local» Colmena escucha en todas las interfaces; si no, solo en este equipo.
function RedLocalElegida(): Boolean;
begin
  Result := WizardIsTaskSelected('redlocal');
end;

function ServeArgs(Param: String): String;
begin
  if RedLocalElegida() then
    Result := 'serve --listen 0.0.0.0:{#PuertoPanel}'
  else
    Result := 'serve --listen 127.0.0.1:{#PuertoPanel}';
end;

function EscuchaParam(Param: String): String;
begin
  if RedLocalElegida() then
    Result := ' -Escucha 0.0.0.0:{#PuertoPanel}'
  else
    Result := '';
end;

function ParametroPresente(const Nombre: String): Boolean;
var
  I: Integer;
begin
  Result := False;
  for I := 1 to ParamCount do
    if CompareText(ParamStr(I), Nombre) = 0 then
      Result := True;
end;

// Los datos (servidores, mundos, cuentas) nunca se borran solos: hay que decirlo.
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  Carpeta: String;
  Borrar: Boolean;
begin
  if CurUninstallStep <> usPostUninstall then
    Exit;
  Carpeta := ExpandConstant('{localappdata}\') + DatosSubcarpeta;
  if not DirExists(Carpeta) then
    Exit;
  if UninstallSilent then
    Borrar := ParametroPresente('/BORRARDATOS')
  else
    Borrar := MsgBox('¿Quieres borrar también los datos de Colmena?' + #13#10#13#10 +
      Carpeta + #13#10#13#10 +
      'Incluye tus servidores, mundos y cuentas. No se puede deshacer.' + #13#10 +
      'Si dudas, elige No: podrás borrarlos a mano más tarde.',
      mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES;
  if Borrar then
    DelTree(Carpeta, True, True, True);
end;
