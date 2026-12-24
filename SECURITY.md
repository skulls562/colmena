# Política de seguridad

Colmena lanza programas en tu equipo y guarda cuentas y secretos, así que los fallos de seguridad nos importan de verdad.
Gracias por avisar con responsabilidad.

## Cómo reportar una vulnerabilidad

**No abras un issue público.** Usa el aviso privado de GitHub:

1. Ve a la pestaña **Security** del repositorio.
2. Pulsa **Report a vulnerability** (*Reportar una vulnerabilidad*).
3. Cuéntanos:
   - qué pasa y qué impacto tiene (qué podría hacer quien lo explote);
   - versión de Colmena y sistema operativo;
   - pasos para reproducirlo, o una prueba mínima;
   - si ya lo has comentado con alguien más.

Si la pestaña *Security* no estuviera disponible, abre un issue **sin detalles técnicos** pidiendo un contacto privado y te
responderemos por ahí.

No incluyas contraseñas, claves ni datos personales reales en el reporte.

## Qué esperar

- Acusamos recibo en un plazo razonable (el proyecto es voluntario: buscamos responder en **7 días**).
- Confirmamos el fallo, lo corregimos y publicamos una versión con la corrección. Te avisamos antes de hacerlo público.
- Te damos crédito en el registro de cambios si lo deseas.
- Pedimos que no publiques el fallo hasta que haya una versión corregida (o hayan pasado **90 días**).

## Qué consideramos una vulnerabilidad

Por ejemplo: saltarse el inicio de sesión o los roles, ejecutar comandos que no vienen de una plantilla, salirse de la
carpeta de una instancia, SSRF, CSRF, XSS, fuga de secretos, o un instalador que pueda ser engañado para instalar algo no
verificado.

Las limitaciones descritas en [docs/SEGURIDAD.md](docs/SEGURIDAD.md) (por ejemplo, que en Windows el juego corre con tu
usuario, o que el tráfico va en HTTP si abres Colmena a la red) son conocidas y documentadas; si crees que no están bien
descritas, abre un issue normal.

## Versiones con soporte

Mientras Colmena esté en `0.x`, solo se corrige la última versión publicada.
