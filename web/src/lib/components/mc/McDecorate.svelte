<script lang="ts">
	import Help from '../Help.svelte';
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { sendImage } from '#lib/images.svelte.ts';
	import { MOTD_COLORS, parseMotd } from '#lib/minecraft/motd.ts';
	import type { McProperties } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import CoverCard from '../CoverCard.svelte';

	/** Cómo se ve el servidor: mensaje con colores, icono, portada y las demás opciones de apariencia. */
	let { inst }: { inst: Instance } = $props();

	const KEYS = ['motd', 'max-players', 'hide-online-players', 'enable-status', 'resource-pack', 'require-resource-pack'];
	let saved = $state<McProperties>({});
	let draft = $state<McProperties>({});
	let busy = $state(false);
	let stamp = $state(0);
	let hasIcon = $state(false);
	let box = $state<HTMLTextAreaElement>();

	const icon = $derived(`/api/instances/${encodeURIComponent(inst.id)}/minecraft/icon`);
	const changed = $derived(KEYS.filter((k) => k in draft && draft[k] !== saved[k]));
	const lines = $derived(parseMotd(draft.motd ?? ''));
	const tooLong = $derived((draft.motd ?? '').split('\n').length > 2);

	onMount(async () => {
		try {
			saved = (await api.mcGetProperties(inst.id)).properties;
			draft = { ...saved };
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
	});

	const set = (k: string, v: string) => (draft = { ...draft, [k]: v });

	/** Mete un código donde está el cursor. */
	function code(c: string) {
		if (!box) return;
		const text = draft.motd ?? '';
		const at = box.selectionStart;
		set('motd', text.slice(0, at) + '§' + c + text.slice(box.selectionEnd));
		queueMicrotask(() => {
			box?.focus();
			box?.setSelectionRange(at + 2, at + 2);
		});
	}

	async function save() {
		busy = true;
		try {
			saved = (await api.mcPutProperties(inst.id, Object.fromEntries(changed.map((k) => [k, draft[k]])))).properties;
			draft = { ...saved };
			toast(t('decor.saved'));
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			busy = false;
		}
	}

	async function upload(file: File | null) {
		busy = true;
		try {
			await sendImage(icon, file);
			stamp++;
			toast(t('decor.saved'));
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			busy = false;
		}
	}

	const STYLES: [string, MessageKey][] = [['l', 'decor.bold'], ['o', 'decor.italic'], ['n', 'decor.underline'], ['m', 'decor.strike'], ['r', 'decor.reset']];
</script>

<section class="deco" aria-labelledby="deco-h">
	<h3 id="deco-h">{t('decor.motd')}</h3>
	<div class="preview" aria-label={t('decor.preview')}>
		{#if hasIcon}<img src="{icon}?v={stamp}" alt="" width="64" height="64" />{:else}<span class="noicon" aria-hidden="true"></span>{/if}
		<div>
			{#each lines as line, i (i)}
				<p>{#each line as p, j (j)}<span style:color={p.color} class:b={p.bold} class:i={p.italic} class:u={p.underline} class:s={p.strike}>{p.text}</span>{/each}</p>
			{/each}
		</div>
	</div>
	<textarea class="input mono" rows="2" bind:this={box} value={draft.motd ?? ''} oninput={(e) => set('motd', e.currentTarget.value)} aria-labelledby="deco-h" disabled={!can.act(inst, 'files')}></textarea>
	{#if tooLong}<p class="err" role="alert">{t('decor.lines')}</p>{/if}
	<div class="tools" role="group" aria-label={t('decor.colors')}>
		{#each Object.entries(MOTD_COLORS) as [c, hex] (c)}
			<button type="button" class="swatch" style:background={hex} title={t('decor.color', { c })} aria-label={t('decor.color', { c })} disabled={!can.act(inst, 'files')} onclick={() => code(c)}></button>
		{/each}
		{#each STYLES as [c, label] (c)}<button type="button" class="chip" disabled={!can.act(inst, 'files')} onclick={() => code(c)}>{t(label)}</button>{/each}
	</div>

	<div class="shead"><h3>{t('decor.icon')}</h3><Help topic={t('decor.icon')} text={t('decor.iconHelp')} /></div>
	<div class="tools">
		<!-- Solo sirve para saber si hay icono. -->
		<img class="sr-only" src="{icon}?v={stamp}" alt="" onload={() => (hasIcon = true)} onerror={() => (hasIcon = false)} />
		<label class="btn sm">
			{t('decor.upload')}
			<input class="sr-only" type="file" accept="image/png,image/jpeg,image/gif" disabled={busy || !can.act(inst, 'files')} onchange={(e) => { const f = e.currentTarget.files?.[0]; e.currentTarget.value = ''; if (f) upload(f); }} />
		</label>
		{#if hasIcon}<button class="btn sm ghost" disabled={busy || !can.act(inst, 'files')} onclick={() => upload(null)}>{t('decor.remove')}</button>{/if}
	</div>

	<h3>{t('decor.more')}</h3>
	<label class="field">{t('decor.maxPlayers')}<input class="input mono" type="number" min="1" value={draft['max-players'] ?? ''} disabled={!can.act(inst, 'files')} oninput={(e) => set('max-players', e.currentTarget.value)} /></label>
	<label class="check"><input type="checkbox" checked={draft['hide-online-players'] === 'true'} disabled={!can.act(inst, 'files')} onchange={(e) => set('hide-online-players', String(e.currentTarget.checked))} />{t('decor.hide')}</label>
	<label class="check"><input type="checkbox" checked={draft['enable-status'] !== 'false'} disabled={!can.act(inst, 'files')} onchange={(e) => set('enable-status', String(e.currentTarget.checked))} />{t('decor.listed')}</label>
	<label class="field">{t('decor.pack')}<input class="input mono" type="url" value={draft['resource-pack'] ?? ''} disabled={!can.act(inst, 'files')} oninput={(e) => set('resource-pack', e.currentTarget.value)} autocomplete="off" /></label>
	<label class="check"><input type="checkbox" checked={draft['require-resource-pack'] === 'true'} disabled={!can.act(inst, 'files')} onchange={(e) => set('require-resource-pack', String(e.currentTarget.checked))} />{t('decor.requirePack')}</label>

	<div><button class="btn primary" disabled={busy || !changed.length || tooLong || !can.act(inst, 'files')} onclick={save}>{t('common.save')}</button></div>
</section>
<CoverCard instance={inst} />

<style>
	.deco {
		display: grid;
		gap: 10px;
		max-width: 720px;
	}
	.preview {
		display: flex;
		gap: 12px;
		align-items: center;
		padding: 10px;
		min-height: 84px;
		background: #1b1b1b;
		color: #aaaaaa;
		border-radius: var(--r-card);
		font-family: var(--mono);
		font-size: 14px;
		overflow-wrap: anywhere;
		white-space: pre-wrap;
	}
	.preview img,
	.noicon {
		width: 64px;
		height: 64px;
		flex: none;
		image-rendering: pixelated;
	}
	.noicon {
		background: #333;
	}
	.b {
		font-weight: 700;
	}
	.i {
		font-style: italic;
	}
	.u {
		text-decoration: underline;
	}
	.s {
		text-decoration: line-through;
	}
	.u.s {
		text-decoration: underline line-through;
	}
	textarea {
		padding: 8px 12px;
		resize: vertical;
	}
	.tools {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
		align-items: center;
	}
	.swatch {
		width: 30px;
		height: 30px;
		border: 2px solid var(--edge);
		border-radius: var(--r-ctl);
		cursor: pointer;
	}
	.check {
		display: flex;
		gap: 10px;
		align-items: center;
		min-height: var(--ctl-h);
	}
</style>
