<script lang="ts">
	// Los perfiles de mods de la cuenta. Cada uno es una pila de cartas con los iconos de lo que lleva.
	// Refero 1383e2df-8a27-4b20-868e-40286effd350 (Playdate): sombra de «printed card stack» y color en láminas enteras.
	import FloppyDisk from 'phosphor-svelte/lib/FloppyDisk';
	import Plus from 'phosphor-svelte/lib/Plus';
	import UploadSimple from 'phosphor-svelte/lib/UploadSimple';
	import { onMount } from 'svelte';
	import { flip } from 'svelte/animate';
	import { fly } from 'svelte/transition';
	import { prefersReducedMotion } from 'svelte/motion';
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import Bee from '#lib/components/Bee.svelte';
	import Dialog from '#lib/components/Dialog.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import ImportDialog from '#lib/components/sets/ImportDialog.svelte';
	import McVersionSelect from '#lib/components/mc/McVersionSelect.svelte';
	import ModIcon from '#lib/components/sets/ModIcon.svelte';
	import { hashString } from '#lib/covers.ts';
	import { t } from '#lib/i18n/index.ts';
	import { versionFor } from '#lib/minecraft/reinstall.ts';
	import { MC_TEMPLATE, type ModSet, type SetList } from '#lib/minecraft/types.ts';
	import { keyOf, SET_SOFTWARE } from '#lib/sets.ts';
	import { errorMessage, instances, toast } from '#lib/stores.svelte.ts';

	let data = $state<SetList | null>(null);
	let error = $state('');
	async function load() {
		error = '';
		try {
			data = await api.mcSets();
		} catch (e) {
			error = errorMessage(e);
		}
	}
	onMount(load);

	const HUES = ['honey', 'pollen', 'leaf', 'sky', 'orchid', 'clay'];
	const hue = (s: ModSet) => HUES[hashString(s.id) % HUES.length];
	const ms = $derived(prefersReducedMotion.current ? 0 : 260);
	const count = (s: ModSet) => (s.count === 0 ? t('sets.empty') : s.count === 1 ? t('sets.countOne') : t('sets.count', { n: s.count }));

	let dialog = $state<'' | 'new' | 'server'>('');
	let name = $state('');
	let software = $state('fabric');
	let version = $state<unknown>('');
	let server = $state('');
	let busy = $state(false);
	let formError = $state('');
	const servers = $derived(instances.list.filter((i) => i.template === MC_TEMPLATE && i.variables.software !== 'vanilla'));
	const from = $derived(servers.find((s) => s.id === server) ?? servers[0]);

	/** El archivo elegido o soltado: mientras lo haya, se ve su vista previa. */
	let incoming = $state<File | null>(null);
	let dragging = $state(false);
	let picker: HTMLInputElement | undefined = $state();
	const hasFiles = (e: DragEvent) => !!e.dataTransfer?.types.includes('Files');

	function over(e: DragEvent) {
		if (!hasFiles(e)) return;
		e.preventDefault();
		dragging = !incoming && !dialog;
	}
	function drop(e: DragEvent) {
		if (!hasFiles(e)) return;
		e.preventDefault();
		dragging = false;
		if (!incoming && !dialog) incoming = e.dataTransfer?.files[0] ?? null;
	}

	function show(which: 'new' | 'server') {
		name = '';
		formError = '';
		dialog = which;
		if (which === 'new' && !version) api.mcVersions(software).then((r) => (version ||= versionFor(r.versions, '')), () => {});
	}

	async function create(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		formError = '';
		try {
			if (dialog === 'new') {
				const s = await api.mcSetCreate({ name, software, mc_version: String(version) });
				await goto(`/perfiles/${s.id}`);
			} else if (from) {
				const r = await api.mcSetSave(from.id, name);
				toast(t('sets.saved', { name: r.set.name }));
				if (r.left_out.length) toast(t('sets.leftOut', { n: r.left_out.length, names: r.left_out.slice(0, 3).map((x) => x.name).join(', ') }));
				await goto(`/perfiles/${r.set.id}`);
			}
		} catch (err) {
			formError = errorMessage(err);
		} finally {
			busy = false;
		}
	}
</script>

<svelte:head><title>{t('tab.profiles')} · Colmena</title></svelte:head>

<svelte:window ondragover={over} ondrop={drop} ondragleave={(e) => !e.relatedTarget && (dragging = false)} ondragend={() => (dragging = false)} />

