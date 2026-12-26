// Traducciones al inglés de actualizaciones seguras, staging y rendimiento:
// - `internal/mc/updates/` (títulos, riesgos, notas, marcha atrás, errores de comprobación y cambio)
// - `internal/mc/staging/` (avisos de plugins externos y promoción)
// - `internal/mc/perf/` (estado de spark, aviso de subida, títulos y consejos de informes)
// - Pasos de tarea en vivo (`McTaskLive`)

export type UpkeepTextFn = string | ((p: Record<string, string>) => string | undefined);

export interface UpdateRiskText {
	title: UpkeepTextFn;
	detail: UpkeepTextFn;
}

export const UPDATE_TITLES_EN: Record<string, UpkeepTextFn> = {
	'content.one': (p) => (p.name && p.to ? `Update ${p.name} to ${p.to}` : undefined),
	'content.many': (p) => (p.n ? `Update ${p.n} ${p.n === '1' ? 'plugin or mod' : 'plugins or mods'}` : undefined),
	'server.version': (p) => (p.software && p.mc ? `Switch to ${p.software} ${p.mc}` : undefined),
	'modpack.install': (p) => (p.name ? `Install ${p.name}${p.version ? ` ${p.version}` : ''}` : undefined),
	'staging.promote': (p) => (p.name ? `Apply what was tested in “${p.name}”` : undefined),
	'perf.install_spark': 'Install spark'
};

export const UPDATE_RISKS_EN: Record<string, UpdateRiskText> = {
	players_online: {
		title: 'Players are online',
		detail: (p) =>
			p.n
				? `There ${p.n === '1' ? 'is 1 player' : `are ${p.n} players`} online and the server shuts down during the change. Let them know first.`
				: 'Players are online and the server shuts down during the change. Let them know first.'
	},
	restart: {
		title: 'The server will shut down for a few minutes',
		detail: 'It will stay running when finished, just as before.'
	},
	world_downgrade: {
		title: 'The world is from a newer version',
		detail: (p) =>
			p.have && p.to
				? `It was already used with Minecraft ${p.have} and opening it with ${p.to} would corrupt it. Restore an earlier backup or create another server with a new world.`
				: 'Opening a world with an older Minecraft version would corrupt it.'
	},
	world_upgrade: {
		title: 'The world will convert to the new version',
		detail: (p) =>
			p.have && p.to
				? `Once opened with Minecraft ${p.to} you cannot go back to ${p.have}, except with the backup taken beforehand. Your players will need to use ${p.to}.`
				: 'Once converted to the new version, you cannot go back except with the backup taken beforehand.'
	},
	older_build: {
		title: 'This is an older build than the one installed',
		detail: (p) =>
			p.have && p.to
				? `Moving from ${p.have} to ${p.to}: some plugin or mod may require the one you currently have.`
				: 'Some plugin or mod may require your current build.'
	},
	modpack_drift: {
		title: 'This server comes from a modpack',
		detail: (p) =>
			p.pack
				? `Changing the version manually separates it from “${p.pack}”: its mods and configuration are for the previous version. Normally you should install the new version of the modpack.`
				: 'Changing the version manually separates it from its modpack.'
	},
	content_unknown: {
		title: 'Not sure if everything still works',
		detail: 'They were copied manually or came inside a modpack, so Colmena cannot look up a new version for them.'
	},
	content_without_version: {
		title: (p) => (p.n ? `${p.n} ${p.n === '1' ? 'plugin or mod has' : 'plugins or mods have'} no new version` : 'Some plugins or mods have no new version'),
		detail: (p) => {
			if (!p.mc) return undefined;
			if (p.kind === 'mod') {
				return `They have no version for Minecraft ${p.mc} and will stay as they are. With mods, the server usually will not start: you can wait or remove them.`;
			}
			return `They do not claim to work with Minecraft ${p.mc}. They will stay as they are: they may load, or they may throw errors.`;
		}
	},
	content_removed: {
		title: 'Incompatible items will be removed',
		detail: 'Their configuration is kept. Anything they placed in the world, such as mod blocks or items, may disappear.'
	},
	mods_replaced: {
		title: 'Current mods will be replaced by the modpack’s',
		detail: 'All current mods will be removed, including ones you added yourself; the modpack installs its own. If you need any of them, install them again afterwards. Anything they placed in the world may disappear.'
	},
	config_replaced: {
		title: 'The modpack’s configuration takes precedence',
		detail: 'Configuration files included in the modpack will replace yours with the same name.'
	},
	client_left_out: {
		title: 'Client-only mods will not be installed',
		detail: 'On a server they do nothing or prevent it from starting. More may show up while downloading the rest; the final list is saved under Plugins and mods → Audit.'
	},
	never_started: {
		title: 'The staging copy has never been started',
		detail: 'There is no way to know if your changes work. Start it and join before applying them.'
	},
	world_replaced: {
		title: 'Progress played since the copy will be lost',
		detail: (p) =>
			p.at
				? `This server’s world will be replaced by the staging copy made on ${p.at} UTC. Anything built since then will only remain in the pre-update backup.`
				: 'This server’s world will be replaced by the staging copy’s world.'
	},
	changed_here_too: {
		title: 'Also changed here after the copy',
		detail: 'The version from the staging copy will be kept.'
	},
	kept_here: {
		title: 'Removed in the copy, but updated here',
		detail: 'They will be kept: if you no longer want them, remove them manually.'
	},
	recipe_conflicts: {
		title: 'Some plugins do the same job',
		detail: 'Keeping two plugins that overlap usually causes conflicts.'
	},
	recipe_skipped: {
		title: 'Some items cannot be installed',
		detail: 'Review the skipped items above before applying the recipe.'
	}
};

