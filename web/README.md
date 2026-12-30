# Colmena: interfaz web

SvelteKit 3 + Svelte 5 + TypeScript. Es una SPA estática (`adapter-static`, fallback `index.html`) que el ejecutable de
Go incrusta desde `web/build`. Sin CDN ni recursos externos: las fuentes (Geist) van empaquetadas.

```
npm install
npm run dev          # http://localhost:5173, /api y el WebSocket van a COLMENA_BACKEND (por defecto 127.0.0.1:8420)
npm run dev:mock     # igual, pero con un servidor simulado dentro de la app (VITE_MOCK=1), sin backend
npm run build        # salida en web/build (la maqueta NO entra en este build)
npm run check        # svelte-check
npm test             # Vitest (lógica pura, cliente de la API y un lector de QR real que decodifica el que dibujamos)
```

En la maqueta, el primer arranque pide crear la primera cuenta, la dueña del equipo, (queda en
`localStorage`); después entras con ese usuario y cualquier contraseña no vacía. Es solo para desarrollar. La maqueta trae
dos cuentas más para ver lo que se comparte: `ana` (con verificación en dos pasos: el código siempre es `123456`) y `leo`.
Los datos (archivos, copias, tareas, usuarios, auditoría) viven en memoria y se reinician al recargar la página.

## Qué hay en cada pantalla
- **Primer arranque** (`/setup`): usuario y contraseña de la primera cuenta. Los errores del servidor salen junto a su campo.
- **Acceso** (`/login`): con verificación en dos pasos pide un segundo paso (código de la aplicación o de recuperación).
- **Crear cuenta** (`/registro`): usuario o correo y contraseña, o con Google. La cuenta maneja sus propios servidores, sin topes.
- **Instancia** (`/i/[id]?tab=`): `consola`, `metricas`, `archivos` (`&dir=` la carpeta, `&edit=` el archivo abierto), `copias`,
  `programador`, `jugadores` (vacío a propósito: llega con la plantilla de cada juego) y `ajustes`.
  - *Archivos*: ruta navegable, subir (arrastrar y soltar o botón, con progreso real por XMLHttpRequest y cancelar),
    descargar (archivo o carpeta en zip, por enlace del navegador), editor de texto con `sha256` anti-pisadas (`409`),
    aviso de tamaño (más de 256 KB avisa, más de 2 MB solo permite descargar) y de secretos tapados para `viewer`,
    nueva carpeta, renombrar/mover, copiar, comprimir/extraer, descargar desde una dirección (la red local solo para
    la dueña del equipo) y papelera (restaurar y vaciar). Todo lo largo es una *tarea* con avance en vivo.
  - *Copias*: motivo, tamaño, fecha, estado de verificación y avisos al copiar; fijar, crear, verificar, descargar,
    restaurar (confirmación escribiendo el nombre de la instancia) y ajustes de retención, exclusiones y espacio libre.
  - *Programador*: cuadrícula semanal con la línea roja de «ahora» (hora de la zona de la instancia) y vista de lista;
    asistente de tres pasos (cuándo, qué hace, revisar) con disparadores por intervalo, por reloj (editor amigable o cron)
    y por suceso, y pasos encadenados; ejecutar ahora, activar/desactivar e historial de ejecuciones.
- **Minecraft** (instancias de la plantilla `minecraft-java`; contrato en `docs/MINECRAFT-UI.md`): en vez de la vista de pestañas, una
  **barra lateral** (en móvil, barra inferior con «Más») con `resumen`, `consola`, `jugadores`, `contenido` (tienda de plugins y mods),
  `mundos`, `archivos`, `copias`, `programador`, `red` y `ajustes`. Resumen (estado en palabras, dirección con QR, salud,
  comprobación previa, alertas), consola calmada (líneas repetidas agrupadas con «×N», acciones por selecciones con confirmación que muestra
  el comando exacto y línea en bruto solo en «modo avanzado»), `server.properties` en modo simple y avanzado con búsqueda (con servidor real, los ajustes y sus límites salen de `settings`
  de `GET …/properties`, así que no se ofrece lo que esa versión ya no lee, como `pvp` desde 1.21.9; los rechazos `properties.<clave>` salen
  junto al ajuste) más una vista «Instancia» (nombre, puerto, memoria, reinicio y eliminar), y un asistente de creación en seis pasos
  (`/nuevo/minecraft`: tipo, versión, recursos, EULA obligatorio, «quién entra», revisar). Las versiones sin estable salen apagadas con su
  motivo; `limits.ram_mb` se manda a 0; la lista blanca se pregunta con tres opciones y se aplica por `PUT …/properties` al terminar la
  instalación. La tienda de plugins y mods y los modpacks usan el servidor real (dependencias, revisión, deshacer; el modpack se lee antes
  de instalar y sus guiones nunca se conservan). Lo que aún no tiene servidor (jugadores, alertas, mundos, red y túnel) enseña «Llega pronto» en modo
  real y funciona en la maqueta. Plurales: `t('clave', { n })` usa `claveOne` cuando `n` es 1.
