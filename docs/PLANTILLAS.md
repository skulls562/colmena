# Cómo escribir una plantilla de juego

Una **plantilla** es un archivo YAML que le enseña a Colmena a instalar, arrancar, vigilar y parar un juego. Es la **única
fuente** de los comandos que Colmena ejecuta: los valores que escribe el usuario solo rellenan huecos que la plantilla ya
declaró, y nunca pasan por un shell.

Este documento sale del código real (`internal/template`) y de la plantilla de demostración
[`templates/testgame.yaml`](../templates/testgame.yaml). Si algo aquí y el código no coinciden, manda el código: abre un
issue.

## Dónde van y cómo se prueban

- Las plantillas oficiales viven en `templates/` y se incrustan en el ejecutable.
- Las tuyas van en la carpeta `templates/` **dentro de la carpeta de datos** (ver
  [INSTALACION.md](INSTALACION.md#dónde-guarda-todo)): un archivo `.yaml` o `.yml` por juego, de hasta 256 KiB.
- Se leen **al arrancar Colmena**. Después de crear o cambiar una plantilla, reinicia Colmena.
- Si una plantilla tiene errores, Colmena **no se detiene**: carga las demás y escribe en su registro todos los problemas
  juntos, con la ruta del campo:

  ```
  plantilla mi-juego.yaml no válida:
    - install[1].extract.dest: debe ser un archivo o carpeta dentro de la instancia
  ```
- El `id` no puede repetir el de otra plantilla (una carpeta posterior no suplanta a una ya cargada).
- Para probar sin descargar nada, copia `testgame.yaml`: lanza un servidor falso que viene dentro de Colmena.

## Esquema, campo por campo

### Datos básicos

| Campo | Obligatorio | Qué es |
|---|---|---|
| `schema` | sí | Versión del formato. Hoy es `1`. |
| `id` | sí | Identificador: minúsculas, números y guiones, hasta 40 (`mi-juego`). |
| `version` | sí | Versión de la plantilla, como `1.2.3`. |
| `name` | sí | Nombre que ve el usuario. |
| `description` | no | Una frase. |
| `cover` | no | Clave de la portada generada (minúsculas, números, guiones); por defecto, el `id`. No es una imagen. |
| `category` | no | Etiqueta libre para filtrar. |

### `variables`: lo que el usuario puede cambiar

Cada variable tiene `key` (minúsculas, números y `_`, empezando por letra), `label`, `description` opcional y un `type`:

| `type` | Valor | Reglas útiles |
|---|---|---|
| `string` | texto | `min`/`max` = largo en caracteres; `pattern` = expresión regular que debe cumplir **todo** el valor |
| `int` | entero | `min`/`max` = valor mínimo y máximo |
| `bool` | verdadero/falso | — |
| `enum` | uno de una lista | `options: [a, b, c]` (obligatorio) |
| `secret` | texto que se oculta | mínimo 4 caracteres; **no admite `default`**; no se muestra de nuevo y se tapa en la consola y la auditoría |

Un `bool` puede llevar `accept: true`: son unas condiciones que el usuario tiene que aceptar. Sin aceptarlas no se crea la
instancia, no admite `default` y queda en la auditoría quién las aceptó.

Un `int` puede llevar `memory: true`: es la memoria, en MB, que se da a un juego en Java, y se suma en el resumen de uso de
cada cuenta. Cualquier variable puede llevar `trusted: true`: cambia cómo se ejecuta el programa, así que solo la toca
la dueña del equipo.

Además: `default` (se valida igual que cualquier valor) y `required: true`. Los textos no pueden tener saltos de línea ni
caracteres de control (así nadie cuela una línea nueva en un archivo de configuración) y miden como mucho 512 caracteres.

### `ports`

```yaml
ports:
  - {key: game, label: Puerto del juego, protocol: udp, default: 27015}
```

`protocol` es `tcp`, `udp` o `both`; `default` va de 1024 a 65535. Colmena reserva los puertos para que dos instancias no
choquen y deja al usuario cambiarlos.

### `limits` y `restart`

```yaml
limits: {ram_mb: 2048, cpu_percent: 0}          # 0 = sin límite; RAM mínima 64; CPU de 0 a 100 (% del equipo entero)
restart: {enabled: true, max_attempts: 3, delay_s: 10}   # reintentos tras una caída (1-20) y espera (1-3600 s)
```

### `start`: qué programa se lanza

Un bloque por sistema: `windows`, `linux` o `default` (se usa si no hay uno específico; sin bloque para el sistema
actual, la plantilla aparece como no compatible).

```yaml
start:
  linux:
    command: ./server
    args: ["-port={{ports.game}}", "-name={{vars.server_name}}"]
    env: {LD_LIBRARY_PATH: "."}
    workdir: bin        # opcional, relativo a la carpeta de la instancia
```

- `command` solo admite `{{sys.*}}` (hoy `{{sys.colmena}}`, el propio ejecutable, para plantillas de demostración): **quién
  se ejecuta lo decide la plantilla, nunca un valor del usuario**. No se permiten scripts (`.bat`, `.cmd`, `.ps1`,
  `.sh`): lanza el programa directamente.
- `provider`, en lugar de `command`, deja que el [proveedor](#provider-software-que-se-resuelve-al-instalar) de `install` elija el programa y sus
  opciones; `args` va detrás.
- Cada elemento de `args` es **un argumento**: aunque el valor tenga espacios, no se parte ni se interpreta. Si un
  argumento empieza por un hueco de texto, Colmena rechaza valores que empiecen por `-` (para que nadie convierta tu
  argumento en otra opción). Escribe `-name={{vars.x}}` en vez de `-name`, `{{vars.x}}`.
- `env` son variables de entorno; `workdir` debe quedarse dentro de la instancia.

### Huecos `{{ámbito.clave}}`

| Hueco | Qué pone |
|---|---|
| `{{vars.clave}}` | El valor de una variable |
| `{{ports.clave}}` | El puerto asignado |
| `{{limits.ram_mb}}`, `{{limits.cpu_percent}}` | Los límites de la instancia |
| `{{instance.id}}`, `{{instance.name}}` | Identificador y nombre de la instancia |
| `{{sys.colmena}}` | Ruta del ejecutable de Colmena (solo en `command`) |

Un hueco que no existe (`{{vars.typo}}`) es un error de la plantilla, no una cadena vacía. Los valores se insertan tal
cual y no se vuelven a interpretar.

### `console`: entender lo que imprime el juego

Expresiones regulares (sintaxis de Go) aplicadas a cada línea. Donde se indican grupos con nombre, son obligatorios:

| Campo | Para qué | Grupos |
|---|---|---|
| `ready` | Detectar «ya está listo» | — |
| `join`, `leave` | Entra o sale un jugador | `(?P<player>...)` |
| `chat` | Mensaje de chat | `(?P<player>...)` y `(?P<message>...)` |
| `metrics` (lista) | Números en vivo | al menos `(?P<players>...)` o `(?P<players_max>...)` |
| `level` y `levels` | Nivel de cada línea (`debug`, `info`, `warn`, `error`) | `(?P<level>...)`; `levels` traduce palabras del juego a esos cuatro niveles |
| `max_players` | Capacidad máxima | admite huecos, p. ej. `"{{vars.max_players}}"` |

Todo es opcional: sin patrón, esa función no se usa.

### `stop`: cómo se apaga

```yaml
stop: {command: quit, timeout_s: 30}      # escribe «quit» en la consola del juego
# o bien
stop: {signal: interrupt, timeout_s: 30}  # equivale a Ctrl+C
```

Define `command` **o** `signal`, no los dos. Si pasado `timeout_s` (por defecto 30, máximo 600) el juego sigue vivo,
Colmena fuerza el cierre de todo su árbol de procesos.

### `install`: preparar la instancia

Lista de pasos que se ejecutan en orden dentro de la carpeta de la instancia. Cada paso lleva exactamente uno de estos:

- `download`: `url` (solo **https**, sin credenciales), `sha256` (**obligatorio**, 64 hex), `dest` y `max_mb` (por
  defecto 2048). Si la huella no coincide, la instalación falla. El destino no puede ser tu equipo ni tu red local.
- `extract`: `src` (un **zip** que ya está en la instancia) y `dest` opcional (por defecto, la raíz de la instancia). Se
  rechazan rutas que se salgan, enlaces trucados y zips gigantes.
- `write`: `dest`, `content` (con huecos) y `each_start: true` si debe reescribirse en **cada encendido** para aplicar
  cambios de variables.

- `provider`: un trabajo que no cabe en pasos fijos. Como mucho uno por plantilla; ver el apartado siguiente.

Todas las rutas son relativas a la instancia y se validan: nada de rutas absolutas, `..` ni nombres reservados de
Windows (`CON`, `NUL`...).

### `provider`: software que se resuelve al instalar

`download` exige una dirección y una huella fijas, y eso no sirve para «la última versión de Paper». Un **proveedor** la
averigua en el momento, descarga con la huella que publica la fuente y sabe cómo arrancarla. Los proveedores son un
**conjunto cerrado escrito en Go dentro de Colmena**: una plantilla los elige por su nombre y les da datos, pero no puede
traer código, comandos ni direcciones.

```yaml
install:
  - provider:
      name: minecraft-server
      software: "{{vars.software}}"
      mc_version: "{{vars.mc_version}}"
      eula: "{{vars.eula_accepted}}"
      port: "{{ports.game}}"
      ram_mb: "{{vars.ram_mb}}"
start:
  default: {provider: minecraft-server}
```

Un dato desconocido, uno obligatorio que falta o un nombre que no existe son errores de la plantilla. Hoy solo hay un
proveedor, `minecraft-server` (ejemplo completo: [`templates/minecraft-java.yaml`](../templates/minecraft-java.yaml)):

| Dato | Obligatorio | Qué es |
|---|---|---|
| `software` | sí | `vanilla`, `paper`, `purpur`, `folia`, `fabric`, `quilt`, `forge` o `neoforge` |
| `mc_version` | sí | Una versión publicada (`1.21.11`) o `latest`. Al reinstalar, `latest` **no** cambia de versión: actualizar convierte el mundo para siempre y hay que pedirlo |
| `loader_version` | no | Versión concreta del cargador de mods (Fabric, Quilt, Forge o NeoForge); vacía usa la estable más nueva |
| `eula` | sí | Exactamente un hueco de una variable con `accept: true`. Una plantilla no puede dar el EULA por aceptado; sin aceptar no se descarga nada ni se escribe `eula.txt` |
| `port` | sí | Exactamente un hueco de `ports`. Se escribe como `server-port` en cada encendido |
| `ram_mb` | sí | Memoria del juego, desde 512. Con un límite de RAM en la instancia se recorta para que quepa |
| `jvm_profile` | no | `recommended` (por defecto) o `advanced` |
| `jvm_args` | no | Opciones de Java del perfil avanzado, de una lista cerrada de formas: sin agentes, rutas, archivos de opciones ni órdenes ante errores |
| `motd`, `max_players`, `difficulty`, `gamemode`, `online_mode` | no | Se escriben en `server.properties` al instalar y cuando cambian; lo que se edite en el archivo se respeta |
| `whitelist`, `view_distance`, `simulation_distance` | no | Opcionales: si llegan vacías se conserva el valor de Minecraft o el que ya hubiera en `server.properties` |

Qué hace, en orden: busca la versión, consigue el Java que pide (uno del equipo de esa misma versión y de 64 bits, o
Temurin en `runtimes/` dentro de los datos de Colmena), descarga el servidor, ejecuta el instalador de Fabric, Quilt,
Forge o NeoForge con opciones fijas y sin shell, escribe `eula.txt` y `server.properties`, y anota lo instalado en
`colmena.lock.json`. Ese archivo va con la instancia y entra en las copias, así que restaurar una devuelve también su
versión.

### `commands`: lo que las tareas programadas pueden enviar

Las tareas programadas **solo** pueden mandar a la consola comandos de esta lista cerrada. Cada uno es una línea fija
con un hueco `{clave}` por parámetro (con llaves simples, no dobles):

```yaml
commands:
  - key: say
    label: Anunciar en el chat
    command: "say {text}"
    params:
      - {key: text, label: Mensaje, type: string, required: true, max: 200}
```

Reglas: la línea no puede empezar por un hueco (el comando lo decide la plantilla), cada parámetro debe usarse y existir,
y los parámetros no pueden ser `secret` (quedarían a la vista en la consola). Los parámetros se validan igual que las
variables.

### `backup`: cómo copiar los datos

```yaml
backup:
  format: tar.zst                 # o zip; por defecto tar.zst
  exclude: ["*.log", "cache/"]    # nunca se copian
  before:                         # con el juego encendido, antes de copiar
    - {command: save, wait: 'World saved$', timeout_s: 30}
  after: [say Copia terminada]    # al terminar, siempre
```

Los patrones de `exclude`: sin `/` se comparan con el nombre de cada archivo o carpeta (`*.log`, `cache`); con `/`, con la
ruta desde la instancia, y `**` vale por cualquier número de carpetas (`mapas/**/tiles`). Excluir una carpeta excluye
todo lo que contiene. En `before`, `wait` es la línea de consola que confirma que el comando terminó (si lo omites, no
se espera), `fail` la que dice que no se pudo (opcional; deja de esperar) y `timeout_s` el máximo de espera. Sin
confirmación la copia se hace igual, con un aviso.

## Ejemplo completo

Un juego inventado con binario para Windows y Linux. Verificado con Colmena: si lo copias a `templates/mi-juego.yaml`
carga sin avisos (la URL y la huella son de relleno: pon las reales de tu juego).

```yaml
# Ejemplo: un servidor de un juego inventado. Copia esto a <carpeta de datos>/templates/mi-juego.yaml.
schema: 1
id: mi-juego
version: 1.0.0
name: Mi juego
description: Servidor dedicado de un juego de ejemplo.
cover: mi-juego
category: ejemplo

variables:
  - key: server_name
    label: Nombre del servidor
    type: string
    default: Mi servidor
    max: 40
  - key: max_players
    label: Jugadores máximos
    type: int
    default: 16
    required: true
    min: 1
    max: 64
  - key: difficulty
    label: Dificultad
    type: enum
    options: [easy, normal, hard]
    default: normal
  - key: pvp
    label: Jugador contra jugador
    type: bool
    default: true
  - key: admin_password
    label: Contraseña de administración
    description: No se vuelve a mostrar en la interfaz y se tapa en la consola.
    type: secret
    max: 64

ports:
  - {key: game, label: Puerto del juego, protocol: udp, default: 27015}
  - {key: query, label: Puerto de consulta, protocol: tcp, default: 27016}

limits: {ram_mb: 2048, cpu_percent: 0}
restart: {enabled: true, max_attempts: 3, delay_s: 10}

start:
  windows:
    command: server.exe
    args:
      - "-port={{ports.game}}"
      - "-query={{ports.query}}"
      - "-players={{vars.max_players}}"
      - "-name={{vars.server_name}}"
      - "-difficulty={{vars.difficulty}}"
      - "-pvp={{vars.pvp}}"
  linux:
    command: ./server
    args:
      - "-port={{ports.game}}"
      - "-query={{ports.query}}"
      - "-players={{vars.max_players}}"
      - "-name={{vars.server_name}}"
      - "-difficulty={{vars.difficulty}}"
      - "-pvp={{vars.pvp}}"
    env:
      LD_LIBRARY_PATH: "."

console:
  ready: 'Server started'
  join: '(?P<player>\S+) joined the game$'
  leave: '(?P<player>\S+) left the game$'
  chat: '<(?P<player>[^>]+)> (?P<message>.+)$'
  metrics:
    - 'Players: (?P<players>\d+)/(?P<players_max>\d+)'
  level: '^\[(?P<level>[A-Z]+)\]'
  levels: {INFO: info, WARN: warn, ERROR: error}
  max_players: "{{vars.max_players}}"

stop:
  command: quit
  timeout_s: 30

install:
  - download:
      url: https://ejemplo.invalid/mi-juego-server-1.0.zip
      sha256: "0000000000000000000000000000000000000000000000000000000000000000"
      dest: server.zip
      max_mb: 500
  - extract: {src: server.zip}
  - write:
      dest: config/server.cfg
      each_start: true
      content: |
        name={{vars.server_name}}
        admin_password={{vars.admin_password}}

commands:
  - key: say
    label: Anunciar en el chat
    command: "say {text}"
    params:
      - {key: text, label: Mensaje, type: string, required: true, max: 200}
  - key: save
    label: Guardar el mundo
    command: save

backup:
  format: tar.zst
  exclude: ["*.log", "cache/"]
  before:
    - {command: save, wait: 'World saved$', timeout_s: 30}
```

## Consejos

1. **Empieza por copiar `testgame.yaml`** y cámbialo poco a poco. Colmena te dice qué campo falla.
2. **Calcula el SHA-256 real** del archivo que descargas (`sha256sum archivo` o `Get-FileHash archivo`) y pégalo.
   Cada vez que el proveedor del juego cambie el archivo, actualiza la huella.
3. **Fija las versiones**: una URL «última versión» con una huella fija se romperá sola cuando cambie.
4. **Un argumento por elemento.** No metas varios en una sola cadena.
5. **No pongas secretos en `default`** (no se permite) ni los escribas en archivos si el juego admite otra forma de
   recibirlos (por ejemplo, una variable de entorno en `env`).
6. **Prueba el cierre**: ¿el juego responde a `stop`? ¿Cuánto tarda en guardar? Ajusta `timeout_s`.
7. Si tu plantilla es de otra persona o de otro proyecto, respeta su licencia y conserva su aviso de copyright (ver
   [LEGAL.md](LEGAL.md)). **No empaques ni enlaces binarios de juegos con derechos reservados**: que los descargue cada
   usuario desde su origen oficial.

## Límites de hoy

- `schema: 1` es la única versión. Un campo desconocido es un error (así se detectan erratas).
- No hay herencia ni importaciones entre plantillas.
- Los pasos de `install` son cuatro. Una plantilla no puede ejecutar programas al instalar (a propósito): solo lo hacen
  los proveedores, con una lista cerrada de opciones.
