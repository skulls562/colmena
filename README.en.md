<div align="center">

<picture><source media="(prefers-color-scheme: dark)" srcset="assets/brand/colmena-horizontal-claro.svg"><img src="assets/brand/colmena-horizontal.svg" alt="Colmena" height="88"></picture>

**Your Minecraft Java server on your own machine, from the browser. Free and open source.**

[![CI](https://github.com/skulls562/colmena/actions/workflows/ci.yml/badge.svg)](https://github.com/skulls562/colmena/actions/workflows/ci.yml)
[![MIT license](https://img.shields.io/badge/license-MIT-blue)](LICENSE)
![Platforms](https://img.shields.io/badge/platforms-Windows%20%7C%20Linux-555)
![Go 1.27](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![Svelte 5](https://img.shields.io/badge/Svelte-5-FF3E00?logo=svelte&logoColor=white)

[Español](README.md) · **English**

[Features](#features) · [Install](#install) · [Invite friends](#invite-your-friends) · [Documents](#documents) · [Contributing](#contributing)

<img src="docs/img/inicio.png" alt="Colmena home screen with the Christmas scene and several Minecraft servers" width="900">

</div>

> [!NOTE]
> **Get Colmena 1.0** from [Releases](https://github.com/skulls562/colmena/releases/latest). It has been tried by hand on Windows
> and on a home Ubuntu box, with one real player on the local network, but **not over the internet or on a VPS**. Back up any
> world you care about.

## Screenshots

| | |
|---|---|
| **Server list**<br><img src="docs/img/lista.png" alt="Colmena server list" width="440"> | **One server, overview**<br><img src="docs/img/resumen.png" alt="Overview of one server in Colmena" width="440"> |
| **Live console**<br><img src="docs/img/consola.png" alt="Live console of a server" width="440"> | **Players**<br><img src="docs/img/jugadores.png" alt="Players tab of a server" width="440"> |
| **Plugins and mods**<br><img src="docs/img/contenido.png" alt="Plugin and mod store of a server" width="440"> | **Today**<br><img src="docs/img/hoy.png" alt="The Today screen" width="440"> |

<p><img src="docs/img/movil-inicio.png" alt="Home on a phone" width="220"> <img src="docs/img/movil-resumen.png" alt="A server on a phone" width="220"> <img src="docs/img/movil-hoy.png" alt="Today on a phone" width="220"></p>

## Features

| | |
|---|---|
| **Servers** | Vanilla, Paper and friends, Fabric, Forge and NeoForge. Create one by answering a few questions; as many as you like |
| **Content** | Plugins, mods and modpacks from Modrinth, Hangar and CurseForge (with your key). Modpacks install server-side mods only |
| **Panel** | Live console, players and gatekeeper, files with a trash, CPU, memory, disk and player gauges |
| **Your data** | Verified, restorable backups, scheduled tasks, updates you can roll back, world management |
| **On several computers** (experimental) | The same server on your PC and your laptop through your own Google Drive, encrypted; it runs on one at a time |
| **Play away from home** | Built-in Playit, Tailscale/ZeroTier, open port or your own relay (build from source) |
| **Hands off** | Wake on connection, alerts when something goes down, installable mobile app (PWA) |
| **Windows app** | Own window and tray icon; you choose which folder or drive your servers live in |
| **Help** | Plain-language error diagnosis, with buttons to fix them |
| **Languages** | Spanish; English is in progress (the interface has it, some texts are still missing) |

Also:

- **Sleep, Wake and Restart:** buttons per server; sleeping saves the world and stops the server, waking starts it again.
- **Quick rules:** difficulty, PvP, keep inventory on death, time and weather, and a message to everyone, with its daily backup.
- **Decorate the server:** message of the day (MOTD) with colours and styles, and an icon for the server list.
- **Your own cover:** each server can have its own cover image, from *Decorate server*.
- **Christmas theme:** the home cover dresses up for Christmas; set it on, off, or automatic by date.

**Really free:** no cloud accounts, subscriptions, locked features or telemetry. No Docker.

<sub>Screenshots from mock mode (Spanish interface): names, players and addresses are made up.</sub>

## Install

Download from the [latest release](https://github.com/skulls562/colmena/releases/latest):

| Your machine | File | How |
|---|---|---|
| Windows 10/11 (64-bit) | `colmena-<version>-windows-amd64-setup.exe` | Run it and follow the wizard |
| Windows, no install | `colmena-<version>-windows-amd64-portable.zip` | Unzip inside your user folder and open `Abrir-Colmena.cmd` |
| Ubuntu or Debian | `colmena_<version>_amd64.deb` (or `arm64`) | `sudo apt install ./colmena_<version>_amd64.deb` |
| Other Linux | `colmena-linux-amd64` (or `arm64`) | `chmod +x colmena-linux-amd64 && ./colmena-linux-amd64 serve` (no automatic service) |

**macOS** is in beta from 1.3: it passes the automated tests but has not been tried on a real Mac and is not signed by Apple ([how to install](docs/INSTALACION.md)).

**First run:** open <http://127.0.0.1:8420> and create your account with a username and a password. Do it right away:
no code is asked, and until then whoever reaches the page first owns the panel. To look for a new version use "Check for
updates" at the bottom of the menu. LAN, HTTPS, verifying downloads and updating:
[docs/INSTALACION.md](docs/INSTALACION.md) (Spanish).

## Invite your friends

Out of the box, everything is visible only on your machine. Pick one route, all free; *Red y túnel* (network and tunnel) has
the guide and *Invite* gives you the address to copy. **None has been tested over the internet yet.**

| Route | When | Watch out |
|---|---|---|
| Local network | Everyone plays at your place | Nothing to set up outside |
| [Playit.gg](https://playit.gg), with the *Connect with Playit* button | You cannot touch the router | Bypasses the gatekeeper; not yet tried with a real account |
| Tailscale or ZeroTier | Small trusted group | Everyone installs the program |
| Open port `25565` + gatekeeper | You have a public IP | Your friends learn your home IP |

<details>
<summary><b>Playit, gatekeeper and own relay</b></summary>

- **Playit:** the button is for the machine owner (the first account) only. Colmena downloads the official agent (pinned version, checksum verified),
  keeps it running, gives you the link to approve it in **your** account and picks up the address. You create the tunnel on
  playit.gg. Since Colmena cannot see the real address of who connects, use `online-mode=true` and the whitelist.
- **Gatekeeper:** only people you approve get in, by name and address.
- **Own relay** (`colmena-relay`): advanced and optional, only if you already have a server with a public IP; you build it from
  source and it has never been tested on a VPS. Colmena does not provide one.

Full guide: [docs/RELAY.md](docs/RELAY.md) (Spanish).

</details>

## More details

<details>
<summary><b>What has been tested and what has not</b></summary>

| Area | Status |
|---|---|
| Instances, console, files, backups, tasks, accounts with roles and 2FA | Works |
| Paper and a CurseForge Forge modpack | Tried on Ubuntu with a real player on the local network |
| Gatekeeper | Tried on Ubuntu from another machine |
| Worlds, warned restart, updates, recipes, TPS | Tried locally and by hand |
| Device alerts | Tried on desktop Edge; **not tried on iPhone, Android or Firefox** |
| Windows installer | **Not tested** |
| Wake on connection, original textures | **Not tried with a real Minecraft** |
| Playit, Tailscale, open port, relay | **Not tested over the internet** |
| Confined games on Linux (Landlock) | **Not tried with a real Paper or Forge** |
| Bedrock, live map, Discord notices, server export | Coming later |

Executables are **not signed**: Windows SmartScreen may warn.

</details>

<details>
<summary><b>Security</b></summary>

- Listens on `127.0.0.1` only; each account owns its servers, hidden in the panel even from the machine owner, and shares them with whom it chooses; 2FA, audit log and rate limits.
- Downloads are checksum-verified and no shell is used.
- RAM and CPU limited with Job Objects (Windows) and cgroups v2 (Linux). On Linux each game is confined to its folder with
  Landlock; **on Windows it is not**.
- A plugin is code: anyone who creates servers or can change their files must be fully trusted.

What it protects and what it does **not**: [docs/SEGURIDAD.md](docs/SEGURIDAD.md) (Spanish). To report a flaw:
[SECURITY.md](SECURITY.md).

</details>

<details>
<summary><b>Your CurseForge key</b></summary>

CurseForge requires a personal key; Colmena ships none. It is free: sign in at <https://console.curseforge.com/>, copy your key
under **API keys** and paste it in **Administration → Content**. It is stored encrypted on your machine. Follow the
[CurseForge terms](https://www.curseforge.com/terms); if an author does not allow third-party downloads, Colmena tells you which
page to open. Modrinth and Hangar need no key.

</details>

## Documents

The documentation is in Spanish for now.

| Document | Contents |
|---|---|
| [Installation](docs/INSTALACION.md) · [iPhone and alerts](docs/INSTALAR-IPHONE.md) | First run, network, HTTPS, updating, mobile app |
| [Relay and tunnels](docs/RELAY.md) · [Shared bot](docs/BOT-COMPARTIDO.md) | Opening your server, and one Discord bot for several Colmenas |
| [Security](docs/SEGURIDAD.md) · [Legal](docs/LEGAL.md) | Threat model and limits |
| [Architecture](docs/ARQUITECTURA.md) · [API](docs/API.md) · [Templates](docs/PLANTILLAS.md) | Internals |
| [Design](docs/DISENO.md) · [Minecraft UI](docs/MINECRAFT-UI.md) · [Signing](docs/FIRMA.md) | Interface and releases |
| [Changelog](CHANGELOG.md) | What each version brings |

## Contributing

Anything helps, from a typo to a new game template. Read [CONTRIBUTING.md](CONTRIBUTING.md) and the
[code of conduct](CODE_OF_CONDUCT.md). To work on the interface without a backend: `npm run dev:mock` in `web/`.

## License and credits

[MIT](LICENSE). Dependencies in [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md). The home cover and block textures are based on
[Pixel-Perfection](web/static/arte/CREDITOS.md) by XSSheep (CC BY-SA 4.0). Colmena is an original project: it contains no code,
text, logos or design from other server managers.

**Colmena is not affiliated with Mojang or Microsoft, and is not an official Minecraft product.** Minecraft is a trademark of
Mojang Synergies AB. Colmena **never redistributes Mojang files**: they are downloaded from the official source on your machine,
and **you accept the [Minecraft EULA](https://aka.ms/MinecraftEULA)**. Plugins, mods and modpacks belong to their authors, under
their own licenses; other trademarks and services mentioned belong to their owners. Details in
[docs/LEGAL.md](docs/LEGAL.md).
