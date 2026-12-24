import { describe, expect, it } from 'vitest';
import { inferLevel, normalizeLevel, parseServerMessage } from '../src/lib/protocol';

const now = () => 1_700_000_000_000;

describe('parseServerMessage', () => {
	it('línea con nivel', () => {
		expect(parseServerMessage('{"type":"line","ts":5,"level":"warn","text":"hola"}', now)).toEqual({ type: 'line', ts: 5, level: 'warn', text: 'hola' });
	});
	it('línea sin nivel lo deduce del texto', () => {
		const m = parseServerMessage('{"type":"line","ts":1,"text":"[12:00:01 ERROR]: boom"}', now);
		expect(m).toMatchObject({ level: 'error' });
	});
	it('línea sin ts usa la hora actual', () => {
		expect(parseServerMessage('{"type":"line","text":"x"}', now)).toMatchObject({ ts: now() });
	});
	it('normaliza niveles alternativos', () => {
		expect(normalizeLevel('WARNING')).toBe('warn');
		expect(normalizeLevel('fatal')).toBe('error');
		expect(normalizeLevel('trace')).toBe('debug');
		expect(normalizeLevel('rarísimo')).toBe('info');
	});
	it('acepta los niveles chat, command y system', () => {
		expect(parseServerMessage('{"type":"line","ts":1,"level":"chat","text":"<a> hola"}', now)).toMatchObject({ level: 'chat' });
		expect(normalizeLevel('command')).toBe('command');
		expect(normalizeLevel('SYSTEM')).toBe('system');
	});
	it('mensaje de error del servidor', () => {
		expect(parseServerMessage('{"type":"error","code":"forbidden","message":"tu rol no puede"}', now)).toEqual({ type: 'error', code: 'forbidden', message: 'tu rol no puede' });
		expect(parseServerMessage('{"type":"error"}', now)).toBeNull();
	});
	it('estado válido e inválido', () => {
		expect(parseServerMessage('{"type":"state","state":"running"}', now)).toEqual({ type: 'state', state: 'running' });
		expect(parseServerMessage('{"type":"state","state":"zombi"}', now)).toBeNull();
	});
	it('métricas con campos ausentes caen a 0', () => {
		expect(parseServerMessage('{"type":"metrics","cpu":12.5,"ram_mb":900}', now)).toEqual({
			type: 'metrics', cpu: 12.5, ram_mb: 900, ram_max_mb: 0, players: 0, players_max: 0
		});
	});
	it('texto plano se conserva como línea', () => {
		expect(parseServerMessage('[10:00:00 WARN]: lento', now)).toEqual({ type: 'line', ts: now(), level: 'warn', text: '[10:00:00 WARN]: lento' });
	});
	it('ignora basura sin lanzar', () => {
		expect(parseServerMessage('', now)).toBeNull();
		expect(parseServerMessage('null', now)).toBeNull();
		expect(parseServerMessage('{"type":"otra"}', now)).toBeNull();
		expect(parseServerMessage('{"type":"line","text":5}', now)).toBeNull();
	});
	it('inferLevel reconoce el formato de Minecraft', () => {
		expect(inferLevel('[12:00:01 INFO]: Done')).toBe('info');
		expect(inferLevel('[12:00:01 WARN]: x')).toBe('warn');
		expect(inferLevel('sin formato')).toBe('info');
	});
});
