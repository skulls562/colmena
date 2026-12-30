<script lang="ts">
	// Con quién se comparte un servidor. Solo lo ve y lo cambia su dueño.
	import { api, ApiError } from '#lib/api.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { CAPS, hasCap, toggleCap } from '#lib/perms.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { AdminProof, Cap, Instance, Share, ShareBody } from '#lib/types.ts';
	import FormDialog from './FormDialog.svelte';
	import Help from './Help.svelte';
	import ProofAsk from './ProofAsk.svelte';

	let { instance }: { instance: Instance } = $props();
	const id = $derived(instance.id);
	const area = (c: Cap) => t(`area.${c}` as MessageKey);
	const levels = (['viewer', 'operator'] as const).map((v) => ({ value: v, label: t(`share.level.${v}`) }));

	let list = $state<Share[] | null>(null);
	let error = $state('');
	let open = $state(false);
	let editing = $state<Share | null>(null);
	let areas = $state<Cap[]>([]);
	let proof = $state<ReturnType<typeof ProofAsk>>();

	async function load(of: string) {
		error = '';
		try {
			const next = await api.listShares(of);
			if (of === id) list = next;
		} catch (e) {
			error = errorMessage(e);
		}
	}
	$effect(() => {
		list = null;
		load(id);
	});

	function edit(s: Share | null) {
		editing = s;
		areas = s ? [...s.areas] : ['view', 'power', 'console', 'players'];
		open = true;
	}
	async function remove(s: Share) {
		try {
			await api.deleteShare(id, s.user_id);
			toast(t('share.removed', { name: s.username }));
		} catch (e) {
			toast(errorMessage(e), 'error');
		}
		await load(id);
	}
	async function save(b: ShareBody) {
		list = await api.putShare(id, b);
		toast(t('share.saved', { name: b.username }));
	}
	/** El servidor llama a la prueba `password` y `code`; el diálogo, `admin_*`. */
	async function saveWith(b: ShareBody, p: AdminProof) {
		try {
			await save({ ...b, password: p.admin_password, ...(p.admin_code ? { code: p.admin_code } : {}) });
		} catch (e) {
			if (e instanceof ApiError && (e.field === 'password' || e.field === 'code')) throw new ApiError(e.status, e.message, e.code, `admin_${e.field}`, e.body, e.retryAfter);
			throw e;
		}
	}
</script>

<section class="card box" aria-labelledby="sh-h">
	<div class="shead"><h2 id="sh-h">{t('share.title')}</h2><Help topic={t('share.title')} text={t('share.help')} /></div>
	{#if error}
		<p class="err" role="alert">{error}</p>
	{:else if !list}
		<div class="skeleton" style="height:44px" aria-busy="true"></div>
	{:else if !list.length}
		<p class="muted">{t('share.none')}</p>
	{:else}
		<ul>
			{#each list as s (s.user_id)}
				<li>
					<div>
						<strong class="mono">{s.username}</strong>
						<p class="muted">{t(`share.level.${s.level}`)}{#if s.modify}, {t('share.modifyShort')}{/if} · {CAPS.filter((c) => hasCap({ caps: s.areas }, c)).map(area).join(', ')}</p>
					</div>
					<span class="acts">
						<button class="btn sm ghost" onclick={() => edit(s)} aria-label={t('share.editOf', { name: s.username })}>{t('share.edit')}</button>
						<button class="btn sm danger" onclick={() => remove(s)} aria-label={t('share.removeOf', { name: s.username })}>{t('share.remove')}</button>
					</span>
				</li>
			{/each}
		</ul>
	{/if}
	<div><button class="btn" onclick={() => edit(null)}>{t('share.add')}</button></div>
</section>

<FormDialog
	bind:open
	title={editing ? t('share.editOf', { name: editing.username }) : t('share.add')}
	lead={editing ? '' : t('share.addLead')}
	fields={[
		...(editing ? [] : [{ key: 'username', label: t('auth.userOrEmail'), mono: true, autocomplete: 'off' }]),
		{ key: 'level', label: t('share.level'), type: 'select', value: editing?.level ?? 'operator', options: levels },
		{ key: 'modify', label: t('share.modify'), type: 'checkbox', value: editing?.modify ?? false, hint: t('share.modifyHelp') }
	]}
	submitLabel={t(editing ? 'common.save' : 'share.submit')}
	validate={(v) => ({
		...(editing || String(v.username).trim() ? {} : { username: t('share.whoEmpty') }),
		...(areas.length ? {} : { areas: 'x' })
	})}
	onsubmit={async (v) => {
		const modify = !!v.modify;
		const b: ShareBody = {
			username: editing?.username ?? String(v.username).trim().toLowerCase(),
			// Cambiar archivos pide verlos y poder manejar el servidor: se marcan solos en vez de fallar.
			areas: modify ? toggleCap(areas, 'files', true) : $state.snapshot(areas),
			level: modify ? 'operator' : (v.level as Share['level']),
			...(modify ? { modify } : {})
		};
		if (!modify && !b.areas.includes('files')) return save(b);
		await proof?.ask({
			title: t('share.proofTitle', { name: b.username }),
			lead: t(modify ? 'share.proofModify' : 'share.proofFiles', { name: b.username }),
			label: t('share.submit'),
			run: (p) => saveWith(b, p)
		});
	}}
>
	{#snippet children()}
		<fieldset class="areas">
			<legend>{t('share.areas')}</legend>
			{#each CAPS as c (c)}
				<label class="check"><input type="checkbox" checked={areas.includes(c)} onchange={(e) => (areas = toggleCap(areas, c, e.currentTarget.checked))} />{area(c)}</label>
			{/each}
			{#if !areas.length}<p class="err">{t('share.areasEmpty')}</p>{/if}
			<p class="hint">{t('share.areasNote')}</p>
		</fieldset>
	{/snippet}
</FormDialog>
<ProofAsk bind:this={proof} />

<style>
	.box {
		max-width: 720px;
		margin-top: 16px;
		padding: 16px;
		display: grid;
		gap: 10px;
	}
	li {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 8px 16px;
		flex-wrap: wrap;
		padding: 10px 0;
		border-top: 1px solid var(--rule);
		overflow-wrap: anywhere;
	}
	li p {
		font-size: 13px;
	}
	.acts {
		display: flex;
		gap: 8px;
	}
	.areas {
		display: flex;
		flex-wrap: wrap;
		gap: 6px 16px;
		min-width: 0;
		margin: 0;
		padding: 0;
		border: 0;
		font-size: 14px;
	}
	.areas p {
		flex-basis: 100%;
	}
	legend {
		margin-bottom: 8px;
		padding: 0;
	}
</style>
