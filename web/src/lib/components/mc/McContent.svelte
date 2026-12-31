<script lang="ts">
	import Help from '../Help.svelte';
	import ArrowUp from 'phosphor-svelte/lib/ArrowUp';
	import Check from 'phosphor-svelte/lib/Check';
	import FloppyDisk from 'phosphor-svelte/lib/FloppyDisk';
	import Download from 'phosphor-svelte/lib/Download';
	import MagnifyingGlass from 'phosphor-svelte/lib/MagnifyingGlass';
	import WarningCircle from 'phosphor-svelte/lib/WarningCircle';
	import XCircle from 'phosphor-svelte/lib/XCircle';
	import { onDestroy, onMount } from 'svelte';
	import { flip } from 'svelte/animate';
	import { prefersReducedMotion } from 'svelte/motion';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api } from '#lib/api.ts';
	import { t, tContentReason, tFinding, type MessageKey } from '#lib/i18n/index.ts';
	import { auditContent, compatibility, contentKindFor, filterHits, searchLoader } from '#lib/minecraft/compat.ts';
	import { CURSEFORGE_SETTINGS_PATH } from '#lib/minecraft/curseforge.ts';
	import type { AuditFinding, ContentHit, ContentItem, ContentSource, ContentSourceId, ContentUndo, McSoftwareKind, ModpackLeftOut } from '#lib/minecraft/types.ts';
	import { Cooldown } from '#lib/cooldown.svelte.ts';
	import { ApiError, isRateLimited, rateWait } from '#lib/errors.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import ConfirmDialog from '../ConfirmDialog.svelte';
	import Dialog from '../Dialog.svelte';
	import EmptyState from '../EmptyState.svelte';
	import RateLimitNote from '../RateLimitNote.svelte';
	import McContentUpdate from './McContentUpdate.svelte';
	import McContentUpload from './McContentUpload.svelte';
	import McRecipes from './McRecipes.svelte';
	import ModReasons from './ModReasons.svelte';
	import ModIcon from '../sets/ModIcon.svelte';

	let { inst }: { inst: Instance } = $props();
	type View = 'store' | 'recipes' | 'installed' | 'audit';

	const software = $derived(String(inst.variables.software ?? 'paper'));
	const version = $derived(String(inst.variables.mc_version ?? ''));
	const kindOfSoftware = $derived<McSoftwareKind>(['fabric', 'quilt', 'forge', 'neoforge'].includes(software) ? 'mods' : software === 'vanilla' ? 'vanilla' : 'plugins');
	const kind = $derived(contentKindFor(kindOfSoftware));
	const ctx = $derived({ software, mc_version: version, kind: kind ?? ('plugin' as const) });

	// `?vista=revision` la abre directamente (enlace de las alertas).
	let view = $state<View>(page.url.searchParams.get('vista') === 'revision' ? 'audit' : 'store');
	let sources = $state<ContentSource[]>([]);
	let source = $state<ContentSourceId>('modrinth');
	let query = $state('');
	let onlyCompatible = $state(true);
	let hits = $state<ContentHit[]>([]);
	let searching = $state(false);
	let searchError = $state<string | null>(null);
	/** Pausa tras un `429`: mientras dura no se busca (cada intento gasta cupo) y al acabar se busca sola con lo último escrito. */
	const searchWait = new Cooldown(() => {});
	let searchLimited = $state(false);
	/** Sube al pulsar «Reintentar»: la búsqueda lo lee y se vuelve a lanzar aunque no cambie nada más. */
	let retryTick = $state(0);
	/** Pausa del teclado antes de buscar: el cupo es de 30 peticiones por minuto y por persona. */
	const TYPING_PAUSE_MS = 450;
	let keyMissing = $state(false);
	let installed = $state<ContentItem[]>([]);
	let undo = $state<ContentUndo | null>(null);
	let leftOut = $state<ModpackLeftOut[]>([]);
	/** Revisión del servidor; si todavía no la tiene, se calcula aquí con `auditContent`. */
	let serverFindings = $state<AuditFinding[] | null>(null);
	/** Una instalación o baja que el servidor dejó en pausa porque pide confirmación (`409` con código propio). */
	let force = $state<{ open: boolean; hit?: ContentHit; item?: ContentItem; code: string; message: string }>({ open: false, code: '', message: '' });
	let loadError = $state<string | null>(null);
	let busy = $state<Record<string, boolean>>({});
	let removing = $state<{ open: boolean; item: ContentItem | null }>({ open: false, item: null });

	const installedIds = $derived(new Set(installed.map((i) => i.id)));
	const shown = $derived(filterHits(hits, ctx, onlyCompatible));
	const updatable = $derived(installed.filter((i) => i.update_to));
	const findings = $derived(serverFindings ?? auditContent(installed, { software, mc_version: version }));
	const src = $derived(sources.find((s) => s.id === source));
	const running = $derived(inst.state === 'running');

	async function loadInstalled() {
		try {
			const r = await api.mcContentList(inst.id);
			installed = r.items;
			undo = r.undo;
			leftOut = r.left_out ?? [];
			loadError = null;
			loadAudit();
		} catch (e) {
			loadError = errorMessage(e);
		}
	}
	/** La revisión del servidor falló: se enseña la calculada aquí, avisando. */
	let auditError = $state<string | null>(null);
	function loadAudit() {
		api
			.mcContentAudit(inst.id)
			.then((f) => {
				serverFindings = f;
				auditError = null;
			})
			.catch((e) => {
				serverFindings = null;
				auditError = errorMessage(e);
			});
	}
	let sourcesError = $state<string | null>(null);
	function loadSources() {
		api
			.mcContentSources()
			.then((s) => {
				sources = s;
				sourcesError = null;
			})
			.catch((e) => {
				sources = [];
				sourcesError = errorMessage(e);
			});
	}
	onMount(() => {
		loadSources();
		loadInstalled();
	});

	let seq = 0;
	$effect(() => {
		// Dependencias de la búsqueda: se vuelve a lanzar al cambiar cualquiera, con una pausa mientras se escribe.
		const q = query;
		const only = onlyCompatible;
		const s = source;
		retryTick;
		if (!kind) return;
		const mine = ++seq;
		if (searchWait.left > 0) return;
		const timer = setTimeout(async () => {
			searching = true;
			searchError = null;
			keyMissing = false;
			try {
				const r = await api.mcContentSearch({ source: s, q, kind, ...(only ? { mc_version: version, loader: searchLoader(software) } : {}) });
				if (mine === seq) {
					hits = r.hits;
					searchLimited = false;
				}
			} catch (e) {
				if (mine !== seq) return;
				hits = [];
				const code = (e as { code?: string }).code;
				if (code === 'key_missing') keyMissing = true;
				else if (isRateLimited(e)) {
					searchLimited = true;
					searchWait.start(rateWait(e));
				} else searchError = errorMessage(e);
			} finally {
				if (mine === seq) searching = false;
			}
		}, q ? TYPING_PAUSE_MS : 0);
		return () => clearTimeout(timer);
	});
	onDestroy(() => searchWait.stop());

	async function install(h: ContentHit, forced = false) {
		busy[h.id] = true;
		try {
			const r = await api.mcContentInstall(inst.id, { source: h.source, content_id: h.id, ...(forced ? { force: true } : {}) });
			await loadInstalled();
			const deps = r.installed.length - 1;
			toast(deps > 0 ? t('mc.ct.installedDeps', { name: h.name, n: deps }) : t('mc.ct.installedOne', { name: h.name }));
			if (r.restart_required) toast(t('mc.ct.restartNote'));
		} catch (e) {
			// «Es solo de cliente» y «no es para este servidor» se pueden instalar igual si la persona insiste; lo demás se explica.
			if (e instanceof ApiError && (e.code === 'client_only' || e.code === 'wrong_loader')) force = { open: true, hit: h, code: e.code, message: tContentReason(e.message) };
			else toast(errorMessage(e), 'error');
		} finally {
			busy[h.id] = false;
		}
	}
	/** Actualizar pasa por una vista previa con sello (`confirm`): se abre el plan y se aplica desde ahí. */
	let upPlan = $state<{ open: boolean; ids: string[] }>({ open: false, ids: [] });
	function update(ids: string[]) {
		upPlan = { open: true, ids };
	}
	/** El servidor no necesita la vista previa para el arreglo «actualizar» de la revisión: pasa por el mismo plan. */
	async function updated(r: { installed: ContentItem[] }) {
		await loadInstalled();
		toast(t('mc.ct.updated', { n: r.installed.length }));
	}
	async function remove(item: ContentItem, forced = false) {
		try {
			await api.mcContentRemove(inst.id, item.id, item.source, forced);
			await loadInstalled();
			toast(t('mc.ct.removed', { name: item.name }));
		} catch (e) {
			// Otro plugin o mod lo necesita: se dice cuál y se deja quitarlo igualmente.
			if (e instanceof ApiError && e.status === 409 && !forced) force = { open: true, item, code: 'needed', message: tContentReason(e.message) };
			else toast(errorMessage(e), 'error');
		}
	}
	/** El arreglo que propone la revisión del servidor (un botón: instalar, actualizar o quitar). */
	async function fix(f: AuditFinding) {
		const a = f.action;
		if (!a) return;
		const item = installed.find((i) => i.id === a.id && i.source === a.source) ?? installed.find((i) => i.id === a.id);
		if (a.action === 'remove' && item) await remove(item);
		else if (a.action === 'update') await update([a.id]);
		else if (a.action === 'install') {
			busy[a.id] = true;
			try {
				await api.mcContentInstall(inst.id, { source: a.source as ContentSourceId, content_id: a.id });
				await loadInstalled();
			} catch (e) {
				toast(errorMessage(e), 'error');
			} finally {
				busy[a.id] = false;
			}
		}
	}
	async function rollback() {
		busy['undo'] = true;
		try {
			const r = await api.mcContentRollback(inst.id);
			installed = r.items;
			undo = r.undo;
			serverFindings = null;
			toast(t('mc.ct.undone'));
			loadInstalled();
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			busy['undo'] = false;
		}
	}
	const active = (i: ContentItem) => i.enabled !== false;
	/** Desactivar lo que otro necesita (o activar algo que se lleva mal) se puede forzar, preguntando antes. */
	let toggling = $state<{ open: boolean; item: ContentItem | null; enabled: boolean; message: string }>({ open: false, item: null, enabled: false, message: '' });
	async function toggle(item: ContentItem, enabled: boolean, forced = false) {
		busy[item.id] = true;
		try {
			const r = await api.mcContentToggle(inst.id, [{ source: item.source, id: item.id }], enabled, forced);
			await loadInstalled();
			toast(t(enabled ? 'mc.ct.toggledOn' : 'mc.ct.toggledOff', { name: item.name }));
			for (const w of r.warnings ?? []) toast(tContentReason(w));
		} catch (e) {
			// Con el servidor encendido o con otra tarea en marcha no hay nada que forzar: se explica.
			if (e instanceof ApiError && e.status === 409 && !forced && !running) toggling = { open: true, item, enabled, message: tContentReason(e.message) };
			else toast(tContentReason(errorMessage(e)), 'error');
		} finally {
			busy[item.id] = false;
		}
	}
	let saving = $state({ open: false, name: '', busy: false });
	async function saveSet(e: SubmitEvent) {
		e.preventDefault();
		saving.busy = true;
		try {
			const r = await api.mcSetSave(inst.id, saving.name);
			saving.open = false;
			toast(t('sets.saved', { name: r.set.name }));
			if (r.left_out.length) toast(t('sets.leftOut', { n: r.left_out.length, names: shortList(r.left_out.map((x) => x.name)) }));
			await goto(`/perfiles/${r.set.id}`);
		} catch (err) {
			toast(errorMessage(err), 'error');
		} finally {
			saving.busy = false;
		}
	}
	/** Con cientos de mods, el botón nombra los primeros y cuenta el resto. */
	const shortList = (names: string[]) => (names.length > 3 ? `${names.slice(0, 3).join(', ')} ${t('mc.ct.andMore', { n: names.length - 3 })}` : names.join(', '));
	const fmt = (n: number) => (n >= 1e6 ? `${(n / 1e6).toFixed(1).replace('.', ',')} M` : n >= 1e3 ? `${Math.round(n / 1e3)} k` : String(n));
	const reasonText = (h: ContentHit) => {
		const c = compatibility(h, ctx);
		return c.ok ? '' : t(`mc.ct.why.${c.reason}` as MessageKey, { software, version });
	};
	const sideText = (i: ContentItem) => (i.side.server === 'unsupported' ? t('mc.ct.clientOnly') : i.side.client === 'unsupported' ? t('mc.ct.serverOnly') : t('mc.ct.bothSides'));
