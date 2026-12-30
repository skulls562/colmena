/** Parte de la maqueta (VITE_MOCK=1): de quién es cada servidor y con quién se comparte. Mismas reglas que docs/API.md. */
/* eslint-disable @typescript-eslint/no-explicit-any */
import { audit, checkProof, ensureUsers, findUser, serverAudit, type Ctx } from './mockExtra';

const ALL = ['view', 'power', 'console', 'files', 'backups', 'players'];
interface MShare { username: string; areas: string[]; level: 'viewer' | 'operator'; modify: boolean }
type MAccess = 'viewer' | 'operator' | 'editor' | 'owner';

/** Los servidores de ejemplo son del administrador y ya los compartía con las otras dos cuentas de ejemplo. */
const seed = (): MShare[] => [
	{ username: 'ana', areas: [...ALL], level: 'operator', modify: true },
	{ username: 'leo', areas: [...ALL], level: 'viewer', modify: false }
];
const SHARES = new Map<string, MShare[]>();
const sharesOf = (i: any): MShare[] => SHARES.get(i.id) ?? (SHARES.set(i.id, i.owner ? [] : seed()), SHARES.get(i.id)!);

export const ownerOf = (i: any): string => i.owner ?? ensureUsers('')[0]?.username ?? '';
/** Lo que esa cuenta puede en ese servidor; `undefined` si para ella no existe. */
export function accessOn(name: string, i: any): { access: MAccess; caps: string[]; shared_by?: string } | undefined {
	const owner = ownerOf(i);
	if (name === owner) return { access: 'owner', caps: [...ALL] };
	const s = sharesOf(i).find((x) => x.username === name);
	return s && { access: s.modify ? 'editor' : s.level, caps: s.areas, shared_by: owner };
}
/** El resto de la maqueta de un servidor habla de `admin` (su dueño), `operator` y `viewer`. */
export const actingOn = (access: MAccess) => ({ role: access === 'owner' ? 'admin' : access === 'editor' ? 'operator' : access, can_modify: access === 'owner' || access === 'editor' });

export function handleShares(c: Ctx): Response | null {
	const { method, body } = c;
	const m = /^\/api\/instances\/([a-z0-9]+)\/(audit|shares(?:\/([a-z0-9]+))?)$/.exec(c.path);
	const inst = m && c.inst(m[1]);
	if (!m || !inst) return null;
	const list = sharesOf(inst);
	const drop = (name: string) => SHARES.set(inst.id, list.filter((x) => x.username !== name));
	const owns = c.user.role === 'admin';
	if (m[3] === 'me') return owns ? c.fail(409, 'conflict', 'este servidor es tuyo; si no lo quieres, bórralo') : (drop(c.user.username), c.json(204));
	if (!owns) return c.fail(403, 'forbidden', 'solo el dueño del servidor puede hacer esto');
	if (m[2] === 'audit') return c.json(200, serverAudit(inst.id, Number(c.url.searchParams.get('limit')) || 100));
	const view = () => c.json(200, sharesOf(inst).map((s) => ({ ...s, user_id: findUser(s.username)?.id ?? s.username })));
	if (m[3]) {
		const u = ensureUsers('').find((x) => x.id === m[3]);
		if (!u) return c.fail(404, 'not_found', 'ese usuario no existe');
		drop(u.username);
		audit(c.user.username, 'share.delete', inst.id, `con ${u.username}`);
		return c.json(204);
	}
	if (method !== 'PUT') return view();
	const areas = ALL.filter((x) => x === 'view' || (body.areas ?? []).includes(x));
	if (!body.areas?.length) return c.fail(400, 'invalid_request', 'elige al menos una área', 'areas');
	if (body.modify && (body.level !== 'operator' || !areas.includes('files'))) return c.fail(400, 'invalid_request', 'para instalar y cambiar archivos hace falta el nivel operator y el área files', 'modify');
	if (areas.includes('files') || body.modify) {
		const denied = checkProof(c, findUser(c.user.username)!, inst.id, 'share.save', '');
		if (denied) return denied;
	}
	const target = findUser(String(body.username ?? '').trim());
	if (!target || target.suspended || target.username === c.user.username)
		return c.fail(404, 'not_found', 'no se pudo compartir con ese nombre: revisa que esté escrito igual y que esa persona ya tenga cuenta en este equipo', 'username');
	drop(target.username);
	sharesOf(inst).push({ username: target.username, areas, level: body.level, modify: !!body.modify });
	audit(c.user.username, 'share.save', inst.id, `con ${target.username}: ${body.level}, ${areas.join('+')}`);
	return view();
}
