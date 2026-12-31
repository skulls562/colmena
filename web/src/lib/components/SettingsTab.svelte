<script lang="ts">
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import { parseTags } from '#lib/format.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { can, errorMessage, instances, templates, toast, upsertInstance } from '#lib/stores.svelte.ts';
	import type { Instance, PatchInstanceBody } from '#lib/types.ts';
	import { coerceVariables, validateVariable } from '#lib/variables.ts';
	import { MC_TEMPLATE } from '#lib/minecraft/types.ts';
	import { BackupFailed, backupAndWait, reinstallChange, reinstallPatch, softwareName, type ReinstallChange } from '#lib/minecraft/reinstall.ts';
	import { taskPercent } from '#lib/tasks.ts';
	import Help from './Help.svelte';
	import McReinstallDialog from './mc/McReinstallDialog.svelte';
	import PlayitCard from './PlayitCard.svelte';
	import FolderCard from './FolderCard.svelte';
	import ShareCard from './ShareCard.svelte';
	import AdminAudit from './admin/AdminAudit.svelte';
	import CoverCard from './CoverCard.svelte';
	import ConfirmDialog from './ConfirmDialog.svelte';
	import VariableField from './VariableField.svelte';

	let { instance }: { instance: Instance } = $props();

	// El padre remonta este componente al cambiar de instancia; los campos arrancan con los valores actuales.
	/* svelte-ignore state_referenced_locally */
	const init = {
		name: instance.name,
		tags: instance.tags.join(', '),
		ports: Object.fromEntries(instance.ports.map((p) => [p.key, p.port])) as Record<string, number>,
		ram: instance.limits.ram_mb,
		cpu: instance.limits.cpu_percent,
		autostart: instance.autostart,
		restart: { ...instance.restart },
		vars: { ...instance.variables } as Record<string, unknown>
	};
	let advanced = $state(false);
	let q = $state('');
	let name = $state(init.name);
	let tags = $state(init.tags);
	let ports = $state<Record<string, number>>({ ...init.ports });
	let ram = $state(init.ram);
	let cpu = $state(init.cpu);
	let autostart = $state(init.autostart);
	let restart = $state({ ...init.restart });
	let vars = $state<Record<string, unknown>>({ ...init.vars });
	let saving = $state(false);
	let showErrors = $state(false);
	let error = $state<string | null>(null);
	let askDelete = $state(false);

	const tpl = $derived(templates.list.find((x) => x.id === instance.template));
	/** Las que cambian el programa que se ejecuta solo las toca quien administra el equipo. */
	const fields = $derived((tpl?.variables ?? []).filter((v) => !v.trusted || can.machine));
	const stopped = $derived(instance.state === 'stopped');
	let auditOpen = $state(false);
	const editable = $derived(can.owns(instance));
	const locked = $derived(!stopped || !editable); // puertos, límites y variables exigen la instancia apagada

	const nameErr = $derived(name.trim().length < 1 ? t('settings.nameShort') : null);
	const portErr = (p: number) => (!Number.isInteger(p) || p < 1024 || p > 65535 ? t('settings.portRange') : null);
	const ramErr = $derived(!Number.isInteger(ram) || ram < 0 || (ram > 0 && ram < 64) ? t('settings.ramMin') : null);
	const cpuErr = $derived(!Number.isInteger(cpu) || cpu < 0 || cpu > 100 ? t('settings.cpuRange') : null);
	const varErrs = $derived((tpl?.variables ?? []).filter((v) => validateVariable(v, vars[v.key])));
	const anyError = $derived(
		!!nameErr || Object.values(ports).some((p) => portErr(p)) || !!ramErr || !!cpuErr || varErrs.length > 0
	);

	const patch = $derived.by<PatchInstanceBody>(() => {
		const b: PatchInstanceBody = {};
		if (name.trim() !== instance.name) b.name = name.trim();
		if (parseTags(tags).join() !== instance.tags.join()) b.tags = parseTags(tags);
		if (autostart !== instance.autostart) b.autostart = autostart;
		if (stopped && editable) {
			const changedPorts = Object.fromEntries(Object.entries(ports).filter(([k, v]) => v !== init.ports[k]));
			if (Object.keys(changedPorts).length) b.ports = changedPorts;
			if (ram !== instance.limits.ram_mb || cpu !== instance.limits.cpu_percent) b.limits = { ram_mb: ram, cpu_percent: cpu };
			if (JSON.stringify(restart) !== JSON.stringify(instance.restart)) b.restart = { ...restart };
			if (tpl) {
				const now = coerceVariables(tpl, vars);
				const changed = Object.fromEntries(Object.entries(now).filter(([k, v]) => v !== instance.variables[k]));
				if (Object.keys(changed).length) b.variables = changed;
			}
		}
		return b;
	});
	const dirty = $derived(Object.keys(patch).length > 0);

	type Entry = { id: string; label: string; help: string; advanced: boolean };
	const entries = $derived<Entry[]>([
		{ id: 'name', label: t('settings.name'), help: t('settings.nameHelp'), advanced: false },
		{ id: 'tags', label: t('settings.tags'), help: t('settings.tagsHelp'), advanced: false },
		...(tpl?.variables ?? []).map((v) => ({ id: `var:${v.key}`, label: v.label, help: v.description, advanced: !v.required })),
		...instance.ports.map((p) => ({ id: `port:${p.key}`, label: p.label, help: t('settings.portHelp'), advanced: true })),
		{ id: 'ram', label: t('settings.ram'), help: t('settings.ramHelp'), advanced: true },
		{ id: 'cpu', label: t('settings.cpu'), help: t('settings.cpuHelp'), advanced: true },
		{ id: 'restart', label: t('settings.restart'), help: t('settings.restartHelp'), advanced: true },
		{ id: 'autostart', label: t('settings.autostart'), help: t('settings.autostartHelp'), advanced: true }
	]);
	const norm = (s: string) => s.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase();
	// Con búsqueda activa se ignora simple/avanzado: encontrar siempre gana.
	const visible = $derived(
		new Set(entries.filter((e) => (q.trim() ? norm(`${e.label} ${e.help}`).includes(norm(q.trim())) : advanced || !e.advanced)).map((e) => e.id))
	);
	const show = (id: string) => visible.has(id);
	const wideGrid = $derived(advanced || q.trim() !== '');
	const lockHint = $derived(!editable ? t('settings.adminOnly') : !stopped ? t(instance.template === MC_TEMPLATE ? 'mc.re.stopFirst' : 'settings.stopFirst') : '');

	// Cambiar el software o la versión del juego se confirma y reinstala solo; lo demás se guarda sin más.
	let change = $state<ReinstallChange | null>(null);
	let askReinstall = $state(false);
	let askAgain = $state(false);
	let progress = $state('');
	/** Se guardó el cambio pero no llegó a pedirse la instalación: queda un botón para pedirla. */
	let pendingInstall = $state(false);

	async function save(e: Event) {
		e.preventDefault();
		showErrors = true;
		if (anyError || !dirty || saving) return;
		saving = true;
		error = null;
		try {
			if (instance.template === MC_TEMPLATE && (patch.variables?.software !== undefined || patch.variables?.mc_version !== undefined)) {
				const installed = await api.mcOverview(instance.id).then((o) => o.software.mc_version, () => '');
				change = reinstallChange(instance, patch, installed);
				if (change) {
					askReinstall = true;
					return;
				}
			}
			await store(patch);
			toast(t('settings.saved'));
		} catch (err) {
			error = errorMessage(err);
		} finally {
			saving = false;
		}
	}

	async function store(body: PatchInstanceBody) {
		upsertInstance(await api.patchInstance(instance.id, body));
		showErrors = false;
	}

	async function reinstall(backup: boolean) {
		if (!change || saving) return;
		const body = reinstallPatch(instance, patch, change);
		const name = t('mc.re.backupName', { from: `${softwareName(change.from.software)} ${change.from.version}` }).slice(0, 60);
		saving = true;
		error = null;
		try {
			if (backup) {
				progress = t('mc.re.backingUp');
				await backupAndWait(api, instance.id, name, (task) => (progress = `${t('mc.re.backingUp')} ${taskPercent(task) ?? 0} %`));
			}
			progress = t('mc.re.saving');
			await store(body);
			if (body.variables && 'mc_version' in body.variables) vars.mc_version = body.variables.mc_version;
			if (body.variables && 'loader_version' in body.variables) vars.loader_version = body.variables.loader_version ?? '';
			await install();
		} catch (err) {
			error = err instanceof BackupFailed ? t('mc.re.backupFailed') : errorMessage(err);
		} finally {
			progress = '';
			saving = false;
		}
	}

	/** Reinstalar sin cambiar nada: primero una copia y, si sale bien, la instalación. */
	async function reinstallNow() {
		if (saving) return;
		saving = true;
		error = null;
		try {
			progress = t('mc.re.backingUp');
			await backupAndWait(api, instance.id, t('mc.re.againBackup'), (task) => (progress = `${t('mc.re.backingUp')} ${taskPercent(task) ?? 0} %`));
			await install();
		} catch (err) {
			error = err instanceof BackupFailed ? t('mc.re.backupFailed') : errorMessage(err);
		} finally {
			progress = '';
			saving = false;
		}
	}

	async function install() {
		pendingInstall = true;
		upsertInstance(await api.instanceAction(instance.id, 'install'));
		pendingInstall = false;
		toast(t('mc.re.started'));
		// El avance y, si falla, el botón de reintentar salen en el aviso de arriba.
		window.scrollTo({ top: 0, behavior: 'smooth' });
	}

	async function retry() {
		error = null;
		try {
			await install();
		} catch (err) {
			error = errorMessage(err);
		}
	}

	async function remove() {
		try {
			await api.deleteInstance(instance.id);
			toast(t('settings.deleted', { name: instance.name }));
			// Primero se navega y luego se quita de la lista: al revés, la página de la instancia se entera de que ya no existe,
			// pide la instancia, y ese aviso de «no existe» le gana a la redirección.
			await goto('/');
			instances.list = instances.list.filter((i) => i.id !== instance.id);
		} catch (err) {
			toast(errorMessage(err), 'error');
		}
	}