<div class="page profiles" class:drop={dragging}>
	<header>
		<div>
			<h1>{t('tab.profiles')}</h1>
			<p class="muted">{t('sets.lead')}</p>
		</div>
		<div class="acts">
			<button type="button" class="btn" onclick={() => picker?.click()} aria-describedby="import-hint"><UploadSimple size={18} />{t('sets.import')}</button>
			<button type="button" class="btn" onclick={() => show('server')} disabled={!servers.length}><FloppyDisk size={18} />{t('sets.fromServer')}</button>
			<button type="button" class="btn primary" onclick={() => show('new')}><Plus size={18} />{t('sets.new')}</button>
		</div>
		<input
			bind:this={picker}
			type="file"
			accept=".json,.mrpack"
			hidden
			onchange={(e) => {
				incoming = e.currentTarget.files?.[0] ?? null;
				e.currentTarget.value = '';
			}}
		/>
		<span class="drift" aria-hidden="true"><Bee mode="fly" variant="bumble" /></span>
	</header>
	<p class="hint" id="import-hint">{t('sets.importHint')}</p>
	{#if dragging}<div class="dropnote" role="status"><Bee mode="fly" /><strong>{t('sets.importDrop')}</strong></div>{/if}

	{#if error}
		<EmptyState tone="error" title={t('sets.listError')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
	{:else if !data}
		<div class="skeleton" style="height:180px" aria-busy="true"></div>
	{:else if !data.sets.length}
		<div class="void">
			<Bee mode="rest" scale={5} />
			<div>
				<h2>{t('sets.emptyTitle')}</h2>
				<p class="muted">{t('sets.emptyBody')}</p>
				<button type="button" class="btn primary" onclick={() => show('new')}><Plus size={18} />{t('sets.new')}</button>
			</div>
		</div>
	{:else}
		<ul class="stacks">
			{#each data.sets as s, n (s.id)}
				<li animate:flip={{ duration: ms }} in:fly={{ y: ms ? 14 : 0, duration: ms, delay: ms ? Math.min(n, 8) * 45 : 0 }}>
					<a href="/perfiles/{s.id}" data-hue={hue(s)} aria-label={t('sets.open', { name: s.name })}>
						<span class="sheet">
							{#each s.items as item, k (keyOf(item))}<span class="fan" style:--k={k - (s.items.length - 1) / 2}><ModIcon src={item.icon} size={56} /></span>{:else}<Bee mode="rest" scale={3} />{/each}
						</span>
						<span class="who">
							<strong>{s.name}</strong>
							<span class="muted"><span class="mono">{s.software} {s.mc_version}</span> · {count(s)}</span>
						</span>
					</a>
				</li>
			{/each}
		</ul>
		<p class="hint">{t('sets.used', { n: data.sets.length, max: data.max_sets })}</p>
	{/if}
</div>

<ImportDialog bind:file={incoming} />

<Dialog bind:open={() => !!dialog, (v) => !v && (dialog = '')} label={t(dialog === 'server' ? 'sets.fromServer' : 'sets.new')}>
	<form class="box" onsubmit={create}>
		<h2>{t(dialog === 'server' ? 'sets.fromServer' : 'sets.new')}</h2>
		{#if dialog === 'server'}
			<p class="muted">{t('sets.fromServerHelp')}</p>
			<div class="field">
				<label for="ns-server">{t('sets.server')}</label>
				<select id="ns-server" class="input" value={from?.id} onchange={(e) => (server = e.currentTarget.value)}>
					{#each servers as s (s.id)}<option value={s.id}>{s.name} · {s.variables.software} {s.variables.mc_version}</option>{/each}
				</select>
			</div>
		{/if}
		<div class="field">
			<label for="ns-name">{t('sets.name')}</label>
			<input id="ns-name" class="input" bind:value={name} maxlength="60" required autocomplete="off" />
		</div>
		{#if dialog === 'new'}
			<div class="field">
				<label for="ns-sw">{t('sets.software')}</label>
				<select id="ns-sw" class="input" bind:value={software}>
					{#each SET_SOFTWARE as s (s)}<option value={s}>{s}</option>{/each}
				</select>
			</div>
			<div class="field">
				<label for="ns-v">{t('sets.version')}</label>
				<McVersionSelect id="ns-v" {software} bind:value={version} />
			</div>
		{/if}
		{#if formError}<p class="note bad" role="alert">{formError}</p>{/if}
		<div class="row">
			<button type="button" class="btn" onclick={() => (dialog = '')}>{t('common.cancel')}</button>
			<button type="submit" class="btn primary" disabled={busy || !name.trim() || (dialog === 'new' && !version)}>{busy ? t('common.working') : t(dialog === 'server' ? 'sets.save' : 'sets.create')}</button>
		</div>
	</form>
</Dialog>

<style>
	.profiles {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		align-content: start;
		gap: 24px;
	}
	header {
		position: relative;
		display: flex;
		flex-wrap: wrap;
		align-items: flex-end;
		justify-content: space-between;
		gap: 14px;
		padding-bottom: 16px;
		border-bottom: 2px solid var(--rule);
		overflow: hidden;
	}
	.profiles.drop {
		outline: 3px dashed var(--accent);
		outline-offset: -3px;
	}
	.dropnote {
		position: fixed;
		z-index: var(--z-toast);
		left: 50%;
		bottom: calc(16px + var(--bottom-nav-h, 0px) + env(safe-area-inset-bottom));
		translate: -50% 0;
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 12px;
		width: min(420px, calc(100vw - 24px));
		min-height: 84px;
		border-radius: var(--r-card);
		background: var(--accent-fill);
		color: var(--on-accent);
		pointer-events: none;
	}
	.acts {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	.acts .btn {
		max-width: 100%;
		white-space: normal;
	}
	/* Una abeja de fondo, muy discreta: cruza la cabecera despacio. */
	.drift {
		position: absolute;
		z-index: -1;
		bottom: 0;
		left: 0;
		opacity: 0.4;
		pointer-events: none;
	}
	@media (prefers-reduced-motion: no-preference) {
		.drift {
			animation: drift 38s linear infinite;
		}
		@keyframes drift {
			25% {
				transform: translate(22vw, -10px);
			}
			50% {
				transform: translate(44vw, -2px);
			}
			75% {
				transform: translate(66vw, -12px);
			}
			to {
				transform: translate(90vw, 0);
			}
		}
	}
	.profiles header {
		isolation: isolate;
	}
	.stacks {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(min(100%, 300px), 1fr));
		gap: 30px 28px;
		padding: 0 11px 11px 0;
	}
	a {
		display: grid;
		height: 100%;
		border: 2px solid var(--line-dark);
		border-radius: var(--r-card);
		background: var(--card);
		color: var(--text);
		box-shadow:
			rgba(0, 0, 0, 0.498) 5.3px 5.3px 0px 0px,
			rgba(0, 0, 0, 0.25) 10.7px 10.7px 0px 0px;
		transition:
			transform 0.15s ease-out,
			box-shadow 0.15s ease-out;
	}
	a:hover {
		text-decoration: none;
		transform: translate(-3px, -3px);
		box-shadow:
			rgba(0, 0, 0, 0.498) 8px 8px 0px 0px,
			rgba(0, 0, 0, 0.25) 16px 16px 0px 0px;
	}
	a:active {
		transform: translate(2px, 2px);
	}
	.sheet {
		display: flex;
		justify-content: center;
		align-items: center;
		min-height: 118px;
		padding: 16px;
		overflow: hidden;
		border-radius: 6px 6px 0 0;
		background: color-mix(in srgb, var(--hue) 34%, var(--card));
	}
	.fan {
		margin-inline: -8px;
		transform: rotate(calc(var(--k) * 6deg)) translateY(calc(var(--k) * var(--k) * 2px));
		filter: drop-shadow(0 3px 0 rgb(0 0 0 / 0.3));
		transition: transform 0.2s ease-out;
	}
	a:hover .fan,
	a:focus-visible .fan {
		transform: translate(calc(var(--k) * 9px), -4px) rotate(calc(var(--k) * 10deg));
	}
	.who {
		display: grid;
		gap: 2px;
		padding: 12px 16px 14px;
		overflow-wrap: anywhere;
		font-size: 14px;
	}
	.who strong {
		font-family: var(--display);
		font-weight: 400;
		font-size: 24px;
		line-height: 1.1;
	}
	.void {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 24px;
		padding: 40px 0;
	}
	.void > div {
		display: grid;
		justify-items: start;
		gap: 10px;
		max-width: 46ch;
	}
	.box {
		display: grid;
		gap: 14px;
		padding: 22px;
	}
	.row {
		display: flex;
		justify-content: flex-end;
		gap: 8px;
	}
</style>
