# Dropbox y OneDrive: cómo crear la app

Las copias en la nube funcionan con Google Drive, Dropbox u OneDrive (una nube por cuenta de Colmena). Las versiones publicadas
pueden traer ya las apps de Dropbox y de Microsoft. Si la tuya no las trae, o prefieres las tuyas, se crean gratis así y se
pegan en **Administración → Conexiones**. Ninguna de las dos usa secreto: no lo pegues en ningún sitio.

La **sincronización entre equipos solo funciona con Google Drive**: el turno se decide con las fechas que pone Google, y Dropbox
y OneDrive solo dan las que envía cada equipo. Con ellos sí se suben, listan, traen y recuperan copias cifradas.

Los nombres de las pantallas son los de las consolas en inglés y pueden cambiar con el tiempo.

## Dropbox

1. Entra en la [App Console](https://www.dropbox.com/developers/apps) y pulsa **Create app**.
2. **Choose an API:** *Scoped access*.
3. **Choose the type of access you need:** *App folder* (no *Full Dropbox*).
4. Ponle nombre (es el de la carpeta que verás en `Aplicaciones/` de tu Dropbox) y créala.
5. En la pestaña **Permissions**, marca `account_info.read`, `files.metadata.read`, `files.metadata.write`,
   `files.content.read` y `files.content.write`, y pulsa **Submit**. Hazlo antes de conectar: un permiso marcado después no lo
   tienen las conexiones que ya existían.
6. En la pestaña **Settings**, copia la **App key**. No hace falta *Redirect URI* ni *App secret*.
7. Una app nueva está en estado *Development* y solo admite unas pocas cuentas. En **Settings** puedes pulsar **Enable
   additional users**; para más, Dropbox pide solicitar **Apply for production**.

En Colmena: **Mi cuenta → Conexiones → Conectar Dropbox**, abre el enlace, autoriza y pega el código que te muestre Dropbox.

## OneDrive (Microsoft Entra)

1. Entra en [Microsoft Entra](https://entra.microsoft.com) → **App registrations** → **New registration**.
2. **Supported account types:** *Accounts in any organizational directory and personal Microsoft accounts*. No pongas
   *Redirect URI*. Pulsa **Register**.
3. En **Authentication** → **Advanced settings** → **Allow public client flows**, elige **Yes** y guarda.
4. En **API permissions** → **Add a permission** → **Microsoft Graph** → **Delegated permissions**, añade
   `Files.ReadWrite.AppFolder` y `offline_access`. No hace falta el consentimiento de administrador ni ningún secreto
   (*Certificates & secrets* queda vacío).
5. En **Overview**, copia el **Application (client) ID**.

En Colmena: **Mi cuenta → Conexiones → Conectar OneDrive**, abre la página de Microsoft y escribe el código. Las copias quedan
en `Aplicaciones/<nombre de la app>/Colmena` de tu OneDrive. En cuentas de trabajo o de estudio, la organización puede impedirlo.

## Incluirlas al compilar

`scripts/build.sh` y `scripts/build.ps1` las toman de `COLMENA_DROPBOX_KEY` y `COLMENA_ONEDRIVE_CLIENT_ID`. En GitHub se
guardan con esos mismos nombres en **Settings → Secrets and variables → Actions**, y las usa el flujo de publicación.

## Si algo falla

- *Falta el permiso de los archivos* (Dropbox): revisa el paso 5 y vuelve a conectar.
- *Ese código no sirve*: vale una vez y poco tiempo; vuelve a abrir el enlace.
- Para quitar el permiso: [apps conectadas de Dropbox](https://www.dropbox.com/account/connected_apps) o
  [apps con acceso a tu cuenta de Microsoft](https://account.live.com/consent/Manage).