export const UPDATE_NOTES_EN: Record<string, UpkeepTextFn> = {
	'note.skipped': (p) => (p.name && p.reason ? `“${p.name}” stays as it is: ${p.reason}` : undefined),
	'note.already_on': (p) => (p.software && p.version ? `The server is already on ${p.software} ${p.version}.` : undefined),
	'note.java_change': (p) => (p.from && p.to ? `Switches from Java ${p.from} to Java ${p.to}; Colmena downloads it if missing.` : undefined),
	'note.scripts_skipped': 'Includes programs or scripts: they will not be installed.',
	'note.manual_download': (p) => (p.name ? `“${p.name}” must be downloaded manually: its author does not allow automated downloads.` : undefined),
	'note.staging_settings': 'Settings changed in the staging copy (server.properties and plugin configs) are not carried over.'
};

export const UPDATE_REVERT_EN: Record<string, UpkeepTextFn> = {
	'revert.running': 'Still in progress.',
	'revert.already': 'Already reverted.',
	'revert.unchanged': 'Nothing was changed.',
	'revert.not_newest': 'There are newer changes: revert those first, or restore the backup from Backups.',
	'revert.no_backup': 'The earlier backup is no longer available.',
	'revert.ready': (p) =>
		p.at
			? `The server rolls back to how it was on ${p.at} UTC, including the world: anything played since then will be lost. A backup of the current state is saved first.`
			: undefined
};

export const UPDATE_CHECK_ERRORS_EN: Record<string, UpkeepTextFn> = {
	'check.canceled': 'The check was canceled',
	'check.timeout': (p) => (p.minutes ? `Did not finish starting within ${p.minutes} minutes` : 'Did not finish starting in time'),
	'check.exited': (p) => (p.last ? `Exited before finishing startup: ${p.last}` : 'Exited before finishing startup'),
	'check.crashed_after_start': 'Started, then shut down right away'
};

export const UPDATE_ERRORS_EN: Record<string, string> = {
	'update.canceled': 'Canceled',
	'update.interrupted': 'Colmena closed before finishing',
	'update.copy_failed': 'Nothing was changed because the pre-update backup failed',
	'update.apply_failed': 'Nothing was changed',
	'update.check_failed': 'The server did not start cleanly after the change',
	'update.auto_reverted': 'The change failed and was automatically reverted to the earlier backup',
	'update.revert_failed': 'The change failed and could not revert to the earlier backup',
	'update.revert_check_failed': 'Reverted to the earlier backup, but the server is not starting cleanly'
};

