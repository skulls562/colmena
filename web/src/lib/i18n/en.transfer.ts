import type es from './es.transfer';

const transfer: Record<keyof typeof es, string> = {
	'transfer.exportTitle': 'Download the server',
	'transfer.exportBody': 'One file with the world, plugins, mods and settings, to move it to another Colmena. Passwords and keys are removed.',
	'transfer.exportStop': 'Turn the server off to download it.',
	'transfer.export': 'Download',
	'transfer.importTitle': 'Import a server',
	'transfer.importBody': 'Choose the file you downloaded from another Colmena. Memory and Java options are set to their defaults.',
	'transfer.importTrust': 'Plugins and mods are programs. Only import files from people you trust.',
	'transfer.file': 'Server file (.colmena.zip)',
	'transfer.name': 'Name (optional)',
	'transfer.accept': 'I accept the game terms (for Minecraft, the Mojang EULA).',
	'transfer.import': 'Import',
	'transfer.sending': 'Uploading… {pct} %',
	'transfer.started': 'The server is being imported.',
	'act.server.export': 'Server downloaded',
	'act.server.import': 'Server imported',
	'act.server.import_end': 'Import finished',
	'actg.server': 'Import and download',
	'task.backup_import': 'Import the server'
};
export default transfer;