- **Jugadores, Copias y Archivos** (`/jugadores`, `/copias`, `/archivos`): las tres secciones generales del menú, con todos
  los servidores en los que la cuenta tiene esa área y el mapa del mundo de cada uno (o un bloque si aún no hay). Jugadores
  abre la misma ficha que la pestaña de cada servidor (las cabezas se dibujan a partir del nombre, no son skins); Copias
  despliega la vista de copias de cada servidor; Archivos lleva a su gestor. Los accesos del inicio van ahí.
- **Mi cuenta** (`/cuenta`): cambiar contraseña, activar la verificación en dos pasos (QR dibujado en el navegador, clave y
  dirección `otpauth`, códigos de recuperación para copiar o descargar una sola vez), nuevos códigos y desactivar; avisos (webhooks) y copias en la nube. Si el
  rol exige la verificación y falta, la interfaz solo deja usar esta página.
- **Administración** (`/admin?seccion=`, solo la dueña del equipo): `usuarios` (ver las cuentas y quitarlas; pide «Confirma con tu
  contraseña», con código si tu cuenta tiene verificación; en la maqueta, tu contraseña es la del primer arranque o
  `colmena-ejemplo-2026` y el código `123456`), `auditoria` (filtros por usuario, tipo, texto y fallos), `seguridad` (roles que
  exigen la verificación en dos pasos), `contenido` y `carpetas`.

Cada botón apagado por el rol dice por qué (texto de ayuda y nota visible); las acciones se habilitan según el rol de
`docs/API.md`. Mientras una restauración está en marcha, no se puede encender ni cambiar archivos.

## Estructura
- `src/lib/api.ts`: único punto de contacto con el servidor (HTTP + WebSocket con reconexión). Contrato: `docs/API.md`.
- `src/lib/model.ts`: de la respuesta de la API al modelo plano de la interfaz.
- `src/lib/mock.ts` y `src/lib/mockExtra.ts`: `fetch`, `WebSocket` y subida falsos con las mismas formas que la API
  (cuenta, administración, archivos, copias, tareas y programador).
- `src/lib/minecraft/`: tipos, cliente HTTP (`client.ts`), maqueta (`mock.ts`, `mockData.ts`) y lógica pura probada: `grouping` (líneas repetidas), `compat` (filtros de compatibilidad y auditoría), `create` (asistente de creación), `properties` (simple/avanzado), `actions` (catálogo cerrado de acciones). Componentes en `src/lib/components/mc/`.
- `src/lib/i18n/`: textos. `es.ts` es el idioma base; añade `<idioma>.ts` parcial y regístralo en `index.ts`.
- `src/lib/tasks.svelte.ts`: `TaskWatcher`, una vigilancia por instancia que carga las tareas y sigue su avance por el
  WebSocket de eventos (`{"type":"task"}`).
- `src/lib/*.ts`: lógica sin DOM y probada (`search`, `filters`, `consoleLogic`, `variables`, `covers`, `mapLayout`,
  `paths`, `files`, `perms`, `tasks`, `backups`, `cron`, `weekGrid`, `schedule`, `totp`, `audit`, `reauth`).
- `src/lib/components/`: `FilesTab`, `FileEditor`, `TrashDialog`, `BackupsTab`, `BackupSettings`, `RestoreDialog`,
  `SchedulerTab`, `WeekGrid`, `ScheduleWizard`, `CronEditor`, `QrCode`, `ReauthDialog`, `admin/*` y piezas comunes (`FormDialog`, `Menu`,
  `TaskStrip`).
- `src/routes/`: `/` biblioteca, `/i/[id]` detalle (`?tab=`), `/nuevo` asistente, `/cuenta`, `/admin`, `/login`, `/setup`.
- `scripts/make-icons.mjs`: regenera los iconos PNG de la PWA.

Dirección visual y tokens: `docs/DISENO.md`. Ajuste de contraste AA: `--dim` es `#7C8398` (en el documento `#6F768A`) y el
relleno de los botones primarios usa `#3F5FF0` para que el texto blanco llegue a 4.5:1; el acento `#4C6BFF` se conserva
para anillos, líneas y estados.

## Dependencias
Solo `qrcode-generator` (MIT, sin dependencias, ~20 KB) en producción: dibuja la matriz del código QR en el navegador y la
interfaz la convierte en un `<svg>` propio, sin CDN ni servicio externo. Para las pruebas: `jsqr` (decodifica el QR que
dibujamos y comprueba que contiene exactamente la dirección `otpauth`) y `axe-core` (auditoría de accesibilidad que se
inyecta a mano en el navegador; no forma parte del build).
