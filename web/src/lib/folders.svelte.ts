import { api } from './api';
import type { FolderSettings } from './types';

/** Dónde van los servidores en ese equipo. Se pregunta una vez; quien no es administrador no la necesita. */
export const folders = $state<{ now: FolderSettings | null }>({ now: null });

let asking: Promise<void> | null = null;
export function loadFolders(): Promise<void> {
	asking ??= api
		.folderSettings()
		.then((s) => void (folders.now = s))
		.finally(() => (asking = null));
	return asking;
}
