<p align="center"><picture><source media="(prefers-color-scheme: dark)" srcset="assets/brand/colmena-horizontal-claro.svg"><img src="assets/brand/colmena-horizontal.svg" alt="Colmena" height="72"></picture></p>

# Colmena

A **100% free, open-source** (MIT) game server manager. One program for Windows and Linux (macOS, experimental): create
servers, watch their live console, manage their files, make and schedule backups, all from a web interface. Its first game is
**Minecraft Java**. The documentation is written in Spanish for now; this page is the English summary.

> **Status: beta (v0.1.0-beta.2).** Usable for your own Minecraft Java servers, but still a beta: keep backups. It has been tried
> by hand on Windows and on a home Ubuntu box, with one real player on the home network, but **not over the internet or on a
> VPS**. See the table below.

![Instances library](docs/img/biblioteca.png)

## Really free

- **No accounts, no subscriptions, no locked features, no telemetry.** No main path asks you to pay for a VPS, a domain or a service.
- **AI is optional and off by default.** If you want an assistant you connect your own key (OpenAI-compatible, or Anthropic) or a
  local Ollama; without it everything else works the same and Colmena makes no call to any AI service.
- **CurseForge only with your own key**, which is free. Colmena ships none (see [below](#getting-your-curseforge-key)). Modrinth and
  Hangar need nothing.

## What works and what does not (beta)

| Area | Status |
|---|---|
| Instances, live console, files with a trash | Works |
| Backups (create, verify, restore) and scheduled tasks | Works |
| Accounts with roles, two-step verification (TOTP), audit log | Works |
| **Minecraft Java**: Vanilla, Paper and friends, Fabric, Forge, NeoForge; plugins, mods and modpacks (Modrinth, Hangar, CurseForge with your key) | Works; Paper and a CurseForge Forge modpack tried on Ubuntu with a real player on the home network |
| Error doctor, players and server actions, gate (approve who gets in) | Works; gate tried on Ubuntu from another machine |
| AI assistant (optional, off by default) | Works; tried with a local Ollama, not long-term |
| Opening your server to friends over the internet (public IP + gate, Playit.gg, Tailscale/ZeroTier) | **Not tested over the internet** |
| Own relay (`colmena-relay`, advanced and optional) | Written and unit-tested; **not tested on a VPS** |
| Bedrock, live map, Discord notices, export a server | **Coming later** |
| Windows and Linux | Build and pass the tests |
| macOS | **Experimental and never run** on a real Mac; no RAM/CPU limits, no installer |

Executables and the installer are **not signed**: Windows SmartScreen may warn.

## Install

```sh
# Linux (systemd): installs, verifies the SHA-256 checksum and starts the service
curl -fsSL https://github.com/skulls562/colmena/releases/latest/download/install.sh | sudo sh
```

- **Windows:** download `colmena-<version>-windows-amd64-setup.exe` from the Releases page and run it (no administrator rights
  needed), or use the portable zip and double-click `Abrir-Colmena.cmd`. Colmena opens in its own window; when you close it, your
  servers keep running. You can choose which folder or drive they live in.
- **Then:** on Linux, open <http://127.0.0.1:8420> and create your administrator account with the setup code Colmena prints in its console
  and saves to `codigo-inicial.txt` (or run `colmena init`).

There is no published release yet: until then, build from source (`scripts/build.sh` or `scripts/build.ps1`; needs Go 1.27 and
Node 24). By default Colmena listens on `127.0.0.1` only. `colmena update` installs the latest published version after
checking its signature. See [docs/INSTALACION.md](docs/INSTALACION.md) (Spanish) for the LAN and
reverse-proxy setup, and [docs/SEGURIDAD.md](docs/SEGURIDAD.md) for what process isolation does and does not do: on Windows it
limits resources but the game runs as your own user; on Linux the game runs as an unprivileged system user under a hardened
systemd unit, with no containers, and all instances share that user.

## Letting your friends in, for free

1. **Public IP with port forwarding + the gate.** If your home has a public IP, forward the server port (TCP `25565`) to the
   machine running Colmena and turn on the **gate**: only people you approve get in. Your friends learn your home IP.
2. **Playit.gg** (external, free, no router changes). **It bypasses the gate**: Colmena cannot see the real address of who arrives.
   Keep `online-mode=true` and Minecraft's whitelist. See [docs/RELAY.md](docs/RELAY.md).
3. **A private network with Tailscale or ZeroTier** (free): you and your friends install the program and join with your machine's
   private address. Good for a small group.
4. **Home only:** the local network address.

**`colmena-relay` is advanced and optional**, only useful if you **already have your own server** with a public address.
Colmena does not offer or require any relay, VPS or domain.

## AI assistant (optional)

**Off by default**; while off it makes no network call to any AI service (a test checks it). An administrator can turn it on in
*Administration → Assistant* with **their own** key (OpenAI-compatible or Anthropic) or a local **Ollama**. What is sent is
redacted (IPs, paths and passwords are hidden) and the model only writes text and proposals: it never runs anything on its own.

## Getting your CurseForge key

CurseForge requires each person to use a personal API key, so Colmena ships none. It is free:

1. Sign in with your account to the **CurseForge for Studios** developer console: <https://console.curseforge.com/>.
2. Go to the **API keys** section and copy your key.
3. In Colmena, open **Administration → Content** and paste it.

The key is **stored encrypted on your computer**, is never included in the program and is never shown again. Respect
[CurseForge's terms](https://www.curseforge.com/terms): its API has usage limits, and some authors do not allow other apps to
download their files ("manual download"); Colmena respects that and tells you which page to open.

| Server overview | Console with actions panel |
|---|---|
| ![Overview](docs/img/resumen.png) | ![Console](docs/img/consola.png) |

| Plugin store | Assistant | Administration |
|---|---|---|
| ![Store](docs/img/tienda.png) | ![Assistant](docs/img/asistente.png) | ![Content](docs/img/ajustes.png) |

*Screenshots show the interface with sample data (mock mode): invented names, players and addresses.*

## License and legal limits

MIT, see [LICENSE](LICENSE) and [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md). Colmena is an original project and contains no
code, text, logos or design from any other server manager.

**Colmena is not affiliated with Mojang or Microsoft.** Minecraft is a trademark of Mojang Synergies AB. Colmena **never
redistributes Mojang files**: the server is downloaded from the official source on your machine and **you accept the
[Minecraft EULA](https://aka.ms/MinecraftEULA)** before installing. Plugins, mods and modpacks belong to their authors and each
has its own license. Paper, Fabric, Forge, NeoForge, Modrinth, Hangar and CurseForge are third-party projects and services with
their own terms; their trademarks belong to their owners. See [docs/LEGAL.md](docs/LEGAL.md).
