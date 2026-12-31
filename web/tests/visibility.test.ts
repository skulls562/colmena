import { describe, expect, it } from 'vitest';
import { cloudNotice, cloudParts, googleView, recovery, tabFromUrl } from '../src/lib/visibility';
import type { CloudStatus } from '../src/lib/types';

const cloud = (o: Partial<CloudStatus> = {}): CloudStatus => ({ google: false, dropbox: false, onedrive: false, drive: 'off', email: '', key: 'none', ...o });
const at = (path: string) => tabFromUrl(new URL(path, 'http://x'));

describe('qué se enseña en Mi cuenta', () => {
	it('abre la sección que pide la dirección', () => {
		expect(at('/cuenta')).toBeNull();
		expect(at('/cuenta?seccion=seguridad')).toBe('seguridad');
		expect(at('/cuenta?seccion=otra')).toBeNull();
		expect(at('/cuenta?google=drive')).toBe('conexiones');
		expect(at('/cuenta?conectar=clave')).toBe('conexiones');
		expect(at('/cuenta#avisos')).toBe('avisos');
	});
	it('solo ofrece recuperar por correo si está comprobado y hay envío', () => {
		const mail = { username: 'ana@ejemplo.com', email_verified: true };
		expect(recovery(mail, true, false)).toEqual({ why: 'recover.mail', terminal: null });
		expect(recovery(mail, false, true)).toEqual({ why: 'recover.noSmtp', terminal: 'recover.terminalOwner' });
		expect(recovery({ username: 'ana@ejemplo.com' }, true, false).why).toBe('recover.unverified');
		expect(recovery({ username: 'ana' }, true, false)).toEqual({ why: 'recover.noEmail', terminal: 'recover.terminalOther' });
	});
	it('Google según haya credencial y vínculo', () => {
		expect(googleView(true, false)).toBe('link');
		expect(googleView(false, false)).toBe('off');
		expect(googleView(true, true)).toBe('linked');
		expect(googleView(false, true)).toBe('linked-off');
	});
	it('la nube esconde lo que no puede funcionar', () => {
		expect(cloudParts(cloud(), false)).toEqual({ drive: false, connect: false, key: false, copies: false });
		expect(cloudParts(cloud(), true).connect).toBe(true);
		expect(cloudParts(cloud({ google: true }), false)).toEqual({ drive: true, connect: true, key: true, copies: false });
		expect(cloudParts(cloud({ key: 'ready' }), false).key).toBe(true);
		expect(cloudParts(cloud({ drive: 'ok', key: 'ready' }), false).copies).toBe(true);
	});
	it('Dropbox u OneDrive bastan para conectar aunque no haya Google', () => {
		expect(cloudParts(cloud({ dropbox: true }), false)).toEqual({ drive: false, connect: true, key: true, copies: false });
		expect(cloudNotice(cloud({ onedrive: true }))).toBe('connect');
	});
	it('el aviso del inicio pide lo que le falta a la nube propia', () => {
		expect(cloudNotice(cloud({ google: true }))).toBe('connect');
		expect(cloudNotice(cloud())).toBe('nogoogle');
		expect(cloudNotice(cloud({ drive: 'broken', google: true }))).toBe('connect');
		expect(cloudNotice(cloud({ drive: 'ok' }))).toBe('key');
		expect(cloudNotice(cloud({ drive: 'ok', key: 'ready' }))).toBe('hidden');
	});
});
