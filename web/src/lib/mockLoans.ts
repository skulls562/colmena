/** Maqueta de los préstamos: uno prestado, uno recibido con programas por revisar y dos amigos. Datos inventados. */
import { type Ctx, startTask } from './mockExtra';
import type { Friend, LoanItem, LoanStatus } from './types';

const ago = (min: number) => new Date(Date.now() - min * 60_000).toISOString();
const NONE: LoanStatus = { role: '', state: '', review: [], blocked: false };
const REVIEW: LoanItem[] = [
	{ path: 'plugins/EssentialsX-2.21.0.jar', kind: 'program', change: 'changed', size: 2_900_000, sha256: 'a'.repeat(64) },
	{ path: 'plugins/Sorpresa.jar', kind: 'program', change: 'new', size: 41_000, sha256: 'b'.repeat(64) },
	{ path: 'ops.json', kind: 'control', change: 'changed', size: 310, sha256: 'c'.repeat(64) },
	{ path: 'plugins/DiscordSRV/config.yml', kind: 'secret', change: 'changed', size: 18_400, sha256: 'd'.repeat(64) }
];
let on = true;
const LOANS = new Map<string, LoanStatus>([['h6v4c9b3ux', { role: '', state: '', author: 'Luis', review: REVIEW, blocked: true }]]);
let friends: Friend[] = [
	{ id: 'luis', name: 'Luis', number: '10482 77310 92846 00125 63987 41520', added_at: ago(4000) },
	{ id: 'sara', name: 'Sara', number: '55120 18834 70911 46602 09357 28841', added_at: ago(900) }
];
const ME = { code: 'colmena1maqueta0codigo0inventado0que0no0sirve0para0nada', number: '90311 24785 61029 33748 15560 07294' };

/** Por qué no se enciende, o `null`. */
export function mockLoanStop(c: Ctx, id: string): Response | null {
	return LOANS.get(id)?.blocked ? c.fail(409, 'conflict', 'este servidor está prestado o tiene programas sin revisar') : null;
}

export function handleLoans(c: Ctx): Response | null {
	const { path, method, body } = c;
	if (path === '/api/settings/loans') {
		if (method === 'PUT') on = !!body.on;
		return c.json(200, { on });
	}
	if (path === '/api/loans') return c.json(200, { on, servers: Object.fromEntries(LOANS) });
	if (path === '/api/friends') {
		if (!on) return c.fail(404, 'not_found', 'prestar servidores está apagado en esta Colmena');
		if (method === 'POST') {
			if (!String(body.code ?? '').startsWith('colmena1')) return c.fail(400, 'invalid_request', 'ese código de amigo no es válido; pide que te lo copien entero', 'code');
			const f: Friend = { id: `f${friends.length}`, name: String(body.name), number: '31415 92653 58979 32384 62643 38327', added_at: ago(0) };
			friends = [...friends, f];
			return c.json(201, f);
		}
		return c.json(200, { me: ME, friends });
	}
	const person = /^\/api\/friends\/(\w+)$/.exec(path);
	if (person && method === 'DELETE') return (friends = friends.filter((f) => f.id !== person[1])), c.json(204);
	const m = /^\/api\/instances\/([a-z0-9]+)\/loan(?:\/(return|recover|review))?$/.exec(path);
	if (!m) return null;
	const id = m[1]!;
	if (!c.inst(id)) return c.fail(404, 'not_found', 'esa instancia no existe');
	if (method === 'GET') return c.json(200, LOANS.get(id) ?? NONE);
	if (m[2] === 'review') return LOANS.delete(id), c.json(200, NONE);
	const next: LoanStatus | null = m[2] === 'recover' ? null : { role: 'lent', state: 'out', friend: friends.find((f) => f.id === body.friend)?.name ?? '', at: ago(0), cleared: 2, review: [], blocked: true };
	return c.json(202, startTask(c, id, `backup_loan_${m[2] ?? 'lend'}`, { total: 0, steps: ['Comprobando cada archivo'], onDone: () => void (next ? LOANS.set(id, next) : LOANS.delete(id)) }));
}