export const STAGING_WARNINGS_EN: Record<string, UpkeepTextFn> = {
	'outsider.discord': (p) => (p.name ? `“${p.name}” posts to your Discord using the same bot.` : undefined),
	'outsider.votifier': (p) => (p.name ? `“${p.name}” listens for votes on its own port.` : undefined),
	'outsider.geyser': (p) => (p.name ? `“${p.name}” opens the Bedrock port, which the original already uses.` : undefined),
	'outsider.webmap': (p) => (p.name ? `“${p.name}” opens its web map on the same port.` : undefined),
	'outsider.plan': (p) => (p.name ? `“${p.name}” opens its web panel and may share a database.` : undefined),
	'outsider.voice': (p) => (p.name ? `“${p.name}” opens its own voice port.` : undefined),
	'outsider.luckperms': (p) => (p.name ? `“${p.name}” modifies the live database if it uses MySQL or another external database.` : undefined),
	'outsider.coreprotect': (p) => (p.name ? `“${p.name}” writes to the live database if it uses MySQL.` : undefined)
};

export const PERF_NOTES_EN: Record<string, UpkeepTextFn> = {
	'spark.vanilla': 'The official server does not support plugins or mods: Colmena measures what it can from outside.',
	'spark.bundled': (p) => (p.software ? `${p.software} already includes it: nothing to install.` : 'Already bundled: nothing to install.'),
	'spark.installed': 'Installed.',
	'spark.plugins_manual': (p) =>
		p.software && p.mc ? `For ${p.software} ${p.mc}, spark is not on Modrinth: download it from spark.lucko.me and upload it under Plugins.` : undefined,
	'spark.missing': 'Installs from Modrinth with one click.'
};

export const PERF_UPLOAD_NOTICE_EN =
	'The profile is uploaded to spark.lucko.me, a third-party service outside Colmena. It includes your list of plugins or mods, version, machine memory and OS, server settings and where time is spent; anyone with the link can view it and Colmena cannot delete it.';

export const PERF_TITLES_EN: Record<string, UpkeepTextFn> = {
	'perf.ok': 'The server is running smoothly',
	'perf.no_tps': 'Could not measure smoothness',
	'perf.tps_bad': (p) => (p.tps ? `Lagging behind: ${p.tps} TPS out of 20` : undefined),
	'perf.tps_warn': (p) => (p.tps ? `Running a bit tight: ${p.tps} TPS out of 20` : undefined),
	'perf.tick_bad': (p) => (p.ms ? `Struggling to keep up: ticks reaching ${p.ms} ms` : undefined),
	'perf.tick_warn': 'Little headroom left before lagging',
	'perf.spike': 'Running well, with occasional spikes',
	'perf.memory': 'Running low on free memory',
	'perf.gc': 'Java is pausing the game to free memory'
};

export const PERF_ADVICE_EN: Record<string, UpkeepTextFn> = {
	'advice.no_tps': 'This server does not report TPS: only CPU and memory were measured.',
	'advice.lower_distance': 'Lower the simulation and view distance in Settings: that makes the biggest difference.',
	'advice.spike': (p) =>
		p.ms
			? `There was a ${p.ms} ms spike. If it keeps happening while exploring, pre-generate the map with Chunky; otherwise open the profile to see what caused it.`
			: undefined,
	'advice.memory': (p) =>
		p.used && p.max
			? `The game is using ${p.used} of ${p.max} MB. If it does not drop on its own after a few minutes, give it more memory in Settings.`
			: undefined,
	'advice.gc': (p) =>
		p.ms && p.name
			? `Each memory cleanup takes ${p.ms} ms on average (${p.name}). Usually there is too little memory, or far too much.`
			: undefined,
	'advice.open_profile': 'To see which plugin or mod uses the most resources, download the profile and open it on spark’s website (spark.lucko.me).'
};

export const TASK_STEPS_EN: Record<string, string> = {
	'Apagando el servidor': 'Stopping the server',
	'Apagando, como estaba': 'Stopping it, as it was before',
	'Encendiendo para comprobar': 'Starting to verify',
	'Comprobando que todo va bien': 'Checking that everything works',
	'Calculando el tamaño': 'Calculating size',
	'Separándola de la original': 'Detaching from the original',
	'Copiando el mundo': 'Copying the world',
	Empezando: 'Starting',
	Midiendo: 'Measuring',
	'Leyendo los resultados': 'Reading results',
	'Subiendo a spark.lucko.me': 'Uploading to spark.lucko.me',
	'Instalando el servidor': 'Installing the server'
};
