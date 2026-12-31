# Prestar un servidor a un amigo

En pruebas y apagado. Lo permite la dueña del equipo en Administración, Conexiones, «Prestar servidores». Las dos personas
necesitan Colmena, cada una en su equipo, con el ajuste encendido.

## Cómo se hace

1. **Añadíos.** En Mi cuenta, Conexiones, Amigos, cada uno copia su código y se lo manda al otro. Después leed los números en una
   llamada: el que ves de tu amigo tiene que ser el que él ve como suyo.
2. **Préstalo.** Con el servidor apagado, en su pestaña Copias. Desde ese momento no se enciende en tu equipo.
3. **Manda el archivo** `.colmena-prestamo` por donde quieras. Solo lo abre esa persona.
4. **Tu amigo lo recibe** en Nuevo servidor, mira qué programas trae y decide cuáles entran. Hasta entonces no se enciende.
5. **Te lo devuelve** igual: lo apaga, pulsa Devolver y te manda el archivo. Tú lo cargas en «Recibir la devolución».

Si no vuelve, pulsa Recuperarlo: sigue como estaba cuando lo prestaste. Lo que llegue después entra como otro servidor, sin tocar el
tuyo. Hay que prestarlo **antes** de irse: con tu equipo apagado nadie puede sacarlo de ahí.

## Qué te protege

- **De quién viene.** El archivo va cifrado para una persona y firmado por la otra, con la huella de cada archivo. Uno manipulado,
  cortado, de un desconocido o dirigido a otra persona se rechaza entero.
- **Los programas esperan.** Plugins, mods, scripts, bases de datos con código, operadores, lista blanca y todo lo que Colmena no
  reconoce se guardan fuera de la carpeta del servidor, y nada viene marcado. También a la vuelta: si tu amigo cambió un plugin, se
  queda el tuyo hasta que decidas.
- **Cómo se ejecuta lo decides tú.** Las opciones de Java, la memoria, los puertos y las condiciones aceptadas nunca vienen de fuera, y
  el programa del servidor lo descarga cada Colmena de su sitio oficial.
- **Tu mundo no se pisa.** La devolución solo se coloca encima si tu carpeta está exactamente como la prestaste y vuelve con el mismo
  software (de Paper a Vanilla, tus plugins dejarían de protegerlo), y antes se guarda una copia. Si no, entra aparte.

## Qué no te protege

Presta y recibe solo con gente de confianza. En particular:

- **Lo que no es un programa entra sin preguntar.** Un paquete de datos puede dar permisos de operador a alguien o romper el mundo, y los
  ajustes de un plugin pueden mandarle ejecutar comandos o conectarse a otro sitio.
- **Quién puede entrar viene del original.** Si el servidor que te prestan no comprueba las cuentas de Minecraft o no tiene lista
  blanca, el tuyo tampoco: míralo en Ajustes antes de abrirlo a Internet.
- **Un plugin aprobado puede hacer lo que quiera** con los permisos del servidor. Colmena no sabe si es bueno: si dudas, bájalo tú.
- **Los vetos vuelven como los deje la otra persona.** Si quitó alguno mientras lo tenía, al volver tampoco está: repásalos en Jugadores.
- **Pueden irse contraseñas.** Colmena vacía las que reconoce en los ajustes; las que un plugin guarde en su base de datos o con un nombre
  raro van dentro.
- **Prestar es dar una copia.** Recuperar el servidor o quitar a un amigo no borra lo que ya descargó, y lo que mandaste antes lo podrá
  abrir siempre.
- **La identidad está en la carpeta de datos.** Quien se la lleve puede hacerse pasar por ti, y si la pierdes cambia tu código y no se
  abre lo que te mandaron al de antes.
- **Nadie de fuera ha revisado este diseño todavía.**

Los detalles para quien usa la API están en [API.md](API.md), «Prestar un servidor».
