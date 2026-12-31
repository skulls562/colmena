<script lang="ts">
	import ArrowLeft from 'phosphor-svelte/lib/ArrowLeft';
	import Check from 'phosphor-svelte/lib/Check';
	import { onDestroy, onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import FolderField from '#lib/components/FolderField.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import ImportServer from '#lib/components/ImportServer.svelte';
	import ReceiveLoan from '#lib/components/ReceiveLoan.svelte';
	import InstanceCard from '#lib/components/InstanceCard.svelte';
	import VariableField from '#lib/components/VariableField.svelte';
	import { formatMb, parseTags } from '#lib/format.ts';
	import { MC_TEMPLATE } from '#lib/minecraft/types.ts';
	import { t, tSavedError, tTaskStep, tTemplate } from '#lib/i18n/index.ts';
	import { can, errorMessage, instances, loadTemplates, loans, templates, upsertInstance } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import { coerceVariables, defaultsFor, validateVariable } from '#lib/variables.ts';

	type Phase = 'downloading' | 'installing' | 'ready' | 'failed';

	let step = $state(1);
	let templateId = $state('');
	let name = $state('');
	let ports = $state<Record<string, number>>({});
	let ram = $state(4096);
	let cpu = $state(0);
	let autostart = $state(false);
	let restart = $state({ enabled: false, max_attempts: 3, delay_s: 5 });
	let vars = $state<Record<string, unknown>>({});
	let tagsText = $state('');
	let dir = $state('');
	let showErrors = $state(false);
	let creating = $state(false);
	let error = $state<string | null>(null);
	let created = $state<Instance | null>(null);
	let timer: ReturnType<typeof setInterval> | undefined;

	onMount(() => {
		loadTemplates();
	});
	onDestroy(() => clearInterval(timer));

	const tpl = $derived(templates.list.find((x) => x.id === templateId));
	const tags = $derived(parseTags(tagsText));
	const MAX_RAM = $derived(Math.max(16384, (tpl?.limits.ram_mb ?? 0) * 4));
	const MIN_RAM = 256;

	function usedPorts() {
		return new Set(instances.list.flatMap((i) => i.ports.map((p) => p.port)));
	}
	function pick(id: string) {
		const x = templates.list.find((y) => y.id === id);
		if (!x || !x.supported) return;
		// Minecraft Java tiene su propio asistente (tipo, versión, EULA, red).
		if (id === 'minecraft-java') {
			goto('/nuevo/minecraft');
			return;
		}
		templateId = id;
		const used = usedPorts();
		ports = Object.fromEntries(
			x.ports.map((p) => {
				let n = p.default;
				while (used.has(n)) n++;
				used.add(n);
				return [p.key, n];
			})
		);
		ram = x.limits.ram_mb || 2048;
		cpu = x.limits.cpu_percent;
		restart = { ...x.restart };
		vars = defaultsFor(x);
		autostart = false;
	}

	const nameErr = $derived(name.trim().length < 1 ? t('settings.nameShort') : null);
	function portErr(key: string): string | null {
		const n = ports[key];
		if (!Number.isInteger(n) || n < 1024 || n > 65535) return t('settings.portRange');
		const clash = instances.list.find((i) => i.ports.some((p) => p.port === n));
		if (clash) return t('wizard.portTaken', { name: clash.name });
		const dup = Object.entries(ports).some(([k, v]) => k !== key && v === n);
		return dup ? t('wizard.portDup') : null;
	}
	const ramErr = $derived(ram < MIN_RAM || ram > MAX_RAM ? t('wizard.ramRange', { min: formatMb(MIN_RAM), max: formatMb(MAX_RAM) }) : null);
	const cpuErr = $derived(!Number.isInteger(cpu) || cpu < 0 || cpu > 100 ? t('settings.cpuRange') : null);
	const hasErrors = $derived(
		!!nameErr || !!ramErr || !!cpuErr || (tpl?.ports ?? []).some((p) => portErr(p.key)) || (tpl?.variables ?? []).some((v) => validateVariable(v, vars[v.key]))
	);
	const required = $derived((tpl?.variables ?? []).filter((v) => v.required));
	const optional = $derived((tpl?.variables ?? []).filter((v) => !v.required && (!v.trusted || can.machine)));

	const steps = ['wizard.step.template', 'wizard.step.resources', 'wizard.step.review'] as const;

	function next() {
		if (step === 1) {
			if (tpl) step = 2;
		} else if (step === 2) {
			showErrors = true;
			if (!hasErrors) step = 3;
		}
	}

	const preview = $derived<Instance>({
		id: 'preview',
		name: name.trim() || t('wizard.previewName'),
		template: tpl?.id ?? '',
		template_name: tpl?.name ?? t('wizard.noTemplate'),
		cover: tpl?.cover ?? '',
		art: `${tpl?.cover ?? 'colmena'}:vista-previa`,
		state: 'stopped', asleep: false, can_sleep: false,
		port: Object.values(ports)[0] ?? 0,
		ports: [],
		tags,
		players: 0,
		players_max: Number(vars.max_players) || 0,
		cpu: 0,
		ram_mb: 0,
		ram_max_mb: ram,
		limits: { ram_mb: ram, cpu_percent: cpu },
		restart,
		autostart,
		variables: {},
		secrets_set: [],
		install: { status: 'ready', step: '', error: '' },
		last_error: '',
		exit_code: null,
		warnings: [],
		player_names: [],
		dir: '',
		timezone: '',
		zone: ''
	});

	async function create() {
		if (creating || !tpl) return;
		creating = true;
		error = null;
		try {
			const inst = await api.createInstance({
				name: name.trim(),
				template: tpl.id,
				variables: coerceVariables(tpl, vars),
				ports,
				limits: { ram_mb: ram, cpu_percent: cpu },
				restart,
				autostart,
				tags,
				...(dir.trim() ? { dir: dir.trim() } : {})
			});
			upsertInstance(inst);
			created = inst;
			track(inst);
		} catch (e) {
			error = errorMessage(e);
		} finally {
			creating = false;
		}
	}

	// La API informa `install.status` y `install.step` (texto libre); de ahí se deduce la etapa visible.
	function phaseOf(i: Instance): Phase {
		const s = i.install;
		if (s.status === 'ready') return 'ready';
		if (s.status === 'failed') return 'failed';
		if (s.status === 'pending') return 'downloading';
		return /descarg|download/i.test(s.step) ? 'downloading' : 'installing';
	}
	const phase = $derived<Phase>(created ? phaseOf(created) : 'downloading');
	const order: Record<Phase, number> = { downloading: 0, installing: 1, ready: 2, failed: 0 };

	function track(first: Instance) {
		created = first;
		if (first.install.status === 'ready' || first.install.status === 'failed') return;
		clearInterval(timer);
		timer = setInterval(async () => {
			try {
				const i = await api.getInstance(first.id);
				created = i;
				upsertInstance(i);
				if (i.install.status === 'ready' || i.install.status === 'failed') clearInterval(timer);
			} catch (e) {
				clearInterval(timer);
				error = errorMessage(e);
			}
		}, 1000);
	}
	async function retry() {
		if (!created) return;
		error = null;
		try {
			track(await api.instanceAction(created.id, 'install'));
		} catch (e) {
			error = errorMessage(e);
		}
	}

	const stages = [
		{ key: 'downloading', label: 'wizard.phase.downloading' },
		{ key: 'installing', label: 'wizard.phase.installing' },
		{ key: 'ready', label: 'wizard.phase.ready' }
	] as const;
</script>

<svelte:head><title>{t('nav.new')} · Colmena</title></svelte:head>

<div class="page">
	<a class="btn sm ghost back" href="/"><ArrowLeft size={16} />{t('nav.library')}</a>
	<h1>{t('wizard.title')}</h1>

	{#if templates.error && !templates.list.length}
		<div class="gap">
			<EmptyState tone="error" title={t('wizard.tplError')} body={templates.error}>
				<button class="btn" onclick={() => loadTemplates(true)}>{t('common.retry')}</button>
			</EmptyState>
		</div>
	{:else if !templates.loaded}
		<div class="layout gap" aria-busy="true"><div class="skeleton" style="height:320px"></div><div class="skeleton" style="height:320px"></div></div>
	{:else}
		<ol class="steps" aria-label={t('wizard.steps')}>
			{#each steps as s, i (s)}
				<li aria-current={!created && step === i + 1 ? 'step' : undefined} class:done={created || step > i + 1}>
					<span class="num mono">{#if created || step > i + 1}<Check size={13} weight="bold" />{:else}{i + 1}{/if}</span>{t(s)}
				</li>
			{/each}
		</ol>

		<div class="layout">
			<section class="main">
				{#if created}
					<div class="card pad prog" aria-live="polite">
						<h2>{phase === 'ready' ? t('wizard.doneTitle', { name: created.name }) : phase === 'failed' ? t('install.failedTitle') : t('wizard.creating', { name: created.name })}</h2>
						<ol class="stages">
							{#each stages as s (s.key)}
								{@const cur = order[phase]}
								{@const st = phase === 'failed' ? (s.key === 'downloading' ? 'bad' : 'todo') : order[s.key] < cur || phase === 'ready' ? 'done' : order[s.key] === cur ? 'now' : 'todo'}
								<li data-st={st} data-ready={s.key === 'ready'}>
									<span class="mk" aria-hidden="true">{#if st === 'done'}<Check size={14} weight="bold" />{/if}</span>
									<span class="lb">{t(s.label)}</span>
									{#if st === 'now'}
										<span class="step dim">{tTaskStep(created.install)}</span>
										<span class="indet" role="progressbar" aria-label={t(s.label)}></span>
									{/if}
								</li>
							{/each}
						</ol>
						{#if phase === 'failed'}<p class="err" role="alert">{tSavedError(created.install) || t('install.failedBody')}</p>{/if}
						{#if error}<p class="err" role="alert">{error}</p>{/if}
						<div class="foot">
							{#if phase === 'failed'}<button class="btn primary" onclick={retry}>{t('install.retry')}</button>{/if}
							<a class="btn" class:primary={phase === 'ready'} class:disabled={phase !== 'ready'} href="/i/{created.id}" aria-disabled={phase !== 'ready'} onclick={(e) => phase !== 'ready' && e.preventDefault()}>{t('wizard.open')}</a>
							<a class="btn" href="/">{t('nav.library')}</a>
						</div>
					</div>
				{:else if step === 1}
					<div class="card pad">
						<h2>{t('wizard.pickTemplate')}</h2>
						<div class="matrix tpls" role="radiogroup" aria-label={t('wizard.pickTemplate')}>
							{#each templates.list as x (x.id)}
								<label class="tpl" class:on={templateId === x.id} class:off={!x.supported}>
									<input type="radio" name="tpl" value={x.id} checked={templateId === x.id} disabled={!x.supported} onchange={() => pick(x.id)} class="sr-only" />
									<span class="mk" aria-hidden="true"></span>
									<span class="tt">
										<span class="n">{x.name}</span>
										<span class="d muted">{tTemplate(x.id, x.description)}</span>
										{#if !x.supported}<span class="d warn">{t('wizard.unsupported')}</span>{/if}
									</span>
									<span class="mono dim v">{x.version}</span>
								</label>
							{/each}
						</div>
					</div>
					<ImportServer />
					{#if loans.on}<ReceiveLoan />{/if}
				{:else if step === 2 && tpl}
					<form class="card pad form" onsubmit={(e) => { e.preventDefault(); next(); }} novalidate>
						<h2>{t('wizard.resources')}</h2>
						<div class="field">
							<label for="w-name">{t('settings.name')}</label>
							<input id="w-name" class="input" bind:value={name} maxlength="60" placeholder={t('wizard.namePh')} aria-invalid={showErrors && nameErr ? 'true' : undefined} aria-describedby="w-name-h" autocomplete="off" />
							<p class={showErrors && nameErr ? 'err' : 'hint'} id="w-name-h">{showErrors && nameErr ? nameErr : t('settings.nameHelp')}</p>
						</div>
						{#each tpl.ports as p (p.key)}
							<div class="field">
								<label for="w-port-{p.key}">{p.label} <span class="mono dim">{p.protocol === 'both' ? 'tcp+udp' : p.protocol}</span></label>
								<input id="w-port-{p.key}" class="input mono" type="number" inputmode="numeric" bind:value={ports[p.key]} aria-invalid={portErr(p.key) ? 'true' : undefined} aria-describedby="w-port-{p.key}-h" />
								<p class={portErr(p.key) ? 'err' : 'hint'} id="w-port-{p.key}-h">{portErr(p.key) ?? t('wizard.portHelp')}</p>
							</div>
						{/each}
						<div class="field">
							<label for="w-ram">{t('settings.ram')} <span class="mono ramv">{formatMb(ram)}</span></label>
							<input id="w-ram" class="range" type="range" min={MIN_RAM} max={MAX_RAM} step="256" bind:value={ram} aria-valuetext={formatMb(ram)} />
							<div class="ticks mono dim"><span>{formatMb(MIN_RAM)}</span><span>{formatMb(MAX_RAM)}</span></div>
							<p class={ramErr ? 'err' : 'hint'}>{ramErr ?? t('wizard.ramHelp')}</p>
						</div>
						{#each required as v (v.key)}
							<VariableField variable={v} bind:value={vars[v.key]} show={showErrors} idPrefix="w-var" software={tpl?.id === MC_TEMPLATE ? String(vars.software ?? 'paper') : undefined} />
						{/each}
						{#if optional.length}
							<details class="more">
								<summary>{t('wizard.more', { n: optional.length })}</summary>
								<div class="morebody">
									{#each optional as v (v.key)}
										<VariableField variable={v} bind:value={vars[v.key]} show={showErrors} idPrefix="w-var" software={tpl?.id === MC_TEMPLATE ? String(vars.software ?? 'paper') : undefined} />
									{/each}
								</div>
							</details>
						{/if}
						<details class="more" open>
							<summary>{t('wizard.advancedOpts')}</summary>
							<div class="morebody">
								<div class="field">
									<label for="w-tags">{t('settings.tags')}</label>
									<input id="w-tags" class="input" bind:value={tagsText} autocomplete="off" aria-describedby="w-tags-h" />
									<p class="hint" id="w-tags-h">{t('settings.tagsHelp')}</p>
								</div>
								<div class="field">
									<label for="w-cpu">{t('settings.cpu')}</label>
									<input id="w-cpu" class="input mono" type="number" inputmode="numeric" bind:value={cpu} aria-invalid={cpuErr ? 'true' : undefined} aria-describedby="w-cpu-h" />
									<p class={cpuErr ? 'err' : 'hint'} id="w-cpu-h">{cpuErr ?? t('settings.cpuHelp')}</p>
								</div>
								<label class="inline"><input type="checkbox" bind:checked={restart.enabled} /> {t('settings.restartOn')}</label>
								<label class="inline"><input type="checkbox" bind:checked={autostart} /> {t('settings.autostart')}</label>
								{#if can.machine}<FolderField id="w-dir" bind:value={dir} />{/if}
							</div>
						</details>
					</form>
				{:else if step === 3 && tpl}
					<div class="card pad">
						<h2>{t('wizard.review')}</h2>
						<dl class="sum">
							<div><dt>{t('settings.name')}</dt><dd>{name.trim()}</dd></div>
							<div><dt>{t('wizard.template')}</dt><dd>{tpl.name} <span class="mono dim">{tpl.version}</span></dd></div>
							{#each tpl.ports as p (p.key)}<div><dt>{p.label}</dt><dd class="mono">{ports[p.key]}</dd></div>{/each}
							<div><dt>{t('settings.ram')}</dt><dd class="mono">{formatMb(ram)}</dd></div>
							{#each tpl.variables.filter((v) => v.type !== 'secret') as v (v.key)}
								<div><dt>{v.label}</dt><dd>{v.type === 'bool' ? (vars[v.key] ? t('wizard.yes') : t('wizard.no')) : String(vars[v.key] ?? '-')}</dd></div>
							{/each}
							{#if dir.trim()}<div><dt>{t('folder.label')}</dt><dd class="mono">{dir.trim()}</dd></div>{/if}
							<div><dt>{t('settings.tags')}</dt><dd>{tags.length ? tags.join(', ') : t('wizard.noTags')}</dd></div>
						</dl>
						<p class="hint">{t('wizard.reviewHelp')}</p>
						{#if error}<p class="err" role="alert">{error}</p>{/if}
					</div>
				{/if}

				{#if !created}
					<div class="nav">
						<button class="btn" disabled={step === 1} onclick={() => (step = Math.max(1, step - 1))}>{t('wizard.back')}</button>
						{#if step < 3}
							<button class="btn primary" disabled={step === 1 && !tpl} onclick={next}>{t('wizard.next')}</button>
						{:else}
							<button class="btn primary" disabled={creating} onclick={create}>{creating ? t('wizard.creatingBtn') : t('wizard.create')}</button>
						{/if}
					</div>
				{/if}
			</section>

			<aside class="side" aria-label={t('wizard.preview')}>
				<div class="stick">
					<div inert><InstanceCard instance={preview} featured /></div>
					<dl class="facts mono">
						{#each tpl?.ports ?? [] as p (p.key)}<div><dt class="dim">{p.label}</dt><dd>{ports[p.key]}</dd></div>{/each}
						<div><dt class="dim">{t('settings.ram')}</dt><dd>{formatMb(ram)}</dd></div>
						{#if tpl}<div><dt class="dim">{t('wizard.template')}</dt><dd>{tpl.version}</dd></div>{/if}
					</dl>
				</div>
			</aside>
		</div>
	{/if}
</div>

<style>
	.back {
		margin-left: -10px;
		margin-bottom: 4px;
	}
	.gap {
		margin-top: 20px;
	}
	.steps {
		display: flex;
		gap: 4px;
		margin: 18px 0 18px;
		padding: 0;
		list-style: none;
		flex-wrap: wrap;
	}
	.steps li {
		display: flex;
		align-items: center;
		gap: 10px;
		padding: 0 14px 0 8px;
		min-height: 36px;
		border: 1px solid var(--rule);
		border-radius: var(--r-ctl);
		color: var(--dim);
		font-size: 14px;
		background: var(--card);
	}
	.steps li[aria-current='step'] {
		color: var(--text);
		border-color: var(--accent);
	}
	.steps li.done {
		color: var(--muted);
	}
	.num {
		display: inline-grid;
		place-items: center;
		width: 20px;
		height: 20px;
		border-radius: 4px;
		background: var(--control);
		font-size: 12px;
	}
	.layout {
		display: grid;
		grid-template-columns: minmax(0, 1fr) 360px;
		gap: 20px;
		align-items: start;
	}
	@media (max-width: 960px) {
		.layout {
			grid-template-columns: minmax(0, 1fr);
		}
		.stick {
			position: static !important;
		}
		.side :global(.frame) {
			max-width: 420px;
		}
	}
	.pad {
		padding: 18px;
		display: grid;
		gap: 16px;
	}
	.stick {
		position: sticky;
		top: 76px;
		display: grid;
		gap: 12px;
	}
	.facts {
		display: grid;
		gap: 1px;
		margin: 0;
		background: var(--rule);
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		overflow: hidden;
		font-size: 13px;
	}
	.facts div {
		display: flex;
		justify-content: space-between;
		padding: 8px 12px;
		background: var(--card);
	}
	.facts dd,
	.facts dt {
		margin: 0;
	}
	.tpls {
		margin-top: 2px;
	}
	.tpl {
		display: grid;
		grid-template-columns: 22px minmax(0, 1fr) auto;
		gap: 12px;
		align-items: start;
		padding: 14px;
		cursor: pointer;
		min-height: 64px;
		transition: background var(--t);
	}
	.tpl:hover:not(.off) {
		background: var(--control);
	}
	.tpl.off {
		cursor: not-allowed;
		opacity: 0.55;
	}
	.tpl:has(input:focus-visible) {
		outline: 2px solid var(--accent);
		outline-offset: -2px;
	}
	.tpl .mk {
		width: 16px;
		height: 16px;
		margin-top: 2px;
		border-radius: 50%;
		border: 1px solid var(--edge);
	}
	.tpl.on {
		background: var(--tint);
		box-shadow: inset 3px 0 0 var(--accent);
	}
	.tpl.on .mk {
		border-color: var(--accent);
		background: radial-gradient(circle, var(--accent) 45%, transparent 50%);
	}
	.tt {
		display: grid;
		gap: 2px;
	}
	.n {
		font-weight: 500;
	}
	.d {
		font-size: 13px;
	}
	.d.warn {
		color: var(--warn-text);
	}
	.v {
		font-size: 12px;
	}
	.form {
		gap: 18px;
	}
	.more {
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--well);
	}
	.more summary {
		min-height: 44px;
		display: flex;
		align-items: center;
		padding: 0 14px;
		cursor: pointer;
		font-size: 14px;
		color: var(--muted);
	}
	.more[open] summary {
		color: var(--text);
		border-bottom: 1px solid var(--rule);
	}
	.morebody {
		display: grid;
		gap: 16px;
		padding: 14px;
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
	.ramv {
		margin-left: 8px;
		color: var(--text);
	}
	.range {
		width: 100%;
		min-height: 32px;
		accent-color: var(--accent);
	}
	.ticks {
		display: flex;
		justify-content: space-between;
		font-size: 12px;
		margin-top: -6px;
	}
	.sum {
		margin: 0;
		display: grid;
		gap: 1px;
		background: var(--rule);
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		overflow: hidden;
	}
	.sum div {
		display: grid;
		grid-template-columns: 150px 1fr;
		gap: 12px;
		padding: 10px 14px;
		background: var(--well);
	}
	.sum dt {
		color: var(--dim);
		font-size: 13px;
	}
	.sum dd {
		margin: 0;
		overflow-wrap: anywhere;
	}
	.nav {
		display: flex;
		justify-content: space-between;
		margin-top: 14px;
	}
	.stages {
		list-style: none;
		margin: 0;
		padding: 0;
		display: grid;
		gap: 1px;
		background: var(--rule);
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		overflow: hidden;
	}
	.stages li {
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 14px;
		background: var(--well);
		min-height: 52px;
		color: var(--dim);
		flex-wrap: wrap;
	}
	.stages .mk {
		display: grid;
		place-items: center;
		width: 20px;
		height: 20px;
		border-radius: 4px;
		border: 1px solid var(--edge);
		flex: none;
	}
	.stages li[data-st='now'] {
		color: var(--text);
		box-shadow: inset 3px 0 0 var(--accent);
	}
	.stages li[data-st='now'] .mk {
		border-color: var(--accent);
	}
	.stages li[data-st='bad'] {
		color: var(--bad-text);
		box-shadow: inset 3px 0 0 var(--bad);
	}
	.stages li[data-st='done'] {
		color: var(--muted);
	}
	.stages li[data-st='done'] .mk {
		background: var(--control);
		color: var(--text);
	}
	/* El ámbar es solo para «listo». */
	.stages li[data-ready='true'][data-st='done'] {
		color: var(--ready);
		box-shadow: inset 3px 0 0 var(--ready);
		background: color-mix(in srgb, var(--ready) 6%, transparent);
	}
	.stages li[data-ready='true'][data-st='done'] .mk {
		background: var(--ready);
		border-color: var(--ready);
		color: var(--canvas);
	}
	.step {
		font-size: 13px;
	}
	.indet {
		flex: 1 1 120px;
		height: 4px;
		border-radius: 2px;
		background: linear-gradient(90deg, var(--rule) 30%, var(--accent) 50%, var(--rule) 70%);
		background-size: 200% 100%;
		animation: shimmer 1.6s linear infinite;
	}
	@media (prefers-reduced-motion: reduce) {
		.indet {
			background: var(--accent);
			opacity: 0.6;
			animation: none;
		}
	}
	.foot {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
	}
	.btn.disabled {
		opacity: 0.45;
		pointer-events: none;
	}
</style>
