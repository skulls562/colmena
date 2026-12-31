// Traducciones al inglés del doctor de Minecraft que Go genera en español:
// - `internal/mc/doctor/rules.go` (Title, Detail, Hint por Incident.Rule + Incident.Params)
// - `internal/mc/doctor/fixes.go` y `internal/mc/preflight/preflight.go` (Fix.Title y Fix.Detail por Fix.Code + Fix.Params)
// - `internal/mc/players/prepare.go` (avisos fijos de Fix.Warning)

export type DiagnosticTextFn = string | ((p: Record<string, string>) => string | undefined);

export interface DoctorRuleText {
	title: DiagnosticTextFn;
	detail: DiagnosticTextFn;
	hint?: DiagnosticTextFn;
}

export interface DoctorFixText {
	title: DiagnosticTextFn;
	detail?: DiagnosticTextFn;
}

export const DOCTOR_RULES_EN: Record<string, DoctorRuleText> = {
	eula: {
		title: 'Minecraft EULA not accepted',
		detail: 'The server will not start until Mojang’s terms of use are accepted (eula.txt says eula=false).',
		hint: 'Read the EULA at https://aka.ms/MinecraftEULA and, if you agree, accept it with the “Fix it” button.'
	},
	java_version: {
		title: (p) =>
			p.need && p.have
				? `Java is too old: Java ${p.need} is required and Java ${p.have} is installed`
				: p.have
					? `Wrong Java version (Java ${p.have})`
					: 'Wrong Java version',
		detail: (p) =>
			p.class
				? `What is being loaded (${p.class}) requires a newer Java version than the one the server is using.`
				: p.have
					? `Paper does not accept the Java version the server started with (Java ${p.have}).`
					: 'The server requires a newer Java version than the one it started with.',
		hint: 'If this is the server itself, reinstall it: Colmena picks the Java version each release needs. If it is a plugin or mod, find a version compatible with your Java or remove it.'
	},
	jvm_memory: {
		title: 'Java could not reserve memory',
		detail: 'The game is asking for more memory than this machine can give it, so Java exited before starting.',
		hint: 'Lower the game memory (Settings) to less than half of this machine’s RAM and start it again.'
	},
	oom: {
		title: 'The server ran out of memory',
		detail: (p) => (p.what ? `Java ran out of RAM (${p.what}): the server will lag or crash.` : 'Java ran out of RAM: the server will lag or crash.'),
		hint: 'Increase the game memory (Settings) while this machine still has free RAM, or lower the view distance.'
	},
	port: {
		title: 'The game port is in use',
		detail: 'Another program or server is already using this server’s port, so it cannot open.',
		hint: 'Close the other program or change the game port (Settings). If you change it, let players know.'
	},
	disk: {
		title: 'The disk is full',
		detail: 'There is no space left to save the world, and recent progress may be lost.',
		hint: 'Free up disk space: delete old backups or unused files.'
	},
	dependency: {
		title: (p) => (p.dep ? `Missing dependency: ${p.dep}` : undefined),
		detail: (p) => {
			if (!p.dep) return undefined;
			const mod = !p.mod || p.mod === 'Un plugin' ? 'A plugin' : p.mod;
			return `${mod} requires ${p.dep}, which is not installed.`;
		},
		hint: 'Install what is missing (or a compatible version) from Plugins and mods, or remove what requires it.'
	},
	mixin: {
		title: (p) => (p.mod ? `A mod failed due to incompatibility (Mixin): ${p.mod}` : 'A mod failed due to incompatibility (Mixin)'),
		detail: 'A mod tried to modify a part of the game that did not match what it expected. This usually happens when mixing mods from different versions or two mods changing the same thing.',
		hint: 'Update the mod named in the error or remove it; if none is named, remove the last one you added.'
	},
	client_mod: {
		title: (p) => `There is a client-only mod${p.who ?? ''}`,
		detail: 'A mod is trying to use parts of the game that only exist on a player’s computer (net/minecraft/client). It cannot load on a server.',
		hint: 'Remove it: it is usually a map, graphics or UI mod. Under Plugins and mods → Audit you can see client-only mods and remove them.'
	},
	plugin_api: {
		title: 'A plugin is for a different Minecraft version',
		detail: (p) => (p.api ? `A plugin requires Minecraft ${p.api}, which does not match this server.` : undefined),
		hint: 'Find a version of the plugin made for your Minecraft version or remove it from the plugins folder.'
	},
	plugin_load: {
		title: (p) => (p.file ? `Could not load ${p.file}` : 'A plugin failed to load'),
		detail: 'A plugin failed to start: it may be missing a dependency, built for another Minecraft version, or corrupted.',
		hint: 'Check the following lines in the console to see the reason, or remove it from the plugins folder.'
	},
	plugin: {
		title: (p) => (p.plugin ? `Plugin ${p.plugin} failed` : 'A plugin failed'),
		detail: (p) => (p.plugin ? `The plugin ${p.plugin} threw an error while running.` : 'A plugin threw an error while running.'),
		hint: 'Find a version compatible with your server or remove it from the plugins folder.'
	},
	world_newer: {
		title: 'The world is from a newer version of the game',
		detail: 'The world was saved with a newer version of Minecraft than this server, and downgrading it can corrupt it.',
		hint: 'Use a version equal to or newer than the world’s, or restore a backup taken before updating.'
	},
	watchdog: {
		title: 'The server froze',
		detail: 'A tick took so long that the server watchdog considered it hung. Common causes are huge farms, a plugin, or low memory.',
		hint: 'Restart it to unstick it; if it happens again, check the crash report or lower the view distance.'
	},
	crash: {
		title: 'The server stopped with an error',
		detail: 'Minecraft stopped due to an error and saved a report in the crash-reports folder.',
		hint: 'Open the latest report under crash-reports in Files: the failing plugin or mod usually appears near the top.'
	},
	lag: {
		title: 'The server is falling behind',
		detail: 'It is running slower than normal (lag): too many players, farms, or new chunks loading.',
		hint: 'Lower the view distance and restart when convenient; if it keeps happening, check which plugin or mod uses the most resources.'
	},
	exception: {
		title: 'An exception with no known explanation',
		detail: (p) => (p.class ? `A server thread exited with the exception ${p.class}.` : undefined),
		hint: 'If it happens again, look up that exception in the example line to see which plugin or mod causes it.'
	},
	error: {
		title: 'Server error',
		detail: 'The server logged an error that Colmena cannot explain.',
		hint: 'If it happens again or something is broken, copy the example line to search for it or ask for help.'
	},
	crashed: {
		title: 'The server crashed',
		detail: (p) => {
			if (!p.reason) return 'It shut down unexpectedly without anyone stopping it.';
			const reason = p.reason === 'sin motivo conocido' ? 'no known reason' : p.reason;
			return `It shut down unexpectedly. Colmena recorded: ${reason}.`;
		},
		hint: 'Check the other alerts in this list to see why, then start it again. With auto-restart enabled, Colmena retries on its own.'
	},
	autorestart: {
		title: 'Restarted automatically',
		detail: (p) => (p.attempt && p.max ? `The server had crashed and Colmena started it again (attempt ${p.attempt} of ${p.max}).` : undefined),
		hint: 'Check why it is crashing: if it keeps crashing, Colmena will stop retrying.'
	},
	gave_up: {
		title: 'Could not bring it back up automatically',
		detail: (p) =>
			p.max && p.minutes ? `It crashed ${p.max} times in ${p.minutes} minutes and Colmena stopped trying to start it to avoid making things worse.` : undefined,
		hint: 'Check the errors in this list before starting it manually.'
	},
	crash_report: {
		title: 'New crash report',
		detail: (p) => {
			if (!p.file) return undefined;
			const body = p.description ? `${p.file}: ${p.description}.` : `${p.file}.`;
			return `Minecraft saved ${body}${p.exception ? ` ${p.exception}` : ''}`;
		},
		hint: 'Open it in Files (crash-reports folder): the failing plugin or mod usually appears near the top.'
	},
	jvm_crash: {
		title: 'Java crashed unexpectedly',
		detail: (p) => (p.file ? `Java wrote its own crash report (${p.file}): usually a hardware, memory, or native mod issue.` : undefined),
		hint: 'Restart the server; if it happens again, update Java by reinstalling the server or lower the game memory.'
	},
	whitelist_empty: {
		title: 'The allowlist is on and empty',
		detail: 'Nobody can join: the allowlist is enabled and has no players on it.',
		hint: 'Add the players who should be able to join or turn it off (with online-mode=false, anyone could join under someone else’s name).'
	}
};

