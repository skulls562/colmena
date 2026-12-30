package props

// Tipos de ajuste.
const (
	TypeString = "string"
	TypeInt    = "int"
	TypeBool   = "bool"
	TypeEnum   = "enum"
)

// Claves con trato especial.
const (
	// FileName es el archivo de ajustes de Minecraft.
	FileName = "server.properties"
	// ServerPort lo decide Colmena, que reparte los puertos entre instancias.
	ServerPort = "server-port"
	ServerIP   = "server-ip"
)

// Setting describe un ajuste de server.properties.
type Setting struct {
	Key         string
	Label       string
	Description string
	Type        string
	Default     string
	Min, Max    int // solo con TypeInt
	Options     []string
	// Simple indica que sale en el modo sencillo.
	Simple bool
	// Secret es una clave: se puede cambiar, pero no se vuelve a mostrar.
	Secret bool
	// Locked explica por qué no se cambia aquí; vacío si se puede.
	Locked string
	// Admin exige ser el dueño del servidor (seguridad, acceso, red o puertos externos).
	Admin bool
	// Since y Until son las versiones de Minecraft que lo tienen; vacío, sin tope.
	Since, Until string
	// Lines admite un salto de línea.
	Lines bool
	// check es una comprobación propia; devuelve el problema o "".
	check func(string) string
}

const maxInt = 1<<31 - 1

// recentNote es para ajustes nuevos cuyo efecto exacto no se ha comprobado.
const recentNote = "Ajuste reciente de Minecraft. Déjalo como está salvo que sepas para qué lo necesitas."

func text(key, label, description, def string) Setting {
	return Setting{Key: key, Label: label, Description: description, Type: TypeString, Default: def}
}

func flag(key, label, description string, def bool) Setting {
	value := "false"
	if def {
		value = "true"
	}
	return Setting{Key: key, Label: label, Description: description, Type: TypeBool, Default: value}
}

func number(key, label, description, def string, low, high int) Setting {
	return Setting{Key: key, Label: label, Description: description, Type: TypeInt, Default: def, Min: low, Max: high}
}

func choice(key, label, description, def string, options ...string) Setting {
	return Setting{Key: key, Label: label, Description: description, Type: TypeEnum, Default: def, Options: options}
}

func (s Setting) simple() Setting                       { s.Simple = true; return s }
func (s Setting) secret() Setting                       { s.Secret = true; return s }
func (s Setting) lines() Setting                        { s.Lines = true; return s }
func (s Setting) since(v string) Setting                { s.Since = v; return s }
func (s Setting) until(v string) Setting                { s.Until = v; return s }
func (s Setting) locked(why string) Setting             { s.Locked = why; return s }
func (s Setting) admin() Setting                        { s.Admin = true; return s }
func (s Setting) checked(f func(string) string) Setting { s.check = f; return s }