</script>

{#if !kind}
	<EmptyState title={t('mc.ct.vanillaTitle')} body={t('mc.ct.vanillaBody')}>
		<a class="btn" href="/nuevo/minecraft">{t('mc.ct.newServer')}</a>
	</EmptyState>
{:else}
	<div class="ct">
		<div class="seg" role="tablist" aria-label={t('mc.nav.contenido')}>
			<button class="btn" class:on={view === 'store'} role="tab" aria-selected={view === 'store'} onclick={() => (view = 'store')}>{t('mc.ct.store')}</button>
			<button class="btn" class:on={view === 'recipes'} role="tab" aria-selected={view === 'recipes'} onclick={() => (view = 'recipes')}>{t('mc.ct.recipes')}</button>
			<button class="btn" class:on={view === 'installed'} role="tab" aria-selected={view === 'installed'} onclick={() => (view = 'installed')}>{t('mc.ct.installed')}<span class="mono n">{installed.length}</span>{#if updatable.length}<span class="upd" title={t('mc.ct.updatesN', { n: updatable.length })}>↑{updatable.length}</span>{/if}</button>
			<button class="btn" class:on={view === 'audit'} role="tab" aria-selected={view === 'audit'} onclick={() => (view = 'audit')}>{t('mc.ct.audit')}{#if findings.length}<span class="mono n warn">{findings.length}</span>{/if}</button>
		</div>
		{#if running}<p class="note">{t('mc.ct.restartNote')}</p>{/if}
		{#if can.act(inst, 'files') && !can.modifyOn(inst)}<p class="note" role="note">{t('perm.needModify')}</p>{/if}

		<!-- Siempre montado: cambiar de pestaña no corta una subida en curso. -->
		<div hidden={view !== 'installed'}><McContentUpload {inst} onuploaded={loadInstalled} /></div>

		{#if view === 'store'}
			<div class="store">
				<aside class="filters" aria-label={t('mc.ct.filters')}>
					<div class="field">
						<label for="ct-q">{t('mc.ct.search')}</label>
						<div class="sbox"><MagnifyingGlass size={16} /><input id="ct-q" class="input" type="search" bind:value={query} placeholder={kind === 'plugin' ? t('mc.ct.searchPluginPh') : t('mc.ct.searchModPh')} autocomplete="off" /></div>
					</div>
					<div class="field">
						<label for="ct-src">{t('mc.ct.source')}</label>
						<select id="ct-src" class="input" bind:value={source}>
							{#each sources.length ? sources : [{ id: 'modrinth', name: 'Modrinth', available: true, needs_key: false, key_set: false }] as s (s.id)}
								<option value={s.id}>{s.name}{s.available ? '' : ` (${t('mc.ct.unavailable')})`}</option>
							{/each}
						</select>
					</div>
					<div class="shead">
						<label class="check"><input type="checkbox" bind:checked={onlyCompatible} />{t('mc.ct.onlyCompatible')}</label>
						<Help topic={t('mc.ct.onlyCompatible')}><p>{t('mc.ct.compatHelp', { software, version })}</p><p>{t('mc.ct.poweredBy')}</p></Help>
					</div>

				</aside>

				<div class="results" aria-busy={searching}>
					{#if sourcesError}<p class="note bad" role="alert">{t('mc.fail.sources')} {sourcesError} <button class="btn sm" onclick={loadSources}>{t('common.retry')}</button></p>{/if}
					{#if keyMissing || (src && src.needs_key && !src.key_set)}
						<div class="note warn" role="status"><strong>{t('mc.ct.cfTitle')}</strong> {t('mc.ct.cfBody')} {#if can.machine}<a href={CURSEFORGE_SETTINGS_PATH}>{t('mc.ct.cfAdd')}</a>{:else}{t('mc.ct.cfAskAdmin')}{/if}</div>
					{:else if src && !src.available}
						<div class="note" role="status">{t('mc.ct.sourceUnavailable', { name: src.name })}</div>
					{:else if searchLimited}
						<RateLimitNote left={searchWait.left} total={searchWait.total} onretry={() => ((searchLimited = false), retryTick++)} />
					{:else if searchError}
						<EmptyState tone="error" title={t('mc.ct.searchError')} body={searchError}><button class="btn" onclick={() => retryTick++}>{t('common.retry')}</button></EmptyState>
					{:else if searching && !hits.length}
						<div class="grid">{#each [1, 2, 3, 4] as i (i)}<div class="skeleton" style="height:150px"></div>{/each}</div>
					{:else if !shown.length}
						<EmptyState title={t('mc.ct.noResults')} body={query ? t('mc.ct.noResultsFor', { q: query }) : t('mc.ct.noResultsBody')}>
							{#if onlyCompatible}<button class="btn" onclick={() => (onlyCompatible = false)}>{t('mc.ct.showAll')}</button>{/if}
						</EmptyState>
					{:else}
						<p class="count dim" role="status">{t('mc.ct.found', { n: shown.length })}</p>
						<ul class="grid">
							{#each shown as h (h.id)}
								{@const c = compatibility(h, ctx)}
								{@const have = installedIds.has(h.id)}
								{@const required = h.latest.dependencies.filter((d) => d.kind === 'required')}
								<li class="hit" class:off={!c.ok}>
									<div class="hhead">
										<ModIcon src={h.icon} size={56} />
										<h3>{h.name}</h3>
										<span class="dim mono small">{h.latest.version}</span>
									</div>
									<p class="by dim small">{t('mc.ct.by', { author: h.author })} · <span class="mono">{fmt(h.downloads)}</span> {t('mc.ct.downloads')}</p>
									<p class="sum">{h.summary}</p>
									{#if required.length}
										<p class="deps small"><span class="dim">{t('mc.ct.needs')}</span>{' '}{#each required as d, i (d.id)}{d.name}{#if installedIds.has(d.id)}{' '}<span class="ok">({t('mc.ct.alreadyHave')})</span>{/if}{i < required.length - 1 ? ', ' : ''}{/each}</p>
									{/if}
									<div class="hfoot">
										{#if c.ok}<span class="badge ok"><Check size={13} weight="bold" />{t('mc.ct.compatible')}</span>{:else}<span class="badge bad" title={reasonText(h)}><XCircle size={13} />{reasonText(h)}</span>{/if}
										{#if have}
											<span class="have">{t('mc.ct.installedBadge')}</span>
										{:else}
											<button class="btn sm primary" disabled={!c.ok || !can.modifyOn(inst) || busy[h.id]} title={!c.ok ? reasonText(h) : undefined} onclick={() => install(h)}><Download size={16} />{busy[h.id] ? t('mc.ct.installing') : t('mc.ct.install')}</button>
										{/if}
									</div>
								</li>
							{/each}
						</ul>
					{/if}
				</div>
			</div>
		{:else if view === 'recipes'}
			<McRecipes {inst} {software} />
		{:else if view === 'installed'}
			{#if loadError}
				<EmptyState tone="error" title={t('mc.ct.listError')} body={loadError}><button class="btn" onclick={loadInstalled}>{t('common.retry')}</button></EmptyState>
			{:else if !installed.length}
				<EmptyState title={t('mc.ct.noneTitle')} body={t('mc.ct.noneBody')}><button class="btn primary" onclick={() => (view = 'store')}>{t('mc.ct.goStore')}</button></EmptyState>
			{:else}
				<div class="ihead">
					<p class="muted">{t('mc.ct.installedCount', { n: installed.length })}</p>
					<button class="btn ghost" onclick={() => (saving = { open: true, name: inst.name.slice(0, 60), busy: false })}><FloppyDisk size={16} />{t('mc.ct.saveSet')}</button>
					{#if undo}<button class="btn ghost" disabled={!can.modifyOn(inst) || busy['undo']} onclick={rollback} title={t('mc.ct.undoHelp')}>{t('mc.ct.undo', { what: t(`mc.ct.undo.${undo.action}` as MessageKey), names: shortList(undo.names) })}</button>{/if}
					<button class="btn" disabled={!updatable.length || !can.modifyOn(inst, 'power') || busy['*']} onclick={() => update([])}><ArrowUp size={16} />{updatable.length ? t('mc.ct.updateAll', { n: updatable.length }) : t('mc.ct.allCurrent')}</button>
				</div>
				<!-- svelte-ignore a11y_no_noninteractive_tabindex (una lista con barra propia tiene que poder recorrerse con el teclado) -->
				<ul class="rows" tabindex="0" aria-label={t('mc.ct.installed')}>
					{#each installed as i (i.id)}
						<li class="irow" class:off={!active(i)} animate:flip={{ duration: prefersReducedMotion.current ? 0 : 200 }}>
							<ModIcon src={i.icon} size={48} />
							<div class="iwho">
								<strong>{i.name}{#if !active(i)} <span class="tag">{t('mc.ct.disabledTag')}</span>{/if}</strong>
								<span class="dim small"><span class="mono">{i.version}</span> · {sideText(i)} · <span class="mono">{i.file}</span></span>
							</div>
							<div class="irt">
								{#if i.managed !== false && !i.missing}
									<label class="check onoff"><input type="checkbox" role="switch" aria-label={t('mc.ct.enabledName', { name: i.name })} checked={active(i)} disabled={!can.modifyOn(inst) || busy[i.id]} onclick={(e) => (e.preventDefault(), toggle(i, !active(i)))} /></label>
								{/if}
								{#if i.update_to}<button class="btn sm" disabled={!can.modifyOn(inst, 'power') || busy[i.id]} onclick={() => update([i.id])}><ArrowUp size={14} />{t('mc.ct.updateTo', { v: i.update_to })}</button>{/if}
								<button class="btn sm ghost danger" disabled={!can.modifyOn(inst)} onclick={() => (removing = { open: true, item: i })}>{t('mc.ct.remove')}</button>
							</div>
						</li>
					{/each}
				</ul>
			{/if}
		{:else}
			<p class="muted audit-intro">{t('mc.ct.auditIntro')}</p>
			{#if auditError}<p class="note bad" role="alert">{t('mc.fail.audit')} {auditError} <button class="btn sm" onclick={loadAudit}>{t('common.retry')}</button></p>{/if}
			{#if !findings.length && !auditError}
				<div class="note" role="status"><strong>{t('mc.ct.auditOk')}</strong> {t('mc.ct.auditOkBody', { n: installed.length })}</div>
			{:else}
				<ul class="finds">
					{#each findings as f (f.id)}
						{@const ft = tFinding(f)}
						<li data-sev={f.severity}>
							<div class="fh">{#if f.severity === 'bad'}<XCircle size={18} weight="fill" />{:else}<WarningCircle size={18} weight="fill" />{/if}<strong>{ft.title}</strong></div>
							<p class="muted">{ft.detail}</p>
							{#if ft.fix}<p class="fix"><span class="dim">{t('mc.ov.fix')}</span> {ft.fix}</p>{/if}
							<p class="dim small mono">{f.items.join(' · ')}</p>
							{#if f.action && can.modifyOn(inst)}<button class="btn sm" disabled={busy[f.action.id]} onclick={() => fix(f)}>{t(`mc.ct.fix.${f.action.action}` as MessageKey)}</button>{/if}
						</li>
					{/each}
				</ul>
			{/if}
			{#if leftOut.length}<div class="left"><ModReasons title={t('mc.pk.leftOut', { n: leftOut.length })} help={t('mc.pk.leftOutHelp')} mods={leftOut} /></div>{/if}
		{/if}
	</div>
{/if}

<McContentUpdate {inst} ids={upPlan.ids} bind:open={upPlan.open} onapplied={updated} />

<ConfirmDialog
	bind:open={force.open}
	title={t(`mc.ct.force.${force.code}` as MessageKey, { name: force.hit?.name ?? force.item?.name ?? '' })}
	body={force.message}
	confirmLabel={force.item ? t('mc.ct.removeAnyway') : t('mc.ct.installAnyway')}
	onconfirm={async () => {
		if (force.hit) await install(force.hit, true);
		else if (force.item) await remove(force.item, true);
	}}
/>

<ConfirmDialog
	bind:open={toggling.open}
	title={t(toggling.enabled ? 'mc.ct.enableTitle' : 'mc.ct.disableTitle', { name: toggling.item?.name ?? '' })}
	body={toggling.message}
	confirmLabel={t(toggling.enabled ? 'mc.ct.enableAnyway' : 'mc.ct.disableAnyway')}
	onconfirm={async () => {
		if (toggling.item) await toggle(toggling.item, toggling.enabled, true);
	}}
/>

<Dialog bind:open={saving.open} label={t('mc.ct.saveSet')}>
	<form class="save" onsubmit={saveSet}>
		<h2>{t('mc.ct.saveSet')}</h2>
		<p class="muted">{t('sets.fromServerHelp')}</p>
		<div class="field">
			<label for="ct-set">{t('sets.name')}</label>
			<input id="ct-set" class="input" bind:value={saving.name} maxlength="60" required autocomplete="off" />
		</div>
		<div class="irt end">
			<button type="button" class="btn" onclick={() => (saving.open = false)}>{t('common.cancel')}</button>
			<button type="submit" class="btn primary" disabled={saving.busy || !saving.name.trim()}>{t('sets.save')}</button>
		</div>
	</form>
</Dialog>

<ConfirmDialog
	bind:open={removing.open}
	title={t('mc.ct.removeTitle', { name: removing.item?.name ?? '' })}
	body={t('mc.ct.removeBody')}
	confirmLabel={t('mc.ct.remove')}
	onconfirm={async () => {
		if (removing.item) await remove(removing.item);
	}}
/>

<style>
	/* minmax(0, 1fr) y `anywhere`: un nombre de archivo larguísimo se parte en vez de ensanchar la página. */
	.ct {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 16px;
		min-width: 0;
		overflow-wrap: anywhere;
	}
	.ihead .btn {
		max-width: 100%;
		white-space: normal;
	}
	.seg {
		flex-wrap: wrap;
	}
	.n {
		margin-left: 8px;
		font-size: 12px;
		color: var(--dim);
	}
	.n.warn {
		color: var(--warn-text);
	}
	.upd {
		margin-left: 8px;
		font-size: 12px;
		color: var(--accent-text);
	}
	/* Refero 7745e9ca-72c5-451c-a791-6e4ba6733844 – Intercom «App Store» (patrón): filtros agrupados a la izquierda y rejilla de
	   tarjetas con título, descripción corta y una acción; el vacío («sin resultados») usa texto centrado y una salida. */
	.store {
		display: grid;
		grid-template-columns: 230px minmax(0, 1fr);
		gap: 28px;
		align-items: start;
	}
	@media (max-width: 900px) {
		.store {
			grid-template-columns: minmax(0, 1fr);
		}
	}
	.filters {
		display: grid;
		gap: 14px;
		position: sticky;
		top: 72px;
	}
	@media (max-width: 900px) {
		.filters {
			position: static;
		}
	}
	.sbox {
		position: relative;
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
	.count {
		font-size: 13px;
		margin-bottom: 10px;
	}
	.grid {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
		gap: 12px;
	}
	.hit {
		display: grid;
		align-content: start;
		gap: 6px;
		padding: 16px;
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--card);
		transition: border-color var(--t-card);
	}
	.hit:hover {
		border-color: var(--edge-hover);
	}
	.hit.off {
		background: var(--well);
	}
	.hit.off h3,
	.hit.off .sum {
		color: var(--muted);
	}
	.hhead {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 10px;
	}
	.hhead h3 {
		flex: 1 1 140px;
		min-width: 0;
	}
	h3 {
		font-size: 15px;
	}
	.small {
		font-size: 12.5px;
	}
	.sum {
		font-size: 13.5px;
		color: var(--muted);
		min-height: 40px;
	}
	.deps .ok {
		color: var(--ok);
	}
	.hfoot {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 8px;
		margin-top: 6px;
	}
	.badge {
		display: inline-flex;
		align-items: center;
		gap: 4px;
		font-size: 12.5px;
	}
	.badge.ok {
		color: var(--ok);
	}
	.badge.bad {
		color: var(--bad-text);
		max-width: 60%;
		line-height: 1.3;
	}
	.have {
		font-size: 13px;
		color: var(--muted);
	}
	.ihead {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 12px;
		flex-wrap: wrap;
	}
	.rows {
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		max-height: min(70vh, 720px);
		overflow-y: auto;
	}
	.irow {
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 10px 14px;
		border-bottom: 1px solid var(--rule);
		min-height: 60px;
		flex-wrap: wrap;
	}
	.irow:last-child {
		border-bottom: 0;
	}
	.iwho {
		display: grid;
		flex: 1 1 180px;
		gap: 2px;
		min-width: 0;
	}
	.irow {
		transition: background-color var(--t);
	}
	.irow:hover {
		background: var(--card);
	}
	.irow.off .iwho,
	.irow.off > :global(.mi) {
		filter: grayscale(1);
		opacity: 0.6;
	}
	.tag {
		margin-left: 8px;
		font-size: 12px;
		color: var(--warn-text);
	}
	.onoff {
		justify-content: center;
		min-width: var(--ctl-h);
	}
	.save {
		display: grid;
		gap: 14px;
		padding: 22px;
	}
	.end {
		justify-content: flex-end;
	}
	.iwho strong {
		font-weight: 500;
	}
	.irt {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}
	.audit-intro {
		max-width: 62ch;
	}
	.finds {
		display: grid;
		gap: 10px;
		max-width: 760px;
	}
	.left {
		max-width: 760px;
	}
	.finds li {
		padding: 12px 16px;
		border: 1px solid var(--rule);
		border-left: 3px solid var(--warn-text);
		border-radius: var(--r-ctl);
		background: var(--card);
		display: grid;
		gap: 4px;
	}
	.finds li p.mono {
		max-height: 120px;
		overflow-y: auto;
	}
	.finds li[data-sev='bad'] {
		border-left-color: var(--bad);
	}
	.fh {
		display: flex;
		gap: 8px;
		align-items: center;
	}
	[data-sev='bad'] .fh {
		color: var(--bad-text);
	}
	[data-sev='warn'] .fh {
		color: var(--warn-text);
	}
	.fh strong {
		color: var(--text);
		font-weight: 500;
	}
</style>
