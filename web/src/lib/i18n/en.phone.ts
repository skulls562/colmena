// “Use it on your phone” guide. Merged into en.ts.
const phone: Record<string, string> = {
	'phone.open': 'Use it on your phone',
	'phone.lead': 'See and manage your Colmena from your phone. On the same Wi-Fi a browser is enough: nothing to install.',
	'phone.ready': 'You are already coming in through a secure address. Scan the code with your phone and add it to the home screen.',
	'phone.readyTs': 'This is a Tailscale address: the phone needs Tailscale turned on, with the same account.',

	'phone.open.title': '1. Open Colmena to your home network',
	'phone.open.done': 'Done: you are already coming in over the network, so Colmena is open. Go to step 2.',
	'phone.open.why': 'At first Colmena only answers on this computer. Do this only on a Wi-Fi you trust (your home, not a university or a café): without encryption, anyone on that network could see your password.',
	'phone.open.installed': 'If you installed it for all users (Windows)',
	'phone.open.installed1': 'Close Colmena: right-click its icon next to the clock, “Quit” and “Yes” (worlds are saved).',
	'phone.open.installed2': 'Run the installer again and tick “Permitir acceso desde la red local” (allow access from the local network; the installer is in Spanish). That adds the Windows Firewall permission.',
	'phone.open.other': 'Portable, installed just for you, or Linux',
	'phone.open.portable': 'Portable: close Colmena, open Abrir-Colmena.cmd with Notepad and add this at the end of the line:',
	'phone.open.user': 'Just for you: close Colmena, press Windows + R and paste:',
	'phone.open.prompt': 'If Windows asks whether to allow access for colmena, allow it for private networks only.',
	'phone.open.linux': 'Linux with the service: put COLMENA_LISTEN=0.0.0.0:{port} in /etc/default/colmena, restart it and open that port to your network in the firewall.',

	'phone.scan.title': '2. Open this address on your phone',
	'phone.scan.same': 'The phone has to be on the same Wi-Fi as this computer (not on mobile data).',
	'phone.scan.ip': 'This computer’s IP on your network',
	'phone.scan.found': 'Taken from this machine. If it does not open, compare it on Windows: Settings, “Network & internet”, your Wi-Fi, “IPv4 address”.',
	'phone.scan.howto': 'We cannot tell from here. On Windows: Settings, “Network & internet”, your Wi-Fi, “IPv4 address”. It usually starts with 192.168.',
	'phone.scan.bad': 'Type only your network IP, like 192.168.1.20.',
	'phone.scan.qr': 'Point the phone camera at the code, or type the address in the browser.',
	'phone.scan.qrLabel': 'QR code for {url}',
	'phone.scan.login': '3. Sign in with the same username and password as on this computer.',

	'phone.blocked.title': 'It does not load on the phone',
	'phone.blocked.wifi': 'Same network: not the guest Wi-Fi. Some routers do not let devices see each other.',
	'phone.blocked.private': 'On Windows the network must be set to “Private”: Settings, “Network & internet”, your Wi-Fi, “Network profile type”. The panel permission does not apply on “Public” networks.',
	'phone.blocked.games': 'The “Let my network join” button, the one for players, opens the game ports, not the panel port.',
	'phone.blocked.cancel': 'If you ever pressed “Cancel” on the Windows prompt, a block was left behind: remove it in “Allow an app through Windows Firewall”.',
	'phone.blocked.other': 'An antivirus with its own firewall, or a VPN (on the computer or the phone), can also block it.',
	'phone.blocked.ip': 'The IP can change when the router restarts. If it stopped opening, check it again.',

	'phone.cert.title': 'The phone says it is not secure',
	'phone.cert.http': 'Over Wi-Fi with no extra setup the address starts with http:// and the browser shows “Not secure” next to it. That is true: it is not encrypted. There is no certificate to accept.',
	'phone.cert.https': 'Your Colmena encrypts with a certificate it created itself, and the phone does not know it. That is why it warns the first time.',
	'phone.cert.check': 'Before accepting: on this computer open {url}, look at the certificate details and check that the SHA-256 fingerprint is the same one your phone shows. If it differs, stop.',
	'phone.cert.ios': 'iPhone (Safari): “Show Details”, then “visit this website”.',
	'phone.cert.android': 'Android (Chrome): “Advanced”, then “Proceed” to the address.',

	'phone.home.title': 'Put it on your home screen',
	'phone.home.wifi': 'Over Wi-Fi you can save it in the browser bookmarks. Installing it as an app (and getting notifications) needs a trusted https address: see “Away from home”.',
	'phone.ios': 'iPhone: open the address in Safari, Share and “Add to Home Screen”.',
	'phone.android': 'Android: open the address in Chrome, menu ⋮ and “Install app”.',
	'phone.home.push': 'Turn notifications on afterwards in Account, “Notifications on this device”.',

	'phone.out.title': 'Away from home',
	'phone.out.no': 'The Wi-Fi address does not work away from home or on mobile data. Do not forward the panel port on your router.',
	'phone.out.ts': 'With Tailscale (free) you get a private https address, only for your own devices, without opening ports. It also lets you install it as an app.',
	'phone.found': 'This computer is already on Tailscale ({ip}).',
	'phone.s1': 'Install Tailscale on this computer and on the phone, and sign in on both with the same account.',
	'phone.s2': 'On this computer open PowerShell and run this. It gives you an https://…ts.net address (if it asks you to enable HTTPS, follow its link):',
	'phone.s3': 'Close Colmena (icon next to the clock, “Quit”, “Yes”) and open it like this, with your address:',
	'phone.s3other': 'The path above is for “all users”. Just for you: "$env:LOCALAPPDATA\\Programs\\Colmena\\colmena.exe". Portable: .\\colmena.exe with --data .\\datos, from its folder. Linux: add both options to COLMENA_ARGS.',
	'phone.s4': 'Leave that window open: Colmena lives there (Ctrl+C stops it and saves the worlds). Colmena does not remember these options: repeat this after restarting the computer.',
	'phone.out.play': 'This is only for managing the panel. For friends to play from outside, see “Network and tunnel” in each server.',
	'phone.get': 'Download Tailscale'
};

export default phone;