// catalog son los ajustes conocidos, en el orden en que se enseñan. Las versiones salen de los
// server.properties que escriben los servidores oficiales de 1.16.5 a 26.4.1.
var catalog = []Setting{
	text("motd", "Mensaje de bienvenida", "Lo que se lee bajo el nombre del servidor en la lista de Minecraft. Admite dos líneas y colores con §.", "A Minecraft Server").simple().lines(),
	choice("difficulty", "Dificultad", "En pacífico no hay monstruos; en difícil el hambre puede matar.", "easy", "peaceful", "easy", "normal", "hard").simple(),
	choice("gamemode", "Modo de juego", "Con el que empiezan los jugadores nuevos.", "survival", "survival", "creative", "adventure", "spectator").simple(),
	number("max-players", "Jugadores máximos", "Cuántos pueden estar a la vez.", "20", 1, 100000).simple(),
	flag("pvp", "Jugador contra jugador", "Permite que los jugadores se hagan daño entre sí. Desde Minecraft 1.21.9 es una regla del mundo (gamerule).", true).simple().until("1.21.8"),
	flag("online-mode", "Comprobar cuentas de Minecraft", "Solo entran cuentas compradas y verificadas. Si lo apagas, cualquiera puede entrar con el nombre de otro, también con el de un operador.", true).simple().admin(),
	flag("white-list", "Lista blanca", "Solo entran los jugadores que añadas a la lista. Desde Minecraft 26.3 viene encendida.", false).simple().admin(),
	number("view-distance", "Distancia de vista", "Cuántos chunks ve cada jugador. Es lo que más pesa: si va lento, bájala.", "10", 2, 32),
	number("simulation-distance", "Distancia de simulación", "A cuántos chunks de un jugador se mueven las criaturas y crecen los cultivos.", "10", 2, 32).since("1.18"),
	number(ServerPort, "Puerto", "Por el que se conectan los jugadores.", "25565", 1024, 65535).locked("lo asigna Colmena; cámbialo en los puertos de la instancia"),
	text("level-seed", "Semilla", "Decide cómo es el mundo. Solo cuenta al crearlo: cambiarla después no toca el mundo que ya existe.", "").simple(),
	text("level-name", "Carpeta del mundo", "El mundo que se abre. Si no existe, se crea uno nuevo.", "world").checked(folderName),

	flag("hardcore", "Extremo", "Quien muere se queda de espectador.", false),
	flag("force-gamemode", "Forzar el modo de juego", "Vuelve a poner el modo por defecto a cada jugador al entrar.", false),
	flag("enforce-whitelist", "Expulsar a quien salga de la lista blanca", "Echa en el momento a quien quites de la lista.", false).admin(),
	number("spawn-protection", "Protección del punto de aparición", "Radio en bloques donde solo construyen los operadores. 0 la quita.", "16", 0, maxInt),
	number("player-idle-timeout", "Expulsar por inactividad", "Minutos sin moverse antes de echar a un jugador. 0 no echa a nadie.", "0", 0, 525600),
	number("pause-when-empty-seconds", "Pausar sin jugadores", "Segundos que el servidor espera vacío antes de pausarse. 0 o menos no lo pausa nunca.", "60", -1, maxInt).since("1.21.2"),
	flag("allow-flight", "Permitir volar", "No expulsa a quien vuela en supervivencia. Hace falta con muchos mods y plugins.", false),
	flag("allow-nether", "Permitir el Nether", "Los portales llevan al Nether.", true).until("1.21.8"),
	flag("enable-command-block", "Bloques de comandos", "Permite que funcionen los bloques de comandos.", false).until("1.21.8"),
	flag("spawn-monsters", "Monstruos", "Aparecen monstruos.", true).until("1.21.8"),
	flag("spawn-animals", "Animales", "Aparecen animales.", true).until("1.21.1"),
	flag("spawn-npcs", "Aldeanos", "Aparecen aldeanos.", true).until("1.21.1"),
	flag("generate-structures", "Generar estructuras", "Aldeas, templos y demás en las zonas nuevas.", true),
	text("level-type", "Tipo de mundo", "minecraft:normal, minecraft:flat, minecraft:large_biomes, minecraft:amplified o el de un mod. Solo cuenta al crear el mundo.", "minecraft:normal"),
	text("generator-settings", "Ajustes del generador", "JSON para mundos planos o a medida. Solo cuenta al crear el mundo.", "{}"),
	number("max-world-size", "Radio máximo del mundo", "En bloques.", "29999984", 1, 29999984),
	text("initial-enabled-packs", "Paquetes de datos encendidos al crear el mundo", "Separados por comas.", "vanilla").since("1.19.3"),
	text("initial-disabled-packs", "Paquetes de datos apagados al crear el mundo", "Separados por comas.", "").since("1.19.3"),

	text("server-ip", "Dirección en la que escucha", "Déjala vacía para aceptar conexiones por cualquier red de este equipo.", "").admin(),
	flag("enable-status", "Aparecer en línea", "Responde a la lista de servidores.", true),
	flag("enable-legacy-status", "Responder a juegos muy antiguos", "Contesta a la lista de servidores de versiones viejas.", true).since("26.4"),
	flag("hide-online-players", "Ocultar quién está conectado", "La lista de servidores no enseña nombres.", false).since("1.18"),
	number("status-heartbeat-interval", "Intervalo del aviso de estado", "Segundos entre avisos al servicio de administración. 0 lo apaga.", "0", 0, maxInt).since("1.21.9"),
	text("status-contact-details", "Datos de contacto", recentNote, "").since("26.4"),
	flag("prevent-proxy-connections", "Rechazar proxys y VPN", "Compara la dirección del jugador con la que vio Mojang.", false).admin(),
	flag("enforce-secure-profile", "Exigir chat firmado", "Solo entran jugadores con la firma de Mojang en el chat.", true).since("1.19").admin(),
	flag("accepts-transfers", "Aceptar traslados", "Admite jugadores que otro servidor envía a este.", false).since("1.20.5").admin(),
	text("allowed-connection-ids", "Conexiones permitidas", recentNote, "").since("26.4").admin(),
	number("key-rotation-period-seconds", "Renovación de claves", recentNote, "60", 0, maxInt).since("26.4").admin(),
	number("network-compression-threshold", "Compresión de red", "Tamaño en bytes desde el que se comprime. -1 la quita.", "256", -1, maxInt),
	number("rate-limit", "Límite de paquetes", "Paquetes por segundo antes de expulsar a un jugador. 0 lo quita.", "0", 0, maxInt),
	flag("log-ips", "Anotar direcciones IP", "Guarda en el registro la dirección de cada jugador.", true).since("1.20.2").admin(),
	number("chat-spam-threshold-seconds", "Freno al spam en el chat", "Segundos de margen antes de expulsar por escribir demasiado.", "10", 0, maxInt).since("26.3"),
	number("command-spam-threshold-seconds", "Freno al spam de comandos", "Segundos de margen antes de expulsar por repetir comandos.", "10", 0, maxInt).since("26.3"),
	flag("use-native-transport", "Red optimizada en Linux", "Usa el sistema de red propio de Linux.", true),

	number("op-permission-level", "Permisos de los operadores", "1 toca el spawn, 2 usa trucos, 3 administra jugadores y 4 puede apagar el servidor.", "4", 0, 4).admin(),
	number("function-permission-level", "Permisos de las funciones", "Lo que pueden hacer las funciones de un paquete de datos.", "2", 1, 4).admin(),
	flag("broadcast-console-to-ops", "Avisar a los operadores de la consola", "Ven en el juego lo que se ejecuta desde la consola.", true).admin(),
	flag("broadcast-rcon-to-ops", "Avisar a los operadores de RCON", "Ven en el juego lo que se ejecuta por RCON.", true).admin(),

	text("resource-pack", "Paquete de recursos", "Dirección de un zip que se ofrece a los jugadores al entrar.", ""),
	text("resource-pack-id", "Identificador del paquete de recursos", "UUID, opcional.", "").since("1.20.3"),
	text("resource-pack-sha1", "Huella del paquete de recursos", "SHA-1 del zip: 40 cifras hexadecimales.", "").checked(sha1Sum),
	flag("require-resource-pack", "Exigir el paquete de recursos", "Expulsa a quien no lo acepte.", false).since("1.17"),
	text("resource-pack-prompt", "Texto al ofrecer el paquete", "Mensaje en formato JSON.", "").since("1.17"),
	flag("enable-code-of-conduct", "Código de conducta", "Enseña las normas de la carpeta codeofconduct antes de entrar.", false).since("1.21.9"),
	text("bug-report-link", "Enlace para avisar de fallos", "Se enseña a quien pierde la conexión.", "").since("1.21"),
	text("text-filtering-config", "Filtro de texto", "Configuración de un servicio de filtrado de chat.", ""),
	number("text-filtering-version", "Versión del filtro de texto", "Formato del servicio de filtrado.", "0", 0, 1).since("1.21.2"),

	number("max-tick-time", "Tiempo máximo por ciclo", "Milisegundos antes de dar el servidor por colgado y cerrarlo. -1 no lo cierra nunca.", "60000", -1, maxInt),
	number("entity-broadcast-range-percentage", "Distancia a la que se ven las criaturas", "En porcentaje. Bajarla ahorra red.", "100", 10, 1000),
	number("max-chained-neighbor-updates", "Actualizaciones en cadena", "Tope de bloques que se actualizan seguidos. Un número negativo quita el tope.", "1000000", -1, maxInt).since("1.19"),
	flag("sync-chunk-writes", "Escritura segura del mundo", "Espera a que el disco confirme cada escritura: más lento, pero un apagón no estropea el mundo.", true),
	choice("region-file-compression", "Compresión del mundo", "deflate ocupa menos; lz4 gasta menos procesador.", "deflate", "deflate", "lz4", "none").since("1.20.5"),
	flag("enable-jmx-monitoring", "Vigilancia JMX", "Publica medidas para herramientas de Java.", false).admin(),

	flag("enable-query", "Consulta GameSpy", "Responde a páginas que listan servidores. Colmena no reserva su puerto.", false).admin(),
	number("query.port", "Puerto de consulta", "UDP. Colmena no lo reserva.", "25565", 1024, 65535).admin(),
	flag("enable-rcon", "RCON", "Consola remota sin cifrar. Colmena no la necesita: no la abras a Internet.", false).admin(),
	number("rcon.port", "Puerto de RCON", "Colmena no lo reserva.", "25575", 1024, 65535).admin(),
	text("rcon.password", "Contraseña de RCON", "No se vuelve a mostrar.", "").secret().admin(),
	flag("management-server-enabled", "Servicio de administración de Minecraft", "Permite que otros programas administren el servidor. Colmena no lo necesita.", false).since("1.21.9").admin(),
	text("management-server-host", "Dirección del servicio de administración", "", "localhost").since("1.21.9").admin(),
	number("management-server-port", "Puerto del servicio de administración", "0 elige uno libre.", "0", 0, 65535).since("1.21.9").admin(),
	text("management-server-secret", "Clave del servicio de administración", "La crea Minecraft. No se vuelve a mostrar.", "").secret().since("1.21.9").admin(),
	text("management-server-allowed-origins", "Orígenes del servicio de administración", "Páginas que pueden usarlo, separadas por comas.", "").since("1.21.11").admin(),
	flag("management-server-tls-enabled", "Cifrar el servicio de administración", "", true).since("1.21.9").admin(),
	text("management-server-tls-keystore", "Almacén de claves del servicio de administración", "Ruta de un archivo PKCS12.", "").since("1.21.9").admin(),
	text("management-server-tls-keystore-password", "Contraseña del almacén de claves", "No se vuelve a mostrar.", "").secret().since("1.21.9").admin(),
}