export const DOCTOR_FIXES_EN: Record<string, DoctorFixText> = {
	lower_view: {
		title: (p) => (p.n ? `Lower the view distance to ${p.n}` : 'Lower the view distance to 8'),
		detail: 'With fewer chunks per player, the server runs lighter. Applies on restart.'
	},
	ram_raise: {
		title: (p) => (p.mb ? `Raise game memory to ${p.mb} MB` : undefined),
		detail: 'Fits on this machine without starving it.'
	},
	ram_lower_jvm: {
		title: (p) => (p.mb ? `Lower game memory to ${p.mb} MB` : undefined),
		detail: 'Java could not reserve that much memory on this machine.'
	},
	ram_lower_room: {
		title: (p) => (p.mb ? `Lower game memory to ${p.mb} MB` : undefined),
		detail: 'That is what fits right now.'
	},
	accept_eula: {
		title: 'Accept the Minecraft EULA',
		detail: 'Only if you have read https://aka.ms/MinecraftEULA and agree.'
	},
	port_suggest: {
		title: (p) => (p.port ? `Use port ${p.port}` : undefined),
		detail: 'This is a suggestion: pick one you know is free.'
	},
	port_free: {
		title: (p) => (p.port ? `Use port ${p.port}` : undefined),
		detail: 'It is free. Your friends will need to use it in the address.'
	},
	reinstall_java: {
		title: 'Reinstall the server',
		detail: 'Colmena picks the Java version this release needs again. The world is not touched.'
	},
	reinstall_missing: {
		title: 'Reinstall the server',
		detail: 'Downloads what is missing, including its Java. The world is not touched.'
	},
	start_again: {
		title: 'Start again'
	},
	restart_unstick: {
		title: 'Restart',
		detail: 'Usually unsticks a frozen server.'
	},
	whitelist_add: {
		title: 'Add someone to the allowlist',
		detail: 'Enter the name of who should be able to join.'
	},
	whitelist_off: {
		title: 'Turn off the allowlist',
		detail: 'Anyone who knows the address will be able to join.'
	},
	online_mode_on: {
		title: 'Verify Minecraft accounts',
		detail: 'Applies on restart. Anyone playing without a purchased account will no longer be able to join.'
	},
	allow_proxies: {
		title: 'Allow connections through the join approval'
	},
	whitelist_property_off: {
		title: 'Turn off the allowlist',
		detail: 'Anyone who knows the address will be able to join.'
	},
	drop_unread_settings: {
		title: 'Remove settings that are no longer read'
	}
};

export const FIX_WARNINGS_EN: Record<string, string> = {
	'El servidor tiene online-mode=false: cualquiera puede entrar con ese nombre, también con el de un operador.':
		'The server has online-mode=false: anyone can join under that name, including an operator’s.',
	'Con online-mode=false se veta el nombre: podría volver con otro.':
		'With online-mode=false only the name is banned: they could come back under another one.',
	'Los jugadores de Bedrock (nombre con punto) necesitan «fwhitelist» de Floodgate, que Colmena todavía no usa: esta orden no los deja entrar. Pendiente.':
		'Bedrock players (names starting with a dot) need Floodgate’s “fwhitelist”, which Colmena does not use yet: this command will not let them join. Pending.'
};
