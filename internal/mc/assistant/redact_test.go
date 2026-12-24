package assistant

import (
	"strings"
	"testing"
)

func TestSecretsNeverLeave(t *testing.T) {
	r := newRedactor([]string{"SuperClaveRcon", "abc"}, []string{`C:\Users\usuario\AppData\Local\Colmena\instances\i1`, "/var/lib/colmena/instances/i1", "/"})
	for in, gone := range map[string]string{
		`[INFO] rcon.password=hunter2 ok`:                                      "hunter2",
		`conectando con password: "mi clave larga" a`:                          "mi clave larga",
		`{"api_key":"abcd1234"}`:                                               "abcd1234",
		`la contraseña es hunter2`:                                             "hunter2",
		`the password is abcdef1`:                                              "abcdef",
		`mi contraseña es perro`:                                               "perro",
		`mi clave es hunter2`:                                                  "hunter2",
		`mi clave: hunter2`:                                                    "hunter2",
		`discord-token = xyzxyzxyz`:                                            "xyzxyzxyz",
		`--accessToken 00112233 --version`:                                     "00112233",
		`Authorization: Bearer abc.def-ghi123`:                                 "abc.def-ghi123",
		`jdbc:mysql://root:toor99@db:3306/mc`:                                  "toor99",
		`eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0In0.abc_def`:                     "eyJhbGci",
		`clave sk-ant-api03-AAAABBBBCCCC`:                                      "AAAABBBB",
		`ghp_0123456789abcdefghijABCD`:                                         "0123456789",
		`https://discord.com/api/webhooks/123/abcDEF`:                          "abcDEF",
		`correo de ana.lopez@example.com`:                                      "ana.lopez",
		`UUID 678d6c50-88e3-3a42-89e7-db7a7dbaf5cb`:                            "678d6c50",
		`hash 0123456789abcdef0123456789abcdef`:                                "0123456789abcdef",
		`tok Ab3dEf6hIj9kLm2nOp5qRs8tUv1wXy4z_-`:                               "Ab3dEf6h",
		"-----BEGIN RSA PRIVATE KEY-----\nMIIabc\n-----END RSA PRIVATE KEY---": "MIIabc",
		`usa SuperClaveRcon para entrar`:                                       "SuperClaveRcon",
		"mySQLPassword: 'hunter2":                                              "hunter2",
		`{\"password\":\"hunter2\"}`:                                           "hunter2",
		`password=Abc,hunter2`:                                                 "hunter2",
		`password: mi clave hunter2`:                                           "hunter2",
		`GET /x?key=hunter2abc&b=1`:                                            "hunter2",
		`IDENTIFIED BY 'hunter2'`:                                              "hunter2",
		`Could not execute command: l hunter2`:                                 "hunter2",
		`Authorization: Token 9f8e7d6c5b4a`:                                    "9f8e7d",
		`en D:/Mis Juegos/Familia Pérez/server.jar`:                            "Pérez",
		`Steve tried /login hunter2 too fast`:                                  "hunter2",
		`Command exception: /register hunter2 hunter2`:                         "hunter2",
		`[CommandBlocker] Steve ran: /l hunter2`:                               "hunter2",
		`executing 'changepassword oldpw123 newpw456'`:                         "oldpw123",
		`dispatched changepassword oldpass newpass`:                            "newpass",
		`/authme:changepassword Steve nuevaclave`:                              "nuevaclave",
		`pass=hunter2`:                                                         "hunter2",
		`DB_PASS: hunter2`:                                                     "hunter2",
		`rcon pw hunter2`:                                                      "hunter2",
		`with password 'hunter dos'`:                                           "hunter dos",
		`license key: ABCD-EFGH-IJKL-MNOP`:                                     "EFGH",
		`usando ABCD-EFGH-IJKL-MNOP`:                                           "EFGH",
		`https://discord.com/api/v10/webhooks/1/abcdefghijklmnop`:              "abcdefghijklmnop",
		`conecta con db.familia.duckdns.org`:                                   "familia",
		`conecta con mysql.miempresa.com:3306`:                                 "miempresa",
		`en \\NAS-CASA\Users\usuario\mc\x.jar`:                                 "NAS-CASA",
		`en D:\Mis Juegos\Familia Pérez\server.jar`:                            "Pérez",
		`de 203.0.113.9:25565 y 2001:db8::1`:                                   "203.0.113.9",
		`en C:\Users\usuario\Documents\x.jar`:                                  "usuario",
		`en C:\Users\Ana Pérez\AppData\y.jar`:                                  "Pérez",
		`en C:/Users/usuario/a.txt`:                                            "usuario",
		`en D:\Juegos\Privado\server.jar`:                                      "Privado",
		`en /home/ana/mc/plugins/X.jar`:                                        "ana",
		`en /Users/ana/mc`:                                                     "ana",
		`en /var/lib/colmena/instances/i1/plugins/X.jar`:                       "/var/lib",
		`en "/opt/cosas/privadas/x.log"`:                                       "privadas",
	} {
		if got := r.hide(in); strings.Contains(got, gone) {
			t.Errorf("%q deja ver %q: %q", in, gone, got)
		}
	}
	// Lo que hace falta para entender el fallo se queda.
	for _, keep := range []string{
		"java.lang.NoClassDefFoundError: net/minecraft/client/gui/screens/Screen", "\tat com.ejemplo.plugin.ClaseLargaDeVerdadConNombre.metodo(Archivo.java:123)",
		"[12:34:56 ERROR]: Could not load 'plugins/Mi Plugin-1.2.3.jar' in folder 'plugins'", "Can't keep up! Running 5012ms or 100 ticks behind", "view-distance=10",
		"Could not pass event PlayerJoinEvent to Tienda v1.2", "\tat java.base/java.lang.Thread.run(Thread.java:1583)", "The password is too short", "logging in to example", "Failed to register event",
		"org.bukkit.plugin.UnknownDependencyException: Unknown/missing dependency plugins: [Vault]",
	} {
		if got := r.hide(keep); got != keep {
			t.Errorf("tapa de más: %q -> %q", keep, got)
		}
	}
	if got := r.hide(`C:\Users\usuario\AppData\Local\Colmena\instances\i1\plugins\X.jar`); got != `[servidor]\plugins\X.jar` {
		t.Errorf("%q", got)
	}
	if got := (redactor{}).hide("de 203.0.113.9"); got != "de [ip]" {
		t.Errorf("%q", got)
	}
}