</script>

<div class="top">
	<div class="field grow">
		<label for="set-q">{t('settings.search')}</label>
		<input id="set-q" class="input" type="search" bind:value={q} placeholder={t('settings.searchHint')} autocomplete="off" />
	</div>
	<div class="mode" role="group" aria-label={t('settings.mode')}>
		<button class="btn sm" class:on={!advanced} aria-pressed={!advanced} onclick={() => (advanced = false)}>{t('settings.simple')}</button>
		<button class="btn sm" class:on={advanced} aria-pressed={advanced} onclick={() => (advanced = true)}>{t('settings.advanced')}</button>
	</div>
</div>

{#if lockHint}<p class="lock" role="note">{lockHint}</p>{/if}

<!-- Refero 39f9e47d-d764-4326-b9e6-0dea27b9c2e0 (Axiom «Shared border matrix»): en la vista avanzada (y al buscar) los ajustes
     van en dos columnas dentro de un solo marco con divisores de 1 px, en vez de una pila de filas sueltas. -->
<form class="form" class:wide={wideGrid} onsubmit={save} novalidate>
	{#if !visible.size}<p class="muted pad card">{t('settings.none', { q })}</p>{/if}
	<div class="matrix" class:cols2={wideGrid} hidden={!visible.size}>

	{#if show('name')}
		<div class="row">
			<div class="field">
				<div class="shead"><label for="s-name">{t('settings.name')}</label><Help topic={t('settings.name')} text={t('settings.nameHelp')} /></div>
				<input id="s-name" class="input" bind:value={name} disabled={!editable} aria-invalid={showErrors && nameErr ? 'true' : undefined} aria-describedby={showErrors && nameErr ? 's-name-h' : undefined} maxlength="60" />
				{#if showErrors && nameErr}<p class="err" id="s-name-h">{nameErr}</p>{/if}
			</div>
		</div>
	{/if}
	{#if show('tags')}
		<div class="row">
			<div class="field">
				<div class="shead"><label for="s-tags">{t('settings.tags')}</label><Help topic={t('settings.tags')} text={t('settings.tagsHelp')} /></div>
				<input id="s-tags" class="input" bind:value={tags} disabled={!editable}	/>
			</div>
		</div>
	{/if}
	{#each fields as v (v.key)}
		{#if show(`var:${v.key}`)}
			<div class="row">
				<VariableField variable={v} bind:value={vars[v.key]} show={showErrors} disabled={locked} secretSet={instance.secrets_set.includes(v.key)}	idPrefix="s-var" compact software={instance.template === MC_TEMPLATE ? String(vars.software ?? 'paper') : undefined} />
			</div>
		{/if}
	{/each}
	{#each instance.ports as p (p.key)}
		{#if show(`port:${p.key}`)}
			<div class="row">
				<div class="field">
					<div class="shead"><label for="s-port-{p.key}">{p.label}</label><Help topic={p.label} text={t('settings.portHelp')} /></div>
					<input id="s-port-{p.key}" class="input mono" type="number" inputmode="numeric" bind:value={ports[p.key]} disabled={locked} aria-invalid={showErrors && portErr(ports[p.key]) ? 'true' : undefined} aria-describedby={showErrors && portErr(ports[p.key]) ? `s-port-${p.key}-h` : undefined} />
					{#if showErrors && portErr(ports[p.key])}<p class="err" id="s-port-{p.key}-h">{portErr(ports[p.key])}</p>{/if}
				</div>
			</div>
		{/if}
	{/each}
	{#if show('ram')}
		<div class="row">
			<div class="field">
				<div class="shead"><label for="s-ram">{t('settings.ram')}</label><Help topic={t('settings.ram')} text={t('settings.ramHelp')} /></div>
				<input id="s-ram" class="input mono" type="number" inputmode="numeric" step="256" bind:value={ram} disabled={locked} aria-invalid={showErrors && ramErr ? 'true' : undefined} aria-describedby={showErrors && ramErr ? 's-ram-h' : undefined} />
				{#if showErrors && ramErr}<p class="err" id="s-ram-h">{ramErr}</p>{/if}
			</div>
		</div>
	{/if}
	{#if show('cpu')}
		<div class="row">
			<div class="field">
				<div class="shead"><label for="s-cpu">{t('settings.cpu')}</label><Help topic={t('settings.cpu')} text={t('settings.cpuHelp')} /></div>
				<input id="s-cpu" class="input mono" type="number" inputmode="numeric" bind:value={cpu} disabled={locked} aria-invalid={showErrors && cpuErr ? 'true' : undefined} aria-describedby={showErrors && cpuErr ? 's-cpu-h' : undefined} />
				{#if showErrors && cpuErr}<p class="err" id="s-cpu-h">{cpuErr}</p>{/if}
			</div>
		</div>
	{/if}
	{#if show('restart')}
		<fieldset class="row fs" disabled={locked}>
			<legend>{t('settings.restart')}</legend>
			<div class="shead">
				<label class="inline"><input type="checkbox" bind:checked={restart.enabled} /> {t('settings.restartOn')}</label>
				<Help topic={t('settings.restart')} text={t('settings.restartHelp')} />
			</div>
			<div class="two">
				<div class="field">
					<label for="s-att">{t('settings.attempts')}</label>
					<input id="s-att" class="input mono" type="number" min="1" max="20" bind:value={restart.max_attempts} disabled={!restart.enabled} />
				</div>
				<div class="field">
					<label for="s-del">{t('settings.delay')}</label>
					<input id="s-del" class="input mono" type="number" min="1" max="3600" bind:value={restart.delay_s} disabled={!restart.enabled} />
				</div>
			</div>
		</fieldset>
	{/if}
	{#if show('autostart')}
		<div class="row">
			<div class="shead">
					<label class="inline"><input type="checkbox" bind:checked={autostart} disabled={!editable} /> {t('settings.autostart')}</label>
					<Help topic={t('settings.autostart')} text={t('settings.autostartHelp')} />
				</div>
		</div>
	{/if}

	</div>

	{#if progress}<p class="note" role="status">{progress}</p>{/if}
	{#if error}<p class="err pad" role="alert">{error}</p>{/if}
	{#if pendingInstall && error && editable}<p><button type="button" class="btn" onclick={retry}>{t('install.retry')}</button></p>{/if}
	<div class="actions">
		<button class="btn primary" type="submit" disabled={!dirty || saving || !editable}>{saving ? t('common.saving') : t('common.save')}</button>
		{#if showErrors && anyError}<span class="err" role="alert">{t('settings.fixErrors')}</span>
		{:else if dirty}<span class="hint" role="status">{t('settings.unsaved')}</span>{/if}
	</div>
</form>

{#if editable}
	<ShareCard {instance} />
	<CoverCard {instance} />
	{#if can.machine}<FolderCard {instance} />{/if}
	<details class="card audit-box" bind:open={auditOpen}>
		<summary>{t('share.audit')}</summary>
		{#if auditOpen}<AdminAudit id={instance.id} />{/if}
	</details>
	{#if instance.template !== MC_TEMPLATE && instance.ports[0]}<section class="card playit-box" aria-label="Playit.gg"><h2>Playit.gg</h2><PlayitCard id={instance.id} port={instance.ports[0].port} /></section>{/if}
	<section class="card danger-zone export" aria-labelledby="ex">
		<div>
			<h2 id="ex">{t('transfer.exportTitle')}</h2>
			<p class="muted">{stopped ? t('transfer.exportBody') : t('transfer.exportStop')}</p>
		</div>
		<button class="btn" disabled={!stopped || saving} onclick={() => api.download({ kind: 'server', id: instance.id })}>{t('transfer.export')}</button>
	</section>
	<section class="card danger-zone" aria-labelledby="ra">
		<div>
			<h2 id="ra">{t('mc.re.again')}</h2>
			{#if stopped}<p class="muted">{t('mc.re.againBody')}</p>{/if}
		</div>
		<button class="btn" disabled={!stopped || saving} onclick={() => (askAgain = true)}>{t('mc.re.again')}</button>
	</section>
	<section class="card danger-zone" aria-labelledby="dz">
		<div>
			<h2 id="dz">{t('settings.dangerTitle')}</h2>
			<p class="muted">{stopped ? t('settings.dangerBody') : t('settings.stopFirstDelete')}</p>
		</div>
		<button class="btn danger" disabled={!stopped} onclick={() => (askDelete = true)}>{t('settings.delete')}</button>
	</section>
{/if}

<McReinstallDialog bind:open={askReinstall} {change} onconfirm={reinstall} />

<ConfirmDialog
	bind:open={askAgain}
	title={t('mc.re.againTitle', { name: instance.name })}
	body={t('mc.re.againBody')}
	confirmLabel={t('mc.re.again')}
	onconfirm={() => void reinstallNow()}
/>

<ConfirmDialog
	bind:open={askDelete}
	title={t('settings.deleteTitle', { name: instance.name })}
	body={t('settings.deleteBody')}
	confirmLabel={t('settings.deleteConfirm')}
	requireText={instance.name}
	onconfirm={remove}
/>

<style>
	.audit-box {
		max-width: 720px;
		margin-top: 16px;
		padding: 16px;
	}
	.audit-box[open] summary {
		margin-bottom: 12px;
	}
	.playit-box {
		max-width: 720px;
		padding: 16px;
		margin-top: 16px;
		display: grid;
		gap: 10px;
	}
	.top {
		display: flex;
		gap: 12px;
		align-items: end;
		flex-wrap: wrap;
		margin-bottom: 12px;
	}
	.grow {
		flex: 1 1 260px;
	}
	.mode {
		display: flex;
	}
	.mode .btn {
		background: transparent;
		color: var(--muted);
		border-radius: 0;
		min-height: var(--ctl-h);
	}
	.mode .btn:first-child {
		border-radius: var(--r-ctl) 0 0 var(--r-ctl);
	}
	.mode .btn:last-child {
		border-radius: 0 var(--r-ctl) var(--r-ctl) 0;
	}
	.mode .btn.on {
		background: var(--control);
		color: var(--text);
	}
	.lock {
		margin: 0 0 12px;
		padding: 8px 12px;
		font-size: 13px;
		color: var(--muted);
		border: 1px solid var(--rule);
		border-left: 3px solid var(--accent);
		border-radius: var(--r-ctl);
		background: var(--card);
		max-width: 720px;
	}
	.form {
		max-width: 720px;
		display: grid;
		gap: 12px;
	}
	.form.wide {
		max-width: 1040px;
	}
	.row {
		padding: 12px 14px;
	}
	.fs {
		border-width: 0;
		margin: 0;
		min-width: 0;
		display: grid;
		gap: 10px;
	}
	.fs legend {
		font-size: 13px;
		font-weight: 500;
		color: var(--muted);
		padding: 0;
		margin-bottom: 8px;
	}
	.inline {
		display: flex;
		align-items: center;
		gap: 10px;
		min-height: var(--ctl-h);
		font-size: 14px;
	}
	.inline input {
		width: 18px;
		height: 18px;
		accent-color: var(--accent);
	}
	.two {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 12px;
	}
	.pad {
		padding: 16px;
	}
	.actions {
		display: flex;
		align-items: center;
		gap: 12px;
	}
	.danger-zone {
		max-width: 720px;
		margin-top: 16px;
		padding: 16px;
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 16px;
		flex-wrap: wrap;
		border-color: color-mix(in srgb, var(--bad) 35%, transparent);
	}
	.danger-zone p {
		margin-top: 2px;
		font-size: 13px;
	}
</style>
