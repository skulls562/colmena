; Instalador de Colmena para Windows (Inno Setup 6.3 o posterior).
;
; Compilar (después de scripts\build.ps1, que deja dist\colmena-windows-amd64.exe y colmena-app-windows-amd64.exe):
;     ISCC.exe /DAppVersion=0.1.0 /DAppVersionNum=0.1.0.0 packaging\windows\colmena.iss
; o simplemente:  scripts\build.ps1 -Version 0.1.0 -Instalador
; El resultado queda en dist\colmena-<versión>-windows-amd64-setup.exe
;
; Modos: al ejecutarlo pregunta «para todos los usuarios» (administrador, Archivos de programa)
; o «solo para mí» (sin administrador, %LOCALAPPDATA%\Programs\Colmena).
; En silencio, /CARPETASERVIDORES="D:\Servidores" elige la carpeta de los servidores nuevos.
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
#ifndef SourceApp
  #define SourceApp "..\..\dist\colmena-app-windows-amd64.exe"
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
Name: "redjuego"; Description: "Dejar que entren a tus servidores desde tu red (pide permiso de administrador una vez)"; GroupDescription: "Opciones:"
Name: "escritorio"; Description: "Crear un acceso directo en el escritorio"; GroupDescription: "Opciones:"

[Files]
Source: "{#SourceExe}"; DestDir: "{app}"; DestName: "colmena.exe"; Flags: ignoreversion
Source: "{#SourceApp}"; DestDir: "{app}"; DestName: "colmena-app.exe"; Flags: ignoreversion
Source: "colmena.ico"; DestDir: "{app}"; Flags: ignoreversion
Source: "integracion.ps1"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\THIRD_PARTY_LICENSES.md"; DestDir: "{app}"; Flags: ignoreversion

[InstallDelete]
; Hasta la 0.1 los accesos directos abrían el navegador con un script.
Type: files; Name: "{app}\abrir-colmena.ps1"
Type: files; Name: "{autoprograms}\Abrir Colmena.lnk"
Type: files; Name: "{autodesktop}\Abrir Colmena.lnk"

[Icons]
Name: "{autoprograms}\Colmena"; Filename: "{app}\colmena-app.exe"; Parameters: "{code:EscuchaParam}"; WorkingDir: "{app}"; AppUserModelID: "Colmena.Panel"; Comment: "Tus servidores de juegos"
Name: "{autodesktop}\Colmena"; Filename: "{app}\colmena-app.exe"; Parameters: "{code:EscuchaParam}"; WorkingDir: "{app}"; AppUserModelID: "Colmena.Panel"; Comment: "Tus servidores de juegos"; Tasks: escritorio

[Run]
; La tarea se crea como el usuario que ejecutó el instalador (no como el administrador elevado).
Filename: "{sys}\WindowsPowerShell\v1.0\powershell.exe"; Parameters: "-NoProfile -ExecutionPolicy Bypass -File ""{app}\integracion.ps1"" -Accion CrearTarea -Exe ""{app}\colmena.exe"" -Argumentos ""{code:ServeArgs}"""; StatusMsg: "Creando la tarea de inicio..."; Flags: runhidden runasoriginaluser waituntilterminated; Tasks: inicio
Filename: "{sys}\WindowsPowerShell\v1.0\powershell.exe"; Parameters: "-NoProfile -ExecutionPolicy Bypass -File ""{app}\integracion.ps1"" -Accion CrearRegla -Exe ""{app}\colmena.exe"" -Puerto {#PuertoPanel}"; StatusMsg: "Creando la regla del Firewall..."; Flags: runhidden waituntilterminated; Tasks: redlocal
Filename: "{app}\colmena-app.exe"; Parameters: "{code:EscuchaParam}"; Description: "Abrir Colmena ahora"; Flags: postinstall nowait skipifsilent runasoriginaluser

[UninstallDelete]
; La versión anterior que guarda «colmena update».
Type: files; Name: "{app}\colmena-anterior.exe"

[UninstallRun]
; Cierra la ventana y apaga Colmena guardando los mundos; si no, colmena.exe no se podría borrar.
Filename: "{app}\colmena-app.exe"; Parameters: "--quit --stop --port {#PuertoPanel}"; RunOnceId: "CerrarColmena"; Flags: waituntilterminated skipifdoesntexist
Filename: "{sys}\WindowsPowerShell\v1.0\powershell.exe"; Parameters: "-NoProfile -ExecutionPolicy Bypass -File ""{app}\integracion.ps1"" -Accion QuitarTarea"; RunOnceId: "QuitarTareaColmena"; Flags: runhidden waituntilterminated
Filename: "{sys}\WindowsPowerShell\v1.0\powershell.exe"; Parameters: "-NoProfile -ExecutionPolicy Bypass -File ""{app}\integracion.ps1"" -Accion QuitarRegla"; RunOnceId: "QuitarReglaColmena"; Flags: runhidden waituntilterminated