func TestTextIsTidied(t *testing.T) {
	if got := tidyText("a\r\n\r\n\n\nb\x00\u202ec\td\xff", 50); got != "a\n\nbc d?" {
		t.Errorf("%q", got)
	}
	if got := tidyText(strings.Repeat("ñ", 50), 10); got != strings.Repeat("ñ", 10)+"…" {
		t.Errorf("%q", got)
	}
}

func TestOnlyKnownLinksSurvive(t *testing.T) {
	for in, want := range map[string]string{
		"mira https://modrinth.com/plugin/chunky.":                              "mira https://modrinth.com/plugin/chunky.",
		"lee https://aka.ms/MinecraftEULA":                                      "lee https://aka.ms/MinecraftEULA",
		"baja https://evil.example/fix.jar ya":                                  "baja [enlace quitado] ya",
		"baja http://modrinth.com/x":                                            "baja [enlace quitado]",
		"https://modrinth.com.evil.example/x":                                   "[enlace quitado]",
		"https://modrinth.com@evil.example/x":                                   "[enlace quitado]",
		"![x](https://evil.example/?d=secreto)":                                 "![x]([enlace quitado])",
		"baja parche-oficial.com/fix.jar":                                       "baja [enlace quitado]",
		"baja net.parche-mc.com/fix.jar":                                        "baja [enlace quitado]",
		"entra en me.parche.xyz":                                                "entra en [enlace quitado]",
		"falla java.io y sun.net":                                               "falla java.io y sun.net",
		"mira //evil.example/x":                                                 "mira [enlace quitado]",
		"entra en evil.io":                                                      "entra en [enlace quitado]",
		"está en modrinth.com/plugin/x":                                         "está en modrinth.com/plugin/x",
		"java.io.IOException en com.tienda.Main y config.yml de Chunky-1.2.jar": "java.io.IOException en com.tienda.Main y config.yml de Chunky-1.2.jar",
		"entra en www.evil.example":                                             "entra en [enlace quitado]",
		"javascript:alert(1)":                                                   "[enlace quitado])",
		"sin enlaces, data: 5 y la hora 10:00 también":                          "sin enlaces, data: 5 y la hora 10:00 también",
	} {
		if got, removed := unlink(in); got != want || removed != (in != want) {
			t.Errorf("%q -> %q", in, got)
		}
	}
}
