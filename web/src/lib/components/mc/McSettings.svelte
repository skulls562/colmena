<script lang="ts">
	import LockSimple from 'phosphor-svelte/lib/LockSimple';
	import MagnifyingGlass from 'phosphor-svelte/lib/MagnifyingGlass';
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { ApiError } from '#lib/errors.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { changedKeys, defsFor, draftErrors, GROUP_ORDER, restartKeys, rowsFor, defFor, type PropRow } from '#lib/minecraft/properties.ts';
	import type { McProperties, McSettingDef } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import EmptyState from '../EmptyState.svelte';
	import SettingsTab from '../SettingsTab.svelte';
	import McStaging from './McStaging.svelte';
	import McUpdates from './McUpdates.svelte';
	import McDecorate from './McDecorate.svelte';
	import Help from '../Help.svelte';
	import { page } from '$app/state';

	let { inst }: { inst: Instance } = $props();

	let saved = $state<McProperties | null>(null);
	let settings = $state<McSettingDef[] | undefined>(undefined);
	let draft = $state<McProperties>({});
	/** «instance» es lo genérico de toda instancia (nombre, puerto, memoria, reinicio y eliminar), que de otro modo no se alcanza desde la vista de Minecraft. */
	let mode = $state<'simple' | 'decor' | 'advanced' | 'updates' | 'staging' | 'instance'>(page.url.searchParams.get('modo') === 'decorar' ? 'decor' : 'simple');
	let query = $state('');
	let error = $state<string | null>(null);
	let saving = $state(false);
	let pendingRestart = $state<string[]>([]);
	/** Lo que el servidor rechazó, por clave (`field: properties.<clave>`): sale junto al ajuste y no solo en un aviso. */
	let serverErrs = $state<Record<string, string>>({});

	async function load() {
		try {
			const r = await api.mcGetProperties(inst.id);
			settings = r.settings;
			saved = r.properties;
			draft = { ...saved };
			error = null;
		} catch (e) {
			error = errorMessage(e);
		}
	}
	onMount(load);

	const defs = $derived(defsFor(settings, String(inst.variables?.mc_version ?? '')));
	const rows = $derived(rowsFor(draft, mode === 'advanced' ? 'advanced' : 'simple', mode === 'advanced' ? query : '', defs));
	const changed = $derived(saved ? changedKeys(saved, draft, defs) : []);
	const errs = $derived(saved ? draftErrors(saved, draft, defs) : {});
	const needRestart = $derived(restartKeys(changed, defs));
	const grouped = $derived(
		GROUP_ORDER.map((g) => ({ g, rows: rows.filter((r) => r.def.group === g) })).filter((x) => x.rows.length)
	);
	/** Color de cada grupo, de la misma paleta que los botones. */
		const TONES = ['var(--c-green)', 'var(--c-blue)', 'var(--c-amber)', 'var(--c-red)'];
		const editable = $derived(can.act(inst, 'files') && inst.install.status === 'ready');

	function set(key: string, value: string) {
		draft = { ...draft, [key]: value };
		if (serverErrs[key]) serverErrs = Object.fromEntries(Object.entries(serverErrs).filter(([k]) => k !== key));
	}
	function revert(key: string) {
		if (saved) draft = { ...draft, [key]: saved[key] ?? defFor(key, '', defs).default };
	}
	async function save() {
		if (!saved || saving || Object.keys(errs).length) return;
		saving = true;
		serverErrs = {};
		try {
			const body = Object.fromEntries(changed.map((k) => [k, draft[k]]));
			const r = await api.mcPutProperties(inst.id, body);
			saved = { ...r.properties };
			draft = { ...r.properties };
			pendingRestart = r.restart_required ?? [];
			toast(t('mc.set.saved'));
		} catch (e) {
			const key = e instanceof ApiError && e.field.startsWith('properties.') ? e.field.slice('properties.'.length) : '';
			if (key) serverErrs = { [key]: e instanceof ApiError ? e.message : '' };
			toast(key ? t('mc.set.serverRejected', { key }) : errorMessage(e), 'error');
		} finally {
			saving = false;
		}
	}
	const errText = (k: string) => (errs[k] ? t(`mc.set.err.${errs[k]}` as MessageKey) : (serverErrs[k] ?? ''));
	const optText = (key: string, v: string) => {
		const k = `mc.opt.${v}`;
		const l = t(k as MessageKey);
		return l === k ? v : l;
	};