[Code]
const
  DatosSubcarpeta = 'Colmena';

var
  PaginaDonde: TInputOptionWizardPage;
  PaginaCarpeta: TInputDirWizardPage;

// La carpeta de los servidores solo se pregunta la primera vez; después se cambia en Administración.
procedure InitializeWizard();
begin
  PaginaDonde := CreateInputOptionPage(wpSelectTasks, 'Carpeta de los servidores', '¿Dónde quieres guardar tus servidores y mundos?',
    'Puedes cambiarla cuando quieras en Administración > Carpetas.', True, False);
  PaginaDonde.Add('En la carpeta de Colmena (recomendado)');
  PaginaDonde.Add('En otra carpeta o disco, que elijo ahora');
  PaginaDonde.SelectedValueIndex := 0;
  PaginaCarpeta := CreateInputDirPage(PaginaDonde.ID, 'Carpeta de los servidores', 'Elige una carpeta nueva o vacía',
    'Tiene que estar en un disco fijo de este equipo. Colmena la cierra para que las demás cuentas de Windows no puedan entrar. ' +
    'Al desinstalar no se borra.', False, 'Servidores');
  PaginaCarpeta.Add('');
  PaginaCarpeta.Values[0] := ExpandConstant('{sd}\Servidores de Colmena');
end;

function YaHayDatos(): Boolean;
begin
  Result := FileExists(ExpandConstant('{localappdata}\') + DatosSubcarpeta + '\colmena.db');
end;

function ShouldSkipPage(PageID: Integer): Boolean;
begin
  Result := ((PageID = PaginaDonde.ID) and YaHayDatos()) or
    ((PageID = PaginaCarpeta.ID) and (YaHayDatos() or (PaginaDonde.SelectedValueIndex = 0)));
end;

function CarpetaElegida(): String;
begin
  Result := ExpandConstant('{param:CARPETASERVIDORES|}');
  if (Result = '') and not WizardSilent() and not YaHayDatos() and (PaginaDonde.SelectedValueIndex = 1) then
    Result := PaginaCarpeta.Values[0];
  Result := RemoveBackslashUnlessRoot(Trim(Result));
end;

// La comprueba y la guarda el propio Colmena, con las mismas reglas que el panel y como la persona que instala.
// Regla del Firewall para los puertos de juego. «runas» pide permiso solo si hace falta; si se rechaza, la aplicación
// vuelve a ofrecerlo al encender el primer servidor.
procedure PermitirJugadores();
var
  Codigo: Integer;
begin
  if not WizardIsTaskSelected('redjuego') or (WizardSilent() and not IsAdmin()) then
    Exit;
  if not ShellExec('runas', ExpandConstant('{sys}\WindowsPowerShell\v1.0\powershell.exe'),
    ExpandConstant('-NoProfile -ExecutionPolicy Bypass -File "{app}\integracion.ps1" -Accion CrearReglaJuego -Programas "{app}\colmena.exe"'),
    '', SW_HIDE, ewWaitUntilTerminated, Codigo) then
    Log('No se creó la regla del Firewall para los jugadores');
end;

procedure CurStepChanged(CurStep: TSetupStep);
var
  Carpeta: String;
  Codigo: Integer;
begin
  if CurStep <> ssPostInstall then
    Exit;
  PermitirJugadores();
  Carpeta := CarpetaElegida();
  if (Carpeta = '') or (Pos('"', Carpeta) > 0) then
    Exit;
  if ExecAsOriginalUser(ExpandConstant('{app}\colmena.exe'), 'folder --set "' + Carpeta + '"', '', SW_HIDE, ewWaitUntilTerminated, Codigo) and (Codigo = 0) then
    Exit;
  Log('No se pudo usar la carpeta de servidores ' + Carpeta);
  SuppressibleMsgBox('Colmena no puede usar esta carpeta para los servidores:' + #13#10#13#10 + Carpeta + #13#10#13#10 +
    'Tiene que ser nueva o estar vacía, en un disco fijo, y no puede ser de Windows ni una carpeta personal entera. ' +
    'Colmena queda instalado con la carpeta de siempre; elige otra en Administración > Carpetas.', mbError, MB_OK, IDOK);
end;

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
    Result := '--listen 0.0.0.0:{#PuertoPanel}'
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
      'Incluye los servidores y mundos que guardas ahí y las cuentas. No se puede deshacer.' + #13#10 +
      'Las carpetas que elegiste tú para otros servidores no se borran.' + #13#10 +
      'Si dudas, elige No: podrás borrarlos a mano más tarde.',
      mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES;
  if Borrar then
    DelTree(Carpeta, True, True, True);
end;
