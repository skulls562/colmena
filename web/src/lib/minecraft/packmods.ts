/** De qué lado es cada mod de un modpack, para enseñarlo por grupos (los de cliente no se instalan). */
import { t, type MessageKey } from '../i18n/index.ts';
import type { ModpackMod, ModpackModGroup } from './types.ts';

const GROUPS: ModpackModGroup[] = ['both', 'server', 'client', 'unknown'];
const REASONS = ['pack', 'store', 'file', 'known', 'needed', 'undecided'];

export interface ModGroup {
	group: ModpackModGroup;
	mods: ModpackMod[];
}

/** Los grupos que tienen algo, siempre en el mismo orden. Un grupo que no se conoce cuenta como «sin dato». */
export function packGroups(mods: ModpackMod[] | undefined): ModGroup[] {
	const list = mods ?? [];
	const of = (m: ModpackMod) => (GROUPS.includes(m.group) ? m.group : 'unknown');
	return GROUPS.map((group) => ({ group, mods: list.filter((m) => of(m) === group) })).filter((g) => g.mods.length > 0);
}

/** Por qué está en su grupo, en una frase; vacío si no hay nada que contar. */
export function reasonText(m: { why?: string; by?: string[] }): string {
	return m.why && REASONS.includes(m.why) ? t(`mc.pk.why.${m.why}` as MessageKey, { by: (m.by ?? []).join(', ') }) : '';
}