</script>

{#if mode === 'decor'}
	<div class="set">
		<div class="top">{@render modes()}</div>
		<McDecorate {inst} />
	</div>
{:else if mode === 'instance'}
	<div class="set">
		<div class="top">{@render modes()}</div>
		{#key inst.id}<SettingsTab instance={inst} />{/key}
	</div>
{:else if mode === 'updates'}
	<div class="set">
		<div class="top">{@render modes()}</div>
		<McUpdates {inst} />
	</div>
{:else if mode === 'staging'}
	<div class="set">
		<div class="top">{@render modes()}</div>
		<McStaging {inst} />
	</div>
{:else if error && !saved}
	<EmptyState tone="error" title={t('mc.set.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !saved}
	<div class="skeleton" style="height:320px"></div>
{:else}
	<div class="set">
		<div class="top">
			{@render modes()}
			{#if mode === 'advanced'}
				<div class="sbox"><MagnifyingGlass size={16} /><input class="input" type="search" bind:value={query} placeholder={t('mc.set.search')} aria-label={t('mc.set.search')} autocomplete="off" /></div>
			{/if}
		</div>
		{#if !can.act(inst, 'files')}<p class="note">{t('mc.set.viewerNote')}</p>{/if}
		{#if pendingRestart.length && changed.length === 0}
			<p class="note warn" role="status">{t('mc.set.restartPending', { keys: pendingRestart.join(', ') })}</p>
		{/if}

		{#if !rows.length}
			<EmptyState title={t('mc.set.noMatch')} body={t('console.noMatch')}><button class="btn" onclick={() => (query = '')}>{t('mc.set.clear')}</button></EmptyState>
		{:else}
			{#each grouped as grp, gi (grp.g)}
					{#if mode === 'advanced'}
						<!-- En avanzado los grupos van plegados; buscando, o con cambios o errores dentro, se abren solos. -->
						<details class="group" style:--tone={TONES[gi % TONES.length]} open={gi === 0 || !!query.trim() || grp.rows.some((r) => changed.includes(r.def.key) || errText(r.def.key))}>
							<summary><h3>{t(`mc.set.group.${grp.g}` as MessageKey)}</h3><span class="mono dim">{grp.rows.length}</span></summary>
							<ul class="rows">
								{#each grp.rows as r (r.def.key)}{@render row(r)}{/each}
							</ul>
						</details>
					{:else}
						<section class="group" style:--tone={TONES[gi % TONES.length]} aria-labelledby="g-{grp.g}">
							{#if grouped.length > 1}<h3 id="g-{grp.g}">{t(`mc.set.group.${grp.g}` as MessageKey)}</h3>{/if}
							<ul class="rows">
								{#each grp.rows as r (r.def.key)}{@render row(r)}{/each}
							</ul>
						</section>
					{/if}
				{/each}
		{/if}
	</div>

	{#if changed.length}
		<div class="savebar" role="region" aria-label={t('mc.set.pending')}>
			<div>
				<strong>{t('mc.set.changes', { n: changed.length })}</strong>
				{#if needRestart.length && inst.state === 'running'}<span class="warnt">{t('mc.set.needsRestart', { n: needRestart.length })}</span>{/if}
			</div>
			<div class="sbtns">
				<button class="btn" disabled={saving} onclick={() => (draft = { ...saved! })}>{t('mc.set.undo')}</button>
				<button class="btn primary" disabled={saving || Object.keys(errs).length > 0} onclick={save}>{saving ? t('common.saving') : t('common.save')}</button>
			</div>
		</div>
	{/if}
{/if}

{#snippet modes()}
	<div class="seg" role="group" aria-label={t('mc.set.mode')}>
		<button class="btn" class:on={mode === 'simple'} aria-pressed={mode === 'simple'} onclick={() => (mode = 'simple')}>{t('mc.set.simple')}</button>
		<button class="btn" class:on={mode === 'decor'} aria-pressed={mode === 'decor'} onclick={() => (mode = 'decor')}>{t('decor.tab')}</button>
		<button class="btn" class:on={mode === 'advanced'} aria-pressed={mode === 'advanced'} onclick={() => (mode = 'advanced')}>{t('mc.set.advanced')}</button>
		<button class="btn" class:on={mode === 'updates'} aria-pressed={mode === 'updates'} onclick={() => (mode = 'updates')}>{t('mc.set.updates')}</button>
		<button class="btn" class:on={mode === 'staging'} aria-pressed={mode === 'staging'} onclick={() => (mode = 'staging')}>{t('mc.set.staging')}</button>
		<button class="btn" class:on={mode === 'instance'} aria-pressed={mode === 'instance'} onclick={() => (mode = 'instance')}>{t('mc.set.instance')}</button>
	</div>
	{#if mode === 'simple' || mode === 'advanced' || mode === 'instance'}
		<Help topic={t(`mc.set.${mode}` as MessageKey)} text={t(`mc.set.${mode}Help` as MessageKey)} />
	{/if}
{/snippet}

{#snippet row(r: PropRow)}
	{@const k = r.def.key}
	{@const id = `p-${k.replace(/[^a-z0-9]/gi, '-')}`}
	<li class="prow" class:chg={changed.includes(k)}>
		<div class="ptxt">
			<div class="shead">
				<label for={id}>{r.def.label}</label>
				<Help topic={r.def.label}>
					{#if r.def.help}<p>{r.def.help}</p>{/if}
					{#if r.def.locked}<p>{r.def.lockedReason || t('mc.set.lockedHelp')}</p>{/if}
					<p class="mono dim">{k}</p>
				</Help>
				{#if r.def.restart}<span class="rst">{t('mc.set.restart')}</span>{/if}
			</div>
			{#if k === 'online-mode' && draft[k] === 'false'}<p class="warnt">{t('mc.set.offlineRisk')}</p>{/if}
			{#if errText(k)}<p class="err" id="{id}-e" role="alert">{errText(k)}</p>{/if}
		</div>
		<div class="pin">
			{#if r.def.locked}
				<span class="locked" title={r.def.lockedReason || t('mc.set.lockedHelp')}><LockSimple size={14} /><span class="mono">{r.def.key.includes('password') ? '••••••••' : r.value}</span></span>
			{:else if r.def.type === 'bool'}
				<label class="tgl"><input {id} type="checkbox" checked={draft[k] === 'true'} disabled={!editable} onchange={(e) => set(k, String(e.currentTarget.checked))} /></label>
			{:else if r.def.type === 'enum'}
				<select {id} class="input" value={draft[k]} disabled={!editable} onchange={(e) => set(k, e.currentTarget.value)}>
					{#each r.def.options ?? [] as o (o)}<option value={o}>{optText(k, o)}</option>{/each}
				</select>
			{:else if r.def.type === 'int'}
				<input {id} class="input mono" type="number" inputmode="numeric" value={draft[k]} disabled={!editable} aria-invalid={errText(k) ? 'true' : undefined} aria-describedby={errText(k) ? `${id}-e` : undefined} oninput={(e) => set(k, e.currentTarget.value)} />
			{:else}
				<input {id} class="input" value={draft[k]} disabled={!editable} aria-invalid={errText(k) ? 'true' : undefined} aria-describedby={errText(k) ? `${id}-e` : undefined} oninput={(e) => set(k, e.currentTarget.value)} autocomplete="off" />
			{/if}
			{#if changed.includes(k)}<button class="btn sm ghost" onclick={() => revert(k)}>{t('mc.set.revert')}</button>{/if}
		</div>
	</li>
{/snippet}

<style>
	.set {
		display: grid;
		gap: 14px;
		max-width: 860px;
		padding-bottom: 72px;
	}
	.top {
		display: flex;
		gap: 12px;
		flex-wrap: wrap;
		align-items: center;
	}
	/* En el móvil, los seis modos en tres columnas en vez de en filas desiguales. */
	@media (max-width: 640px) {
		.top .seg {
			display: grid;
			grid-template-columns: repeat(3, minmax(0, 1fr));
			width: 100%;
		}
		.top .seg .btn {
			padding-inline: 4px;
			min-width: 0;
			font-size: 15px;
		}
	}
	.sbox {
		position: relative;
		flex: 1 1 220px;
		display: grid;
	}
	.sbox :global(svg) {
		position: absolute;
		left: 10px;
		top: 50%;
		transform: translateY(-50%);
		color: var(--dim);
	}
	.sbox .input {
		padding-left: 34px;
	}
	.group h3 {
		font-size: 13px;
		font-weight: 500;
		color: var(--muted);
		margin: 8px 0 8px;
	}
	.group summary {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 10px;
		min-height: 44px;
		padding: 0 14px;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--card);
		cursor: pointer;
	}
	.group summary h3 {
		margin: 0;
	}
	.group[open] summary {
		margin-bottom: 6px;
	}
	.rows {
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		overflow: hidden;
	}
	.prow {
		display: grid;
		grid-template-columns: minmax(0, 1fr) minmax(150px, 240px);
		gap: 16px;
		align-items: center;
		padding: 8px 14px;
		border-bottom: 1px solid var(--rule);
	}
	.prow:last-child {
		border-bottom: 0;
	}
	.prow.chg {
		background: color-mix(in srgb, var(--accent) 6%, transparent);
		box-shadow: inset 2px 0 0 var(--accent);
	}
	@media (max-width: 640px) {
		.prow {
			grid-template-columns: minmax(0, 1fr) auto;
			gap: 8px;
		}
		.pin .input {
			max-width: 150px;
		}
	}
	.ptxt {
		display: grid;
		gap: 2px;
	}
	.ptxt label {
		font-size: 14px;
		font-weight: 500;
	}
	.rst {
		justify-self: start;
		font-size: 11.5px;
		color: var(--warn-text);
		border: 1px solid color-mix(in srgb, var(--warn-text) 35%, transparent);
		border-radius: 4px;
		padding: 0 6px;
		}
		.pin {
		display: flex;
		align-items: center;
		justify-content: flex-end;
		gap: 8px;
	}
	.pin .input {
		min-width: 0;
	}
	.tgl {
		display: inline-grid;
		place-items: center;
		min-width: var(--ctl-h);
		min-height: var(--ctl-h);
		cursor: pointer;
	}
	.locked {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		color: var(--dim);
		font-size: 13px;
	}
	.savebar {
		position: sticky;
		bottom: 12px;
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
		flex-wrap: wrap;
		max-width: 860px;
		padding: 12px 16px;
		border: 1px solid var(--edge);
		border-radius: var(--r-card);
		background: color-mix(in srgb, var(--canvas) 92%, transparent);
		backdrop-filter: blur(10px);
		box-shadow: var(--shadow-card);
		z-index: 5;
	}
	.savebar strong {
		font-weight: 500;
		margin-right: 12px;
	}
	.warnt {
		font-size: 13px;
		color: var(--warn-text);
	}
	.sbtns {
		display: flex;
		gap: 8px;
	}
/* Título y borde de cada grupo con su color. */
.group h3 {
	border-left: 4px solid var(--tone);
	padding-left: 8px;
}
.group .rows {
	border-top: 3px solid var(--tone);
}
</style>
