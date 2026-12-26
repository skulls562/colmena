import { afterEach, describe, expect, it } from 'vitest';
import {
	setLocale,
	tBackupWarning,
	tContentReason,
	tContentWarning,
	tInstanceError,
	tInstanceWarning,
	tModpackWarning,
	tSavedError,
	tSystemLine,
	tTaskMessage,
	tTaskStep,
	tWorldNote,
	tWorldProblem
} from '../src/lib/i18n';
import { fromApiBackup, fromApiInstance, fromApiRun, fromApiTask } from '../src/lib/model';

afterEach(() => setLocale('es'));

describe('i18n tanda 5: pasos, mensajes y errores guardados', () => {
	it('en español devuelve todos los textos intactos', () => {
		setLocale('es');
		expect(tTaskStep({ step: 'Copiando', step_code: 'backup.step.copy' })).toBe('Copiando');
		expect(tTaskMessage({ message: 'La copia terminó con 2 avisos', message_code: 'backup.msg.warnings', message_params: { n: '2' } })).toBe(
			'La copia terminó con 2 avisos'
		);
		expect(tSavedError({ error: 'cancelada', error_code: 'task.canceled' })).toBe('cancelada');
		expect(tBackupWarning('a: cambió mientras se copiaba', { code: 'backup.warn.changed', params: { path: 'a' } })).toBe('a: cambió mientras se copiaba');
		expect(tSystemLine('El servidor se cerró solo')).toBe('El servidor se cerró solo');
	});

	it('traduce pasos codificados y por texto de respaldo (incluidos prefijos N/M)', () => {
		setLocale('en');
		expect(tTaskStep({ step: 'Pidiendo al juego que guarde', step_code: 'backup.step.save_game' })).toBe('Asking the game to save');
		expect(
			tTaskStep({
				step: 'Descargando 3 archivos (12 MB)',
				step_code: 'modpack.step.download',
				step_params: { n: '3', size: '12 MB' }
			})
		).toBe('Downloading 3 files (12 MB)');
		expect(tTaskStep({ step: 'Descargando 1 archivo', step_code: 'content.step.download', step_params: { n: '1' } })).toBe('Downloading 1 file');
		expect(tTaskStep('Extrayendo el mundo')).toBe('Extracting the world');
		expect(tTaskStep('Buscando Paper')).toBe('Looking up Paper');
		expect(tTaskStep('1/2 Descargando Java 21')).toBe('1/2 Downloading Java 21');
		expect(tTaskStep('2/2 Instalando Fabric')).toBe('2/2 Installing Fabric');
		expect(tTaskStep('Descargar server.jar')).toBe('Downloading server.jar');
	});

	it('traduce mensajes de tareas y resumen de modpack', () => {
		setLocale('en');
		expect(tTaskMessage({ message: 'La copia terminó con 1 avisos', message_code: 'backup.msg.warnings', message_params: { n: '1' } })).toBe(
			'Backup finished with 1 warning'
		);
		expect(
			tTaskMessage({
				message: 'El servidor ya está en su carpeta nueva, pero la de antes no se pudo borrar del todo: D:\\old. Colmena lo intentará otra vez al arrancar.',
				message_code: 'instance.move.msg.leftover',
				message_params: { dir: 'D:\\old' }
			})
		).toBe('The server is now in its new folder, but the previous one could not be completely removed: D:\\old. Colmena will try again on next startup.');
		expect(
			tTaskMessage(
				'Cobblemon 1.5: 42 mods instalados. Se dejaron fuera 3 que son solo para el cliente; la lista está en la revisión. Faltan 1 mods que hay que descargar a mano; mira la revisión.'
			)
		).toBe('Cobblemon 1.5: 42 mods installed. Left out 3 client-only mods; the list is in Audit. 1 mod must be downloaded manually; check Audit.');
	});

	it('traduce errores guardados de tareas, copias, programador e instancias', () => {
		setLocale('en');
		expect(tSavedError({ error: 'cancelada', error_code: 'task.canceled' })).toBe('Canceled');
		expect(tSavedError({ error: 'Colmena se cerró antes de terminar la copia', error_code: 'backup.err.interrupted' })).toBe(
			'Colmena closed before finishing the backup'
		);
		expect(tSavedError({ error: 'la copia está dañada', error_code: 'backup.err.damaged' })).toBe(
			'The backup is damaged: its contents do not match its checksums'
		);
		expect(tSavedError({ error: 'Colmena no estaba en marcha a esa hora', error_code: 'schedule.err.missed' })).toBe(
			'Colmena was not running at that time'
		);
		expect(tSavedError('no hay espacio en el disco de copias: hacen falta hasta 1200 MB y quedan 500 MB')).toBe(
			'Not enough space on the backup drive: up to 1200 MB needed, 500 MB free'
		);
		expect(
			tInstanceError({
				last_error: 'se cerró de forma inesperada (código 137)',
				last_error_code: 'instance.err.unexpected_exit',
				last_error_params: { code: '137' }
			})
		).toBe('Exited unexpectedly (code 137)');
		expect(
			tInstanceError({
				last_error: 'no se pudo encender: falta Java 21; vuelve a instalar el servidor y Colmena lo descarga',
				last_error_code: 'instance.err.start_failed',
				last_error_params: { error: 'falta Java 21; vuelve a instalar el servidor y Colmena lo descarga' }
			})
		).toBe('Could not start: Java 21 is missing; reinstall the server and Colmena will download it');
	});

	it('traduce avisos de copias, aislamiento, modpacks, contenido y mundos', () => {
		setLocale('en');
		expect(
			tBackupWarning('el juego no confirmó «save-all»; la copia puede tener datos a medias', {
				code: 'backup.warn.hook_unconfirmed',
				params: { command: 'save-all' }
			})
		).toBe('The game did not confirm “save-all”; the backup may have half-written data');
		expect(tBackupWarning('world/session.lock: el juego lo tiene bloqueado y no se copió')).toBe(
			'world/session.lock: locked by the game and was skipped'
		);
		expect(tInstanceWarning('este sistema no tiene aislamiento de recursos: los límites de RAM y CPU no se aplican')).toBe(
			'This system has no resource isolation: RAM and CPU limits are not enforced'
		);
		expect(tModpackWarning('Se saltan 2 archivos que no son mods, como texturas o sombreados.')).toBe(
			'Skipping 2 non-mod files, such as resource packs or shaders.'
		);
		expect(tContentWarning('«Foo» pide «Bar», que es solo para el cliente: no se instala en el servidor')).toBe(
			'“Foo” asks for “Bar”, which is client-only: not installed on the server'
		);
		expect(tContentReason('«OptiFine» no tiene ninguna versión para Paper 1.21.4')).toBe('“OptiFine” has no version for Paper 1.21.4');
		expect(tWorldNote('Se guardó con Minecraft 1.20.4; al abrirlo se convertirá a 1.21.4 y ya no se podrá usar con la anterior.')).toBe(
			'Saved with Minecraft 1.20.4; opening it will convert it to 1.21.4 and it will no longer work with the earlier version.'
		);
		expect(tWorldProblem('no se reconoce como paquete de datos: falta pack.mcmeta o está dañado')).toBe(
			'Not recognized as a datapack: pack.mcmeta is missing or damaged'
		);
	});

	it('traduce líneas system de la consola', () => {
		setLocale('en');
		expect(tSystemLine('Instalación terminada')).toBe('Installation finished');
		expect(tSystemLine('El servidor se cerró solo')).toBe('The server stopped on its own');
		expect(tSystemLine('El servidor se cerró porque agotó su límite de memoria')).toBe(
			'The server shut down because it ran out of its memory limit'
		);
		expect(tSystemLine('El servidor se cerró de forma inesperada (código 1)')).toBe('The server exited unexpectedly (code 1)');
		expect(tSystemLine('Reintento 2 de 3 en 5 s')).toBe('Retry 2 of 3 in 5 s');
		expect(tSystemLine('Se agotaron los 3 reintentos')).toBe('Exhausted all 3 restart attempts');
		expect(tSystemLine('No se cerró a tiempo; se fuerza el cierre')).toBe('Did not stop in time; forcing shutdown');
		expect(tSystemLine('Cierre forzado')).toBe('Forced shutdown');
		expect(tSystemLine('Alguien quiere entrar: se enciende el servidor')).toBe('Someone is trying to join: starting the server');
		expect(tSystemLine('15 min sin jugadores: se apaga el servidor')).toBe('15 min with no players: stopping the server');
		expect(tSystemLine('La instalación falló: falta Java 21; vuelve a instalar el servidor y Colmena lo descarga')).toBe(
			'Installation failed: Java 21 is missing; reinstall the server and Colmena will download it'
		);
		expect(tSystemLine('Buscando Paper')).toBe('Looking up Paper');
	});

	it('los mapeadores conservan campos opcionales code/params solo si vienen de la API', () => {
		const t1 = fromApiTask({ id: 't1', kind: 'backup', status: 'running', step: 'Copiando', step_code: 'backup.step.copy' });
		expect(t1.step_code).toBe('backup.step.copy');
		expect('error_code' in t1).toBe(false);

		const b1 = fromApiBackup({
			id: 'b1',
			status: 'failed',
			error: 'cancelada',
			error_code: 'task.canceled',
			warnings: ['x'],
			warning_codes: [{ code: 'backup.warn.hot_no_hook' }],
			verified: { at: '2026-12-25T00:00:00Z', ok: false, error: 'dañada', error_code: 'backup.err.damaged' }
		});
		expect(b1.error_code).toBe('task.canceled');
		expect(b1.warning_codes).toEqual([{ code: 'backup.warn.hot_no_hook' }]);
		expect(b1.verified?.error_code).toBe('backup.err.damaged');

		const r1 = fromApiRun({ id: 1, status: 'skipped', error: 'perdida', error_code: 'schedule.err.missed' });
		expect(r1.error_code).toBe('schedule.err.missed');

		const i1 = fromApiInstance({
			id: 'i1',
			name: 'Srv',
			state: 'crashed',
			template: 'mc',
			last_error: 'oom',
			last_error_code: 'instance.err.oom'
		});
		expect(i1.last_error_code).toBe('instance.err.oom');
	});
});
