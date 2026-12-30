# Firmar las versiones (para quien mantiene el proyecto)

`colmena update` solo instala lo que esté firmado con **tu clave**. Esta guía la crea y la pone en su sitio. Se hace **una vez**, en
unos 15 minutos, y **tú escribes la contraseña**: no se la pases a nadie, ni a un asistente de IA, ni la pegues en un chat.

Son dos archivos que van en pareja:

| Archivo | Qué es | Dónde va |
|---|---|---|
| `minisign2.key` | La clave **secreta**, cerrada con tu contraseña. Con ella se firma | Tu copia guardada y los secretos de GitHub. **Nunca** en el repositorio |
| `minisign2.pub` | La clave **pública**. Solo sirve para comprobar | Dentro de Colmena: `internal/update/colmena.pub` |

Mientras no hagas esto, el flujo de publicación falla: no crea un borrador sin firma.

## 1. Instala minisign

En PowerShell:

```powershell
winget install --id jedisct1.minisign -e
```

Cierra PowerShell, ábrelo otra vez y escribe `minisign -v`. Tiene que decir **2.0** o más. Con uno anterior (el de `apt` en Ubuntu lo es)
sale otro tipo de clave que Colmena no acepta. En otro sistema, descárgalo de <https://github.com/jedisct1/minisign/releases>.

## 2. Crea la clave

Primero inventa una contraseña larga y guárdala en tu gestor de contraseñas. Después:

```powershell
cd $HOME\Documents
minisign -G
```

Pide la contraseña dos veces. Mientras la escribes no se ve nada: es normal. Deja:

- la secreta en `C:\Users\TU_USUARIO\.minisign\minisign2.key`,
- la pública en `Documentos\minisign2.pub`.

## 3. Guarda una copia

Copia `minisign2.key` a un USB que guardes aparte, o adjúntala en tu gestor de contraseñas. Si la pierdes, o pierdes la contraseña, no
se puede recuperar ([qué hacer](#si-la-pierdes-o-te-la-roban)).

## 4. Pon la pública en Colmena

Desde la carpeta del repositorio:

```powershell
Copy-Item $HOME\Documents\minisign2.pub internal\update\colmena.pub
go test ./internal/update -run TestEmbeddedKey
```

Si dice `ok`, guarda el cambio y súbelo:

```powershell
git add internal/update/colmena.pub
git commit -m "feat: clave pública para comprobar las versiones"
git push
```

## 5. Pon la secreta en GitHub

Con el [programa de GitHub](https://cli.github.com), en PowerShell:

```powershell
Get-Content -Raw $HOME\.minisign\minisign2.key | gh secret set MINISIGN_SECRET_KEY --repo skulls562/colmena
gh secret set MINISIGN_PASSWORD --repo skulls562/colmena
```

La segunda orden te pregunta: escribe ahí la contraseña del paso 2 y pulsa Intro.

**O desde la web:** en el repositorio, *Settings → Secrets and variables → Actions → New repository secret*. Crea dos, con estos nombres
exactos:

| Name | Secret |
|---|---|
| `MINISIGN_SECRET_KEY` | Todo el texto de `minisign2.key` (ábrelo con el Bloc de notas; son dos líneas) |
| `MINISIGN_PASSWORD` | La contraseña |

GitHub no vuelve a enseñarlos. Es lo esperado.

## 6. Comprueba la siguiente versión

Publica como siempre ([CONTRIBUTING.md](../CONTRIBUTING.md#publicar-una-versión-para-quien-mantiene-el-proyecto)). Antes de pulsar
*Publish release*, mira que en el borrador esté **`SHA256SUMS.minisig2`**. Sin los secretos, o si la pública y la secreta no son pareja o la contraseña no es esa, la publicación falla y no se crea el borrador.

Para comprobarla a mano, descarga `SHA256SUMS` y `SHA256SUMS.minisig2` en la misma carpeta y, desde ella:

```powershell
minisign -V -p C:\ruta\a\Colmena\internal\update\colmena.pub -m SHA256SUMS
```

Tiene que decir `Trusted comment: colmena X.Y.Z`, con el número de esa versión.

**La primera versión con tu clave hay que instalarla a mano**: las anteriores no saben actualizarse. Desde ella, vale `colmena update`.

**No borres versiones publicadas:** al actualizar desde el panel en Linux, Colmena descarga también la que está instalada, para poder volver a ella. Si
falta, no actualiza.

## De qué protege y de qué no

- **Sí:** de que alguien cambie los archivos de una versión ya publicada, publique otros con su nombre o vuelva a publicar una versión
  vieja con un número nuevo. Sin tu clave, `colmena update` no los instala.
- **No:** de quien pueda cambiar el repositorio. Con la clave en los secretos, un cambio en los flujos de *Actions* puede usarla. Activa la
  verificación en dos pasos en GitHub y no des permiso de escritura a la ligera.

**Más seguro: firmar en tu PC.** El flujo exige los secretos, pero puedes sustituir la firma del borrador por la tuya.
Descarga su `SHA256SUMS`, comprueba de dónde salió, fírmalo con **el número exacto de la versión** y sube el `.minisig2`:

```powershell
gh release download v1.0.0 --repo skulls562/colmena --pattern SHA256SUMS
gh attestation verify SHA256SUMS --repo skulls562/colmena
minisign -S -t "colmena 1.0.0" -m SHA256SUMS
gh release upload v1.0.0 SHA256SUMS.minisig2 --repo skulls562/colmena --clobber
```

## Si la pierdes o te la roban

Crea otra pareja (paso 2; `minisign -G -f` sustituye la que haya), repite los pasos 3 a 5 y publica una versión. Los Colmena instalados
solo conocen la clave vieja, así que **esa versión habrá que instalarla a mano**: dilo en las notas.

Si te la robaron, borra antes los dos secretos en GitHub, revisa que no haya versiones que no publicaste tú y avisa en un
[aviso de seguridad](https://github.com/skulls562/colmena/security/advisories).
