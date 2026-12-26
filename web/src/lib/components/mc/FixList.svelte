<script lang="ts">
	import { t, tFix, type MessageKey } from '#lib/i18n/index.ts';
	import { localizeFixTitle, localizePhrase } from '#lib/minecraft/actionsText.en.ts';
	import { fixBlock } from '#lib/minecraft/doctor.ts';
	import { oneLine } from '#lib/minecraft/assistant.ts';
	import { runAction } from '#lib/minecraft/runflow.svelte.ts';
	import type { McFix } from '#lib/minecraft/types.ts';
	import { can } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';

	/**
	 * Arreglos propuestos: acciones del catálogo con su comando exacto. «Aplicar» nunca ocurre solo: pasa por la vista previa del servidor y,
	 * si es peligrosa, por la confirmación del comando. Sirve para los del doctor y para los que propone el asistente al explicar un aviso
	 * (el texto de esos viene de un modelo: se pinta siempre como texto plano).
	 */
	let { inst, fixes, label, onchange }: { inst: Instance; fixes: McFix[]; label: string; onchange: () => void } = $props();
	let applying = $state<string | null>(null);
	const who = $derived({ operate: can.operate, admin: can.admin });

	/** El nombre en español de un dato que falta; si no hay, la propia clave. */
	const need = (k: string) => {
		const key = `mc.need.${k}` as MessageKey;
		const l = t(key);
		return l === key ? k : l;
	};
	function blockText(f: McFix): string {
		const b = fixBlock(f, who);
		if (!b) return '';
		if (b.kind === 'viewer') return t('mc.act.viewer');
		if (b.kind === 'admin') return t('mc.act.adminOnly');
		if (b.kind === 'needs') return t('mc.inc.needs', { what: b.keys.map(need).join(', ') });
		return (b.why ? localizePhrase(b.why) : '') || t('mc.action.notNow');
	}
	function fixText(f: McFix) {
		const tr = tFix(f);
		return {
			title: tr.title !== f.title ? tr.title : localizeFixTitle(f.action, f.title),
			detail: tr.detail,
			warning: tr.warning
		};
	}
	async function apply(f: McFix) {
		applying = f.action;
		try {
			if (await runAction(inst.id, f.action, f.params ?? {}, oneLine(fixText(f).title, 120))) onchange();
		} finally {
			applying = null;
		}
	}
</script>

<ul class="fixes" aria-label={label}>
	{#each fixes as f (f.action + JSON.stringify(f.params ?? {}))}
		{@const why = blockText(f)}
		{@const ft = fixText(f)}
		<li>
			<div class="ftxt">
				<strong>{ft.title}</strong>
				{#if ft.detail}<span class="muted">{ft.detail}</span>{/if}
				{#if f.command}<code class="mono">{f.command}</code>{/if}
				{#if ft.warning}<span class="warnt">{ft.warning}</span>{/if}
				{#if why}<span class="dim why">{why}</span>{/if}
			</div>
			<button class="btn sm" disabled={!!why || applying !== null} onclick={() => apply(f)}>{applying === f.action ? t('common.working') : t('mc.inc.apply')}</button>
		</li>
	{/each}
</ul>

<style>
	.fixes {
		display: grid;
		gap: 8px;
	}
	.fixes li {
		display: flex;
		justify-content: space-between;
		align-items: flex-start;
		gap: 12px;
		padding: 10px 12px;
		border: 1px solid var(--rule);
		border-radius: var(--r-ctl);
		background: var(--canvas);
	}
	.ftxt {
		display: grid;
		gap: 3px;
		min-width: 0;
		font-size: 13px;
	}
	.ftxt strong {
		font-weight: 500;
		font-size: 14px;
	}
	.ftxt code {
		font-size: 12px;
		color: var(--text);
		overflow-wrap: anywhere;
	}
	.warnt {
		color: var(--warn-text);
		font-size: 12px;
	}
	.why {
		font-size: 12px;
	}
</style>
