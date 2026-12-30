import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError, createHttpBackend } from '../src/lib/api';
import { setLocale, tApiError, tSavedError } from '../src/lib/i18n';
import { CODED_API_ERRORS_EN, EXACT_API_ERRORS_EN } from '../src/lib/i18n/en.errors';
import { normalizePublished, normalizeTunnel } from '../src/lib/minecraft/access';
import { parseServerMessage } from '../src/lib/protocol';

afterEach(() => setLocale('es'));

const SPANISH_WORD =
	/\b(servidor(es)?|instancia(s)?|copia(s)? de seguridad|contraseña|jugador(es)?|cerrar|guardar|cancelar|eliminar|portería|mundo(s)?)\b|[¿¡ñáéíóú]/i;

function jsonRes(status: number, body: unknown): Response {
	return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

describe('traducción de errores de la API (tanda 6)', () => {
	it('en español devuelve el mensaje original tal cual', () => {
		setLocale('es');
		expect(tApiError({ code: 'forbidden', message: 'tu rol no permite hacer esto', message_code: 'api.forbidden' })).toBe(
			'tu rol no permite hacer esto'
		);
		expect(tApiError('usuario o contraseña incorrectos')).toBe('usuario o contraseña incorrectos');
	});

	it('en inglés traduce por message_code + message_params y cae al español si no reconoce el mensaje', () => {
		setLocale('en');
		expect(tApiError({ message: 'tu rol no permite hacer esto', message_code: 'api.forbidden' })).toBe('Your role does not allow this');
		expect(tApiError({ message: 'demasiados intentos; espera 5 minutos', message_code: 'auth.throttled', message_params: { minutes: '5' } })).toBe(
			'Too many attempts; wait 5 minutes'
		);
		expect(tApiError({ message: 'demasiados intentos; espera 1 minutos', message_code: 'auth.throttled', message_params: { minutes: '1' } })).toBe(
			'Too many attempts; wait 1 minute'
		);
		expect(tApiError({ message: 'x', message_code: 'api.sources_rate_limit', message_params: { seconds: '12' } })).toBe(
			'Too many requests to the plugin and mod stores; wait 12 s and try again'
		);
		expect(
			tApiError({
				message: 'antes de seguir hay que aceptar: Hay gente jugando',
				message_code: 'updates.risks_not_accepted',
				risks: [{ id: 'players_online', title: 'Hay gente jugando', detail: 'Hay gente.' }]
			})
		).toBe('Before continuing you must accept: Players are online');
		expect(tApiError('mensaje desconocido de una versión futura')).toBe('mensaje desconocido de una versión futura');
	});

	it('cubre errores de auth, tunnel, gate, files, template, netguard, safepath, store, java, tiendas, restart y players', () => {
		setLocale('en');
		const samples: [string, string][] = [
			['usuario o contraseña incorrectos', 'Incorrect username or password'],
			['la contraseña debe tener entre 10 y 128 caracteres', 'Password must be between 10 and 128 characters'],
			['ese código no está completo; cópialo entero, desde «colmena-»', 'That code is incomplete; copy the whole thing, starting with “colmena-”'],
			['otra instancia ya usa ese nombre', 'Another instance already uses that name'],
			['ya hay 20 invitaciones sin usar; espera a que se usen o venzan', 'There are already 20 unused invites; wait for them to be used or expire'],
			['la carpeta .colmena es de uso interno', 'The .colmena folder is for internal use'],
			['el archivo supera 2 MB; descárgalo para verlo', 'The file exceeds 2 MB; download it to view it'],
			['el archivo comprimido tiene más de 500000 elementos', 'The archive contains more than 500000 items'],
			['la ruta se sale de la carpeta de la instancia', 'The path escapes the instance folder'],
			['esa dirección apunta a este equipo o a una red privada y no está permitida', 'That address points to this machine or a private network and is not allowed'],
			['redirección rechazada: la dirección debe empezar por https://', 'Redirect rejected: The URL must start with https://'],
			['el mínimo es 4 caracteres', 'Minimum is 4 characters'],
			['la cuenta dueña del equipo no se puede quitar', 'The machine owner account cannot be removed'],
			['Temurin no publica Java 21 para este equipo; instálalo a mano o define su carpeta en JAVA_HOME', 'Temurin does not publish Java 21 for this machine; install it manually or set JAVA_HOME'],
			['la opción de Java "-XX:OnError=x" no se admite', 'Java option "-XX:OnError=x" is not allowed'],
			['CurseForge no acepta esa clave; cópiala entera de console.curseforge.com', 'CurseForge rejected that key; copy the full key from console.curseforge.com'],
			['eso no existe en Modrinth', 'That does not exist on Modrinth'],
			['eso no existe en Hangar', 'That does not exist on Hangar'],
			['debe estar entre 5 y 3600 segundos', 'Must be between 5 and 3600 seconds'],
			['ya hay un apagado o un reinicio en marcha; cancélalo antes', 'A stop or restart is already in progress; cancel it first'],
			['Jugador: no es un nombre de Minecraft válido', 'Player: not a valid Minecraft username'],
			['Cantidad: un número entre 1 y 64', 'Amount: must be a number between 1 and 64'],
			['el comando confirmado no coincide con el que se ejecutaría: "op Steve"', 'The confirmed command does not match the one that would run: "op Steve"'],
			['solo se admiten acciones del catálogo, sin repetir', 'Only catalog actions are allowed, with no duplicates']
		];
		for (const [esText, enText] of samples) {
			expect(tApiError(esText), esText).toBe(enText);
		}
		expect(tSavedError('la ruta usa un nombre reservado de Windows')).toBe('The path uses a reserved Windows name');
	});

	it('el cliente HTTP, WebSocket y normalizadores traducen los errores en inglés y respetan español', async () => {
		const fetchFn = vi.fn(async () =>
			jsonRes(403, { error: { code: 'forbidden', message: 'tu rol no permite hacer esto', message_code: 'api.forbidden' } })
		);
		const api = createHttpBackend(fetchFn as unknown as typeof fetch);

		setLocale('es');
		const esErr = await api.listInstances().catch((e) => e);
		expect(esErr).toBeInstanceOf(ApiError);
		expect(esErr.message).toBe('tu rol no permite hacer esto');

		setLocale('en');
		const enErr = await api.listInstances().catch((e) => e);
		expect(enErr).toBeInstanceOf(ApiError);
		expect(enErr.message).toBe('Your role does not allow this');

		const wsErr = parseServerMessage('{"type":"error","code":"forbidden","message":"tu rol no puede enviar comandos","message_code":"api.console_forbidden"}');
		expect(wsErr).toEqual({ type: 'error', code: 'forbidden', message: 'Your role cannot send commands' });

		const wsRestart = parseServerMessage('{"type":"restart","restart":{"phase":"canceled","error":"el servidor se apagó mientras tanto"}}');
		expect(wsRestart).toMatchObject({ type: 'restart', restart: { error: 'The server stopped in the meantime' } });

		expect(normalizeTunnel({ phase: 'connecting', error: 'se cortó la conexión con el relay' }).error).toBe('Connection to the relay was lost');
		expect(normalizePublished({ enabled: true, error: 'ese nombre ya lo tiene otra persona en este relay; elige otro' }).error).toBe(
			'Someone else already has that name on this relay; choose another'
		);
	});

	it('ninguna traducción inglesa está vacía ni conserva palabras españolas evidentes', () => {
		for (const [code, spec] of Object.entries(CODED_API_ERRORS_EN)) {
			const val = typeof spec === 'function' ? spec({ seconds: '10', minutes: '5' }) : spec;
			expect(val?.trim(), code).toBeTruthy();
			expect(SPANISH_WORD.test(val ?? ''), `${code}: ${val}`).toBe(false);
		}
		for (const [esText, enText] of Object.entries(EXACT_API_ERRORS_EN)) {
			expect(enText.trim(), esText).toBeTruthy();
			expect(SPANISH_WORD.test(enText), `${esText} -> ${enText}`).toBe(false);
		}
	});
});
