# Límites legales del proyecto

- No se lee, descompila ni copia código de productos propietarios (por ejemplo AMP de CubeCoders).
- No se copian sus textos, logos, nombres ni diseño. Solo se toman ideas generales de funciones.
- Las plantillas de terceros solo se importan si su licencia lo permite (MIT, Apache-2.0), conservando su aviso
  de copyright. Código GPL/AGPL no se copia.
- SteamCMD y los binarios de los juegos los descarga cada usuario en su equipo; nunca se empaquetan aquí.
- Las marcas de los juegos pertenecen a sus dueños.
- **Minecraft** es una marca de Mojang Synergies AB. **Colmena no está afiliado a Mojang ni a Microsoft** y nunca redistribuye archivos de Mojang.
- **Minecraft.** Colmena no es un producto oficial de Minecraft, no está aprobado por Mojang ni Microsoft ni asociado a ellos.
  No incluye, modifica ni reparte archivos suyos: el servidor lo descarga cada equipo de los servidores de Mojang.
- El **EULA de Minecraft** (https://aka.ms/MinecraftEULA) lo acepta cada usuario de forma expresa antes de instalar. Colmena
  solo escribe `eula=true` después, y la interfaz debe enlazarlo junto a la casilla, sin marcarla de antemano.
- Paper, Purpur, Folia, Fabric, Quilt, Forge y NeoForge son proyectos ajenos con sus propias licencias; también se
  descargan de su origen. Sus instaladores oficiales se ejecutan sin modificar.
- Los **plugins, mods y modpacks** son de sus autores, con sus licencias. Los descarga cada equipo de la tienda donde están publicados; Colmena no los aloja ni
  los reparte. Si un autor no permite que otros programas descarguen su archivo (`allowModDistribution` en CurseForge), se respeta y lo baja el usuario a mano.
- **CurseForge** se usa solo con la clave personal de cada usuario; Colmena no trae ninguna.
- **Java** es Eclipse Temurin (GPLv2 con excepción Classpath), descargado de Adoptium por cada equipo con sus avisos de licencia.
- Las opciones de arranque recomendadas parten de la guía pública de Aikar y PaperMC.
- **Bibliotecas de terceros** del túnel: `yamux` (HashiCorp, MPL-2.0, sin modificar), `go-proxyproto` (Apache-2.0) y `golang.org/x/time` (BSD-3). Las tres son compatibles con MIT; al publicar ejecutables hay que
  incluir sus avisos y decir dónde está el código de yamux (https://github.com/hashicorp/yamux).
- **El relay** (`colmena-relay`) es avanzado y opcional: solo para quien ya tiene su propio servidor. Lo instala y lo administra cada quien, bajo su responsabilidad; el proyecto no ofrece ninguno. [RELAY.md](RELAY.md) trae plantillas de términos y privacidad, que no son asesoramiento legal.
- **Playit.gg, Tailscale y ZeroTier** son servicios ajenos con sus propias condiciones. Tailscale y ZeroTier solo se mencionan.
- **Agente de Playit** ([playit-agent](https://github.com/playit-cloud/playit-agent), BSD-2-Clause, © Developed Methods LLC): no se reparte con Colmena. Si el dueño de un servidor pulsa *Conectar con Playit*, su equipo baja el binario oficial desde GitHub y comprueba su huella. La cuenta y las condiciones de Playit son del usuario.
- **Texturas originales y skins de jugadores:** Colmena nunca incluye ni redistribuye archivos de Mojang. Las texturas originales se descargan solo si la dueña del equipo las activa tras aceptar el EULA (*Administración → Contenido*); las cabezas con skin se consultan directamente a Mojang desde tu equipo y se pueden apagar en *Administración → Conexiones*.
- **rclone** ([rclone](https://rclone.org), MIT): no se empaqueta con Colmena. Si una cuenta usa copias en Google Drive o sincronización, Colmena descarga el binario oficial desde GitHub (versión fija y huella SHA-256 comprobada).
- **Google, Google Drive y Discord** son servicios ajenos y opcionales con sus propias condiciones; las cuentas, credenciales propias y bots pertenecen a cada usuario.
- **Bot de Discord compartido** (`colmena-bot`): opcional. El proyecto no ofrece ni avala ninguna central. Quien lleva una responde de su aplicación ante Discord (condiciones y política para desarrolladores, política de privacidad incluida) y de los datos que pasan por ella: identificadores de Discord, nombres de jugadores y direcciones. [BOT-COMPARTIDO.md](BOT-COMPARTIDO.md) trae una plantilla de privacidad, que no es asesoramiento legal. Discord es una marca de Discord Inc.; Colmena no está afiliado a ella.
- **Licencias de dependencias:** ver [THIRD_PARTY_LICENSES.md](../THIRD_PARTY_LICENSES.md).
- Pendiente antes de publicar: que una persona lea el texto vigente del EULA y las normas de uso de cada fuente.
