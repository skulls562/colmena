import { describe, expect, it } from 'vitest';
import { detectedIp, isHomeIPv4, isNamedSite, panelUrl } from '../src/lib/phone';

describe('dirección para el celular', () => {
	it('solo acepta IPv4 de una red de casa', () => {
		for (const ip of ['192.168.1.20', '10.0.0.5', '172.16.0.1', '172.31.255.254']) expect(isHomeIPv4(ip)).toBe(true);
		for (const no of ['127.0.0.1', 'localhost', '0.0.0.0', '8.8.8.8', '100.101.102.103', '172.32.0.1', '192.168.1', '192.168.1.256', 'mi-pc.local', ''])
			expect(isHomeIPv4(no)).toBe(false);
	});

	it('prefiere la dirección por la que ya se entró y, si no, la que da el servidor de Minecraft', () => {
		expect(detectedIp('192.168.1.7', '192.168.1.20:25565')).toBe('192.168.1.7');
		expect(detectedIp('127.0.0.1', '192.168.1.20:25565')).toBe('192.168.1.20');
		expect(detectedIp('localhost', 'localhost:25565')).toBe('');
		expect(detectedIp('127.0.0.1', '203.0.113.9:25565')).toBe('');
		expect(detectedIp('127.0.0.1')).toBe('');
	});

	it('arma la dirección del panel con el mismo esquema y puerto', () => {
		expect(panelUrl('192.168.1.20', 'http:', '8420')).toBe('http://192.168.1.20:8420');
		expect(panelUrl('192.168.1.20', 'https:', '8420')).toBe('https://192.168.1.20:8420');
		expect(panelUrl('192.168.1.20', 'http:', '')).toBe('http://192.168.1.20');
	});

	it('reconoce cuando ya se entra por un nombre con HTTPS', () => {
		expect(isNamedSite('https:', 'pc.red.ts.net')).toBe(true);
		expect(isNamedSite('https:', 'juegos.ejemplo.com')).toBe(true);
		expect(isNamedSite('https:', '192.168.1.20')).toBe(false);
		expect(isNamedSite('https:', 'localhost')).toBe(false);
		expect(isNamedSite('https:', '[::1]')).toBe(false);
		expect(isNamedSite('http:', 'pc.red.ts.net')).toBe(false);
	});
});
