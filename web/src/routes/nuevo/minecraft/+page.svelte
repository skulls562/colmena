<script lang="ts">
	import Block from '#lib/components/Block.svelte';
	import Scene from '#lib/components/Scene.svelte';
	import ArrowLeft from 'phosphor-svelte/lib/ArrowLeft';
	import ArrowSquareOut from 'phosphor-svelte/lib/ArrowSquareOut';
	import Check from 'phosphor-svelte/lib/Check';
	import { onDestroy, onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.ts';
	import { Cooldown } from '#lib/cooldown.svelte.ts';
	import { isPlanChanged, isRateLimited, rateWait } from '#lib/errors.ts';
	import ComingSoon from '#lib/components/ComingSoon.svelte';
	import ModReasons from '#lib/components/mc/ModReasons.svelte';
	import PlanHelper from '#lib/components/mc/PlanHelper.svelte';
	import Sparkle from 'phosphor-svelte/lib/Sparkle';
	import FolderField from '#lib/components/FolderField.svelte';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import RateLimitNote from '#lib/components/RateLimitNote.svelte';
	import SlidersHorizontal from 'phosphor-svelte/lib/SlidersHorizontal';
	import { type Bloque } from '#lib/bloques.ts';
	import { formatMb } from '#lib/format.ts';
	import { t, tModpackWarning, tPlanSummary, tSavedError, tSoftware, tTaskMessage, tTaskStep, type MessageKey } from '#lib/i18n/index.ts';
	import {
		accessProperties,
		buildCreateBody,
		buildModpackBody,
		CREATE_STEPS,
		emptyDraft,
		EULA_URL,
		filterVersions,
		fitRam,
		freePort,
		firstInvalidStep,
		hasErrors,
		latestStable,
		MAX_RAM_MB,
		MIN_RAM_MB,
		recommendedAccess,
		recommendedRam,
		lowDistance,
		softwareForKind,
		suggestPort,
		validateStep,
		type AccessMode,
		type CreateDraft,
		type CreateStep
	} from '#lib/minecraft/create.ts';
	import { planCreateBody, safeHref, wizardFromPlan } from '#lib/minecraft/planner.ts';
	import { CURSEFORGE_SETTINGS_PATH } from '#lib/minecraft/curseforge.ts';
	import { packGroups } from '#lib/minecraft/packmods.ts';
	import type { McCreateKind, McSoftware, McVersion, ModpackHit, ModpackPreview, ModpackSource, PlanDraft } from '#lib/minecraft/types.ts';
	import { can, errorMessage, instances, upsertInstance } from '#lib/stores.svelte.ts';
	import type { Instance, Task } from '#lib/types.ts';

	let step = $state<CreateStep>('kind');
	/** El modo fácil pregunta lo justo y decide lo demás; las opciones avanzadas enseñan todos los pasos y campos. */
	let advanced = $state(false);
	let d = $state<CreateDraft>(emptyDraft());
	let software = $state<McSoftware[]>([]);
	let versions = $state<McVersion[]>([]);
	let offline = $state(false);
	let loadingVersions = $state(false);
	let versionsError = $state<string | null>(null);
	let versionQuery = $state('');
	let modpacks = $state<ModpackHit[]>([]);
	let modpackQuery = $state('');
	let packSource = $state<ModpackSource>('modrinth');
	/** CurseForge sin clave: se dice dónde ponerla. */
	let packKeyMissing = $state(false);
	let packSeq = 0;
	const SOURCES: { id: ModpackSource; name: string }[] = [
		{ id: 'modrinth', name: 'Modrinth' },
		{ id: 'curseforge', name: 'CurseForge' }
	];
	let modpacksSoon = $state(false);
	/** Pausa tras un `429` de la tienda de modpacks: mientras dura no se busca y al acabar se busca sola. */
	const packWait = new Cooldown(() => {});
	let packLimited = $state(false);
	let packRetry = $state(0);
	/** Pausa del teclado antes de buscar (el cupo es de 30 peticiones por minuto y por persona). */
	const TYPING_PAUSE_MS = 450;
	/** Lo que el servidor leyó del paquete elegido (nada se instala todavía). */
	let preview = $state<ModpackPreview | null>(null);
	const packMods = $derived(packGroups(preview?.mods));
	const serverMods = $derived(packMods.reduce((n, g) => n + (g.group === 'client' ? 0 : g.mods.length), 0));
	let previewing = $state(false);
	let previewError = $state<string | null>(null);
	let softwareError = $state<string | null>(null);
	let showErrors = $state(false);
	let creating = $state(false);
	let error = $state<string | null>(null);
	let created = $state<Instance | null>(null);
	let timer: ReturnType<typeof setInterval> | undefined;
	let ramTouched = false;
	let portTouched = false;
	let accessTouched = false;
	/** «Ayúdame a armarlo»: el borrador del asistente y lo marcado. Mientras haya plan, el servidor y la versión ya están decididos. */
	let helperOpen = $state(false);
	let planDraft = $state<PlanDraft | null>(null);
	let planPicked = $state<string[]>([]);
	/** El plan que se aprobó para crear (se copia al pulsar «Crear con este plan»; cambiar el borrador después no lo toca). */
	let plan = $state<{ draft: PlanDraft; picked: string[] } | null>(null);
	/** Lo que pasó al aplicar «quién puede entrar» cuando terminó la instalación. */
	let accessState = $state<'idle' | 'applying' | 'done' | 'failed'>('idle');

	onMount(() => {
		api.mcSoftware().then((s) => (software = s)).catch((e) => (softwareError = errorMessage(e)));
	});
	onDestroy(() => {
		clearInterval(timer);
		upload?.abort();
		packWait.stop();
	});

	const usedPorts = () => new Set(instances.list.flatMap((i) => i.ports.map((p) => p.port)));
	const ctx = $derived({ usedPorts: usedPorts(), versions });
	const errors = $derived(validateStep(step, d, ctx));
	const steps = $derived(CREATE_STEPS.filter((s) => advanced || (s !== 'network' && (s !== 'software' || d.kind === 'modpack'))));
	const idx = $derived(steps.indexOf(step));
	const options = $derived(softwareForKind(software, d.kind));
	const sw = $derived(software.find((s) => s.id === d.software));
	const visible = $derived(filterVersions(versions, versionQuery));
	const pack = $derived(modpacks.find((m) => m.id === d.modpack));
	const e = (k: keyof typeof errors) => (showErrors && errors[k] ? t(`mc.cr.err.${errors[k]}` as MessageKey) : '');

	const KINDS: { k: McCreateKind; name: MessageKey; line: MessageKey }[] = [
		{ k: 'vanilla', name: 'mc.kind.vanilla', line: 'mc.kind.vanillaLine' },
		{ k: 'plugins', name: 'mc.kind.plugins', line: 'mc.kind.pluginsLine' },
		{ k: 'mods', name: 'mc.kind.mods', line: 'mc.kind.modsLine' },
		{ k: 'modpack', name: 'mc.kind.modpack', line: 'mc.kind.modpackLine' }
	];

	function pickKind(k: McCreateKind) {
		if (d.kind === k && !plan) return;
		plan = null;
		d = { ...d, kind: k, software: '', version: '', modpack: '' };
		preview = null;
		versions = [];
		showErrors = false;
		if (!ramTouched) d.ram_mb = recommendedRam(k, d.max_players);
		if (!advanced && k !== 'modpack') pickDefaultSoftware();
	}
	/** En modo fácil: el primer software estable del tipo (Vanilla, Paper o Fabric) y su versión estable más nueva. */
	async function pickDefaultSoftware() {
		const first = softwareForKind(software, d.kind).find((s) => !s.experimental);
		if (first) await pickSoftware(first.id);
	}
	const autoRam = () => fitRam(d.kind, d.max_players, software.find((s) => s.id === d.software)?.recommended_ram_mb);
	/** Las tres respuestas sencillas a «¿quién va a entrar?», en términos de red y acceso. */
	const WHO = [
		{ id: 'house', network: 'lan', access: 'open' },
		{ id: 'anyone', network: 'home', access: 'open' },
		{ id: 'friends', network: 'home', access: 'whitelist' },
		{ id: 'approve', network: 'home', access: 'gate' }
	] as const;
	function pickWho(w: (typeof WHO)[number]) {
		d.network = w.network;
		pickAccess(w.access);
	}
	/** El plan aprobado rellena el asistente de creación (servidor, versión, memoria, jugadores, ajustes) y salta a «Recursos»: nombre, puerto y EULA los sigue decidiendo la persona. */
	function usePlan() {
		if (!planDraft) return;
		const sw = software.find((s) => s.id === planDraft!.software);
		const kind = sw?.kind ?? 'plugins';
		plan = { draft: planDraft, picked: [...planPicked] };
		advanced = true;
		d = wizardFromPlan(d, planDraft, kind);
		ramTouched = true;
		versions = [];
		preview = null;
		showErrors = false;
		helperOpen = false;
		step = 'resources';
		portTouched = false;
		proposePort();
	}
	function dropPlan() {
		plan = null;
		planDraft = null;
		planPicked = [];
		d = { ...d, kind: null, software: '', version: '', modpack: '' };
		ramTouched = false;
		advanced = false;
		step = 'kind';
	}
	let versionsSeq = 0;
	async function pickSoftware(id: string) {
		const mine = ++versionsSeq;
		d = { ...d, software: id, version: '' };
		versions = [];
		versionsError = null;
		loadingVersions = true;
		try {
			const r = await api.mcVersions(id);
			// Si mientras tanto se eligió otro, esta respuesta ya no vale.
			if (mine !== versionsSeq || d.software !== id) return;
			versions = r.versions;
			offline = r.offline;
			const first = latestStable(r.versions);
			if (first) d.version = first.id;
			if (!ramTouched) d.ram_mb = autoRam();
		} catch (err) {
			if (mine !== versionsSeq || d.software !== id) return;
			versionsError = errorMessage(err);
		} finally {
			if (mine === versionsSeq) loadingVersions = false;
		}
	}
	async function loadModpacks() {
		const mine = ++packSeq;
		try {
			const hits = await api.mcModpacks(modpackQuery, packSource);
			// Una respuesta vieja (de la otra tienda o de lo escrito antes) no pisa a la nueva.
			if (mine !== packSeq) return;
			modpacks = hits;
			modpacksSoon = false;
			packLimited = false;
			packKeyMissing = false;
		} catch (err) {
			if (mine !== packSeq) return;
			const { status, code } = err as { status?: number; code?: string };
			if (code === 'key_missing') {
				modpacks = [];
				packKeyMissing = true;
			} else if (isRateLimited(err)) {
				packLimited = true;
				packWait.start(rateWait(err));
			} else if (status === 404 || status === 501) modpacksSoon = true;
			else softwareError = errorMessage(err);
		}
	}
	function pickSource(s: ModpackSource) {
		if (packSource === s) return;
		packSource = s;
		packSeq++;
		modpacks = [];
		packKeyMissing = false;
		d.modpack = '';
		preview = null;
		previewError = null;
		showErrors = false;
	}
	$effect(() => {
		if (step !== 'software' || d.kind !== 'modpack') return;
		modpackQuery;
		packSource;
		packRetry;
		if (packWait.left > 0) return;
		const timeoutId = setTimeout(loadModpacks, modpackQuery ? TYPING_PAUSE_MS : 0);
		return () => clearTimeout(timeoutId);
	});
	function pickNetwork(m: CreateDraft['network']) {
		d.network = m;
		if (!accessTouched) d.access = recommendedAccess(m);
	}
	function pickAccess(a: AccessMode) {
		accessTouched = true;
		d.access = a;
	}
	function setPlayers(n: number) {
		d.max_players = n;
		if (!ramTouched && d.kind) d.ram_mb = autoRam();
	}

	/** Lee el paquete elegido (sin instalar nada): trae su software, su versión, la memoria que pide y los guiones que lleva. */
	async function loadPreview(): Promise<boolean> {
		if (preview && preview.token && previewFor === d.modpack) return true;
		const hit = modpacks.find((m) => m.id === d.modpack);
		if (!hit) return false;
		previewing = true;
		previewError = null;
		try {
			preview = await api.mcModpackPreview({ ...(hit.source ? { source: hit.source } : {}), id: hit.id });
			previewFor = d.modpack;
			if (!ramTouched && preview.recommended_ram_mb) d.ram_mb = preview.recommended_ram_mb;
			return true;
		} catch (err) {
			previewError = isRateLimited(err) ? t('rate.action', { n: rateWait(err) }) : errorMessage(err);
			return false;
		} finally {
			previewing = false;
		}
	}
	let previewFor = '';

	let upload: { abort(): void } | null = null;
	let uploadPct = $state<number | null>(null);
	/** Un pack propio: el servidor lo lee al recibirlo y devuelve la misma vista previa que uno de tienda. */
	async function uploadPack(input: HTMLInputElement) {
		const file = input.files?.[0];
		input.value = '';
		if (!file) return;
		previewing = true;
		previewError = null;
		preview = null;
		d.modpack = '';
		uploadPct = 0;
		try {
			const h = api.mcModpackUpload(file, (p) => (uploadPct = p.total ? Math.round((p.loaded / p.total) * 100) : 0));
			upload = h;
			preview = await h.promise;
			d.modpack = previewFor = `file:${preview.token}`;
			if (!ramTouched && preview.recommended_ram_mb) d.ram_mb = preview.recommended_ram_mb;
		} catch (err) {
			previewError = errorMessage(err);
		} finally {
			previewing = false;
			uploadPct = null;
			upload = null;
		}
	}

	async function next() {
		showErrors = true;
		// Un fallo en un campo que el modo fácil no enseña abre las opciones avanzadas para que se vea.
		if (step === 'resources' && Object.keys(errors).some((k) => k !== 'name')) advanced = true;
		if (hasErrors(errors)) return;
		if (step === 'kind' && !advanced && d.kind !== 'modpack' && !d.version) {
			await pickDefaultSoftware();
			// Sin versión que proponer (sin conexión, sin lista): se elige a mano.
			if (!d.version) {
				advanced = true;
				showErrors = false;
				step = 'software';
				return;
			}
		}
		if (step === 'software' && d.kind === 'modpack' && !(await loadPreview())) return;
		showErrors = false;
		step = steps[Math.min(idx + 1, steps.length - 1)];
		// Al llegar a «Recursos» ya se conocen los puertos ocupados: se sugiere uno libre si no lo tocó.
		if (step === 'resources' && !portTouched) proposePort();
	}
	/** Primero el libre según Colmena, al momento; luego el que diga el servidor, si la persona no tocó el campo. */
	async function proposePort() {
		d.port = suggestPort(usedPorts());
		const port = await freePort(() => api.mcSuggestPort(), usedPorts());
		if (!portTouched) d.port = port;
	}
	function back() {
		showErrors = false;
		// Con un plan, el servidor y la versión ya están decididos: «Atrás» desde «Recursos» vuelve al plan.
		if (plan && step === 'resources') {
			step = 'kind';
			helperOpen = true;
			return;
		}
		step = steps[Math.max(idx - 1, 0)];
	}

	async function create() {
		if (creating) return;
		const bad = firstInvalidStep(d, ctx);
		if (bad) {
			if (!steps.includes(bad) || bad === 'resources') advanced = true;
			step = bad;
			showErrors = true;
			return;
		}
		creating = true;
		error = null;
		try {
			const inst = plan
				? (await api.mcPlanCreate(plan.draft.id, planCreateBody(d, plan.draft, new Set(plan.picked)))).instance
				: d.kind === 'modpack' && preview
					? (await api.mcModpackInstall(buildModpackBody(d, preview.token, preview.confirm))).instance
					: await api.createInstance(buildCreateBody(d));
			upsertInstance(inst);
			created = inst;
			track(inst);
		} catch (err) {
			if (d.kind === 'modpack' && isPlanChanged(err)) {
				// El pack ya no es el que se vio (salió otra versión): no se creó nada. Se vuelve a leer y la persona decide otra vez.
				preview = null;
				previewFor = '';
				// Un archivo subido no se puede volver a leer: hay que elegirlo otra vez.
				if (!(await loadPreview())) d.modpack = '';
				error = t('seal.changed');
			} else error = isRateLimited(err) ? t('rate.action', { n: rateWait(err) }) : errorMessage(err);
		} finally {
			creating = false;
		}
	}
	/** La tarea `modpack.install` sigue después de que el servidor queda instalado: «listo» espera a que termine. */
	let packTask = $state<Task | null>(null);
	let packMisses = 0;
	const packBusy = $derived(!!packTask && (packTask.status === 'running' || packTask.status === 'queued'));
	/** ¿Ya no queda nada por esperar (listo o con fallo)? */
	async function settled(i: Instance): Promise<boolean> {
		if (i.install.status === 'failed') return true;
		if (i.install.status !== 'ready') return false;
		const taskKind = plan ? 'minecraft.plan' : d.kind === 'modpack' ? 'modpack.install' : '';
		if (!taskKind) return true;
		if (plan && plan.picked.length === 0) return true;
		const tasks = await api.listTasks(i.id).catch(() => [] as Task[]);
		packTask = tasks.find((x) => x.kind === taskKind) ?? packTask;
		if (!packTask) return ++packMisses > 5;
		return !packBusy;
	}
	async function tick(id: string) {
		try {
			const i = await api.getInstance(id);
			created = i;
			upsertInstance(i);
			if (await settled(i)) {
				clearInterval(timer);
				if (i.install.status === 'ready' && packTask?.status !== 'failed') applyAccess(i);
			}
		} catch (err) {
			clearInterval(timer);
			error = errorMessage(err);
		}
	}
	function track(first: Instance) {
		created = first;
		clearInterval(timer);
		tick(first.id);
		timer = setInterval(() => tick(first.id), 900);
	}
	/**
	 * La plantilla no tiene variable para la lista blanca (desde 26.3 viene encendida y vacía: no entra nadie), así que se aplica
	 * por la ruta de ajustes en cuanto la instalación termina. Si falla, el Resumen sigue avisando con la comprobación previa.
	 */
	async function applyAccess(i: Instance) {
		if (accessState !== 'idle') return;
		accessState = 'applying';
		try {
			// La portería es del servidor de Colmena (apaga la lista blanca por su cuenta); abierto y lista blanca son un ajuste del juego.
			if (d.access === 'gate') await api.mcAccessMode(i.id, 'gate');
			else await api.mcPutProperties(i.id, accessProperties(d));
			accessState = 'done';
		} catch {
			accessState = 'failed';
		}
	}
	async function retry() {
		if (!created) return;
		error = null;
		try {
			track(await api.instanceAction(created.id, 'install'));
		} catch (err) {
			error = errorMessage(err);
		}
	}

	// Etapas de la instalación; el texto libre de `install.step` decide en cuál va.
	const STAGES = ['java', 'server', 'world', 'ready'] as const;
	function stageOf(i: Instance): number {
		if (i.install.status === 'ready') return packBusy ? 1 : 3;
		const s = i.install.step.toLowerCase();
		if (/mundo|eula|preparando/.test(s)) return 2;
		if (/servidor|server|plugin|mod|fabric|quilt|forge|paper|purpur|folia/.test(s) && !/java/.test(s)) return 1;
		return 0;
	}
	const stage = $derived(created ? stageOf(created) : 0);
	const failed = $derived(created?.install.status === 'failed' || packTask?.status === 'failed');
	const stepText = $derived(packBusy ? (packTask ? tTaskStep(packTask) : '') : (created ? tTaskStep(created.install) : ''));
	const kindName = $derived(d.kind ? t(`mc.kind.${d.kind}` as MessageKey) : '');
	const summary = $derived([
		{ k: 'mc.cr.sum.type', v: kindName },
		{ k: 'mc.cr.sum.software', v: d.kind === 'modpack' ? (preview ? `${pack?.name ?? preview.name} · ${preview.software} ${preview.mc_version}` : (pack?.name ?? '-')) : `${sw?.name ?? '-'} ${d.version}` },
		{ k: 'mc.cr.sum.ram', v: formatMb(d.ram_mb) },
		{ k: 'mc.cr.sum.port', v: String(d.port) },
		{ k: 'mc.cr.sum.network', v: t(`mc.net.mode.${d.network}` as MessageKey) },
		{ k: 'mc.cr.sum.access', v: t(`mc.cr.access.${d.access}` as MessageKey) },
		...(plan ? [{ k: 'mc.cr.sum.items', v: plan.picked.length ? `${plan.picked.length}` : t('mc.plan.noneChosen') }] : [])
	]);
	/** Nombres de lo que el plan instalará (para la revisión). */
	const planNames = $derived(plan ? plan.draft.items.filter((i) => plan!.picked.includes(i.id)).map((i) => i.name) : []);
	const KIND_ART: Record<McCreateKind, Bloque> = { vanilla: 'cesped', plugins: 'oro', mods: 'diamante', modpack: 'tronco' };
</script>

{#snippet verdict()}
	{@const f = preview?.fit}
	{#if f}
		{@const size = (mb: number) => (mb > 0 ? formatMb(mb) : '?')}
		<div class="note fit" class:warn={f.verdict === 'tight'} class:bad={f.verdict === 'no'} role="status">
			<strong>{t(`mc.fit.${f.verdict}` as MessageKey)}</strong>
			<p>{t(`mc.fit.why.${f.why || 'ok'}` as MessageKey, { need: size(f.need_ram_mb), total: size(f.total_ram_mb), free: size(f.free_ram_mb), disk: size(f.need_disk_mb), diskFree: size(f.free_disk_mb) })}</p>
		</div>
	{/if}
{/snippet}

{#snippet modeSwitch()}
	<div class="adv" class:on={advanced}>
		<SlidersHorizontal size={26} weight="bold" />
		<span><strong>{t(advanced ? 'mc.cr.adv.on' : 'mc.cr.adv.title')}</strong><span class="muted small">{t(advanced ? 'mc.cr.adv.onHelp' : 'mc.cr.adv.help')}</span></span>
		<button type="button" class="btn" class:primary={!advanced} aria-pressed={advanced} disabled={!!plan} onclick={() => (advanced = !advanced)}>{t(advanced ? 'mc.cr.adv.off' : 'mc.cr.adv.show')}</button>
	</div>
{/snippet}

<svelte:head><title>{t('mc.cr.title')} · Colmena</title></svelte:head>

<div class="page">
	<a class="btn sm ghost back" href="/nuevo"><ArrowLeft size={16} />{t('mc.cr.otherGames')}</a>
	<div class="hero">
		<Scene seed="claro" header />
		<h1>{t('mc.cr.title')}</h1>
	</div>

	{#if !can.create}
		<div class="gap"><EmptyState title={t('wizard.adminOnlyTitle')} body={t('wizard.adminOnlyBody')}><a class="btn" href="/">{t('nav.library')}</a></EmptyState></div>
	{:else if softwareError && !software.length}
		<div class="gap"><EmptyState tone="error" title={t('mc.cr.loadError')} body={softwareError}><button class="btn" onclick={() => location.reload()}>{t('common.retry')}</button></EmptyState></div>
	{:else}
		<!-- Refero 0dd5675a-c17b-452d-a66c-a161ad111e2a – Laravel Cloud «Ship your first application» (patrón): pasos numerados en orden, con
		     marca de hecho en los pasados y el actual destacado; un solo formulario a la vez. -->
		<ol class="steps" aria-label={t('wizard.steps')}>
			{#each steps as s, i (s)}
				<li aria-current={!created && step === s ? 'step' : undefined} class:done={created || i < idx}>
					<span class="num mono">{#if created || i < idx}<Check size={12} weight="bold" />{:else}{i + 1}{/if}</span><span class="lbl">{t((s === 'resources' && !advanced ? 'mc.cr.step.name' : `mc.cr.step.${s}`) as MessageKey)}</span>
				</li>
			{/each}
		</ol>

		<div class="layout">
			<section class="main">
				{#if created}
					<div class="prog" aria-live="polite">
						<h2>{stage === 3 ? t('mc.cr.doneTitle', { name: created.name }) : failed ? t('install.failedTitle') : t('mc.cr.creating', { name: created.name })}</h2>
						<ol class="stages">
							{#each STAGES as s, i (s)}
								{@const st = failed && i === stage ? 'bad' : i < stage || stage === 3 ? 'done' : i === stage ? 'now' : 'todo'}
								<li data-st={st} data-ready={s === 'ready'}>
									<span class="mk" aria-hidden="true">{#if st === 'done'}<Check size={14} weight="bold" />{/if}</span>
									<span class="lb">{t(`mc.cr.stage.${s}` as MessageKey)}</span>
									{#if st === 'now'}<span class="step dim">{stepText}</span><span class="indet" role="progressbar" aria-label={t(`mc.cr.stage.${s}` as MessageKey)}></span>{/if}
								</li>
							{/each}
						</ol>
						{#if failed}<p class="err" role="alert">{packTask?.status === 'failed' ? tSavedError(packTask) : tSavedError(created.install) || t('install.failedBody')}</p>{/if}
						{#if stage === 3 && accessState === 'failed'}<p class="note warn" role="status">{t('mc.cr.accessFailed')}</p>{/if}
						{#if stage === 3 && accessState === 'done' && d.access === 'gate'}<p class="note" role="status">{t('mc.cr.accessGateDone')}</p>{/if}
						{#if stage === 3 && accessState === 'done' && d.access === 'whitelist'}<p class="note warn" role="status">{t('mc.cr.accessWhitelistDone')}</p>{/if}
						{#if packTask?.status === 'failed'}<p class="note warn" role="status">{plan ? t('mc.plan.taskFailed') : t('mc.cr.packFailed')}</p>{/if}
						{#if plan && stage === 3 && packTask?.message}<p class="note" role="status">{tTaskMessage(packTask)}</p>{/if}
						{#if error}<p class="err" role="alert">{error}</p>{/if}
						<div class="foot">
							{#if failed && packTask?.status !== 'failed'}<button class="btn primary" onclick={retry}>{t('install.retry')}</button>{/if}
							<a class="btn" class:primary={stage === 3} aria-disabled={stage !== 3} href="/i/{created.id}" onclick={(ev) => stage !== 3 && ev.preventDefault()}>{t('wizard.open')}</a>
							<a class="btn" href="/">{t('nav.library')}</a>
						</div>
					</div>
				{:else if step === 'kind' && helperOpen}
					<PlanHelper bind:draft={planDraft} bind:picked={planPicked} onuse={usePlan} onclose={() => (helperOpen = false)} />
				{:else if step === 'kind'}
					<!-- Refero 0dd5675a-c17b-452d-a66c-a161ad111e2a (patrón de pasos): la ayuda es un camino aparte, arriba, para quien no sabe por dónde empezar. -->
					<button class="help" onclick={() => (helperOpen = true)}>
						<Sparkle size={20} />
						<span class="htxt"><strong>{t('mc.plan.cta')}</strong><span class="muted">{plan ? t('mc.plan.ctaHave') : t('mc.plan.ctaLead')}</span></span>
						<span class="arr" aria-hidden="true">→</span>
					</button>
					<h2>{t('mc.cr.kindTitle')}</h2>
					<p class="muted lead">{t('mc.cr.kindLead')}</p>
					<div class="tiles" role="radiogroup" aria-label={t('mc.cr.kindTitle')} aria-describedby={e('kind') ? 'kind-e' : undefined}>
						{#each KINDS as o (o.k)}
							<label class="tile" class:on={d.kind === o.k}>
								<input type="radio" class="sr-only" name="kind" checked={d.kind === o.k} onchange={() => pickKind(o.k)} />
								<Block class="bk" name={KIND_ART[o.k]} width={56} />
									<span class="tn">{t(o.name)}</span>
								<span class="tl">{t(o.line)}</span>
							</label>
						{/each}
					</div>
					{#if e('kind')}<p class="err" id="kind-e" role="alert">{e('kind')}</p>{/if}
					{#if !advanced}
						<div class="field">
							<label for="q-players">{t('mc.cr.q.players')}</label>
							<select id="q-players" class="input" value={d.max_players} onchange={(ev) => setPlayers(Number(ev.currentTarget.value))}>
								{#each [5, 10, 20, 40, 80] as n (n)}<option value={n}>{t('mc.cr.q.playersN', { n })}</option>{/each}
							</select>
						</div>
						<h3 class="sub" id="q-mode">{t('mc.cr.q.mode')}</h3>
						<div class="list" role="radiogroup" aria-labelledby="q-mode">
							{#each ['survival', 'creative'] as const as m (m)}
								<label class="opt" class:on={d.gamemode === m}>
									<input type="radio" class="sr-only" name="q-gamemode" checked={d.gamemode === m} onchange={() => (d.gamemode = m)} />
									<span class="otxt"><strong>{t(`mc.mode.${m}`)}</strong><span class="muted small">{t(`mc.cr.q.mode.${m}`)}</span></span>
								</label>
							{/each}
						</div>
						<h3 class="sub" id="q-who">{t('mc.cr.q.who')}</h3>
						<div class="list" role="radiogroup" aria-labelledby="q-who">
							{#each WHO as w (w.id)}
								{@const on = d.network === w.network && d.access === w.access}
								<label class="opt" class:on>
									<input type="radio" class="sr-only" name="q-who" checked={on} onchange={() => pickWho(w)} />
									<span class="otxt"><strong>{t(`mc.cr.q.who.${w.id}`)}</strong><span class="muted small">{t(`mc.cr.q.who.${w.id}.help`)}</span></span>
								</label>
							{/each}
						</div>
						{#if d.access === 'whitelist'}<p class="note warn" role="status">{t('mc.cr.accessWhitelistWarn')}</p>{/if}
					{/if}
					{@render modeSwitch()}
				{:else if step === 'software' && d.kind === 'modpack'}
					<h2>{t('mc.cr.packTitle')}</h2>
					<p class="muted lead">{t('mc.cr.packLead')}</p>
					<div class="field">
						<label for="mp-file">{t('mc.cr.packFile')}</label>
						<input id="mp-file" class="input" type="file" accept=".zip,.mrpack" disabled={previewing} onchange={(ev) => uploadPack(ev.currentTarget)} />
						<p class="hint">{t('mc.cr.packFileHelp')}</p>
					</div>
					{#if uploadPct !== null}
						<div class="progress" role="progressbar" aria-label={t('mc.cr.packFile')} aria-valuemin="0" aria-valuemax="100" aria-valuenow={uploadPct}><i style="width:{uploadPct}%"></i></div>
					{:else if preview && d.modpack.startsWith('file:')}
						<p class="note" role="status">{t('mc.cr.packFileReady', { name: preview.name })}</p>
					{/if}
					{#if modpacksSoon}
						<ComingSoon title={t('mc.cr.packSoonTitle')} body={t('mc.cr.packSoonBody')}><button class="btn" onclick={() => { pickKind('mods'); }}>{t('mc.cr.packUseMods')}</button></ComingSoon>
					{:else}
						<div class="seg" role="group" aria-label={t('mc.ct.source')}>
					{#each SOURCES as s (s.id)}
						<button type="button" class="btn" class:on={packSource === s.id} aria-pressed={packSource === s.id} disabled={previewing} onclick={() => pickSource(s.id)}>{s.name}</button>
					{/each}
				</div>
				<div class="field"><label for="mp-q">{t('mc.ct.search')}</label><input id="mp-q" class="input" type="search" bind:value={modpackQuery} autocomplete="off" /></div>
						{#if packKeyMissing}
					<div class="note warn" role="status"><strong>{t('mc.ct.cfTitle')}</strong> {t('mc.ct.cfBody')} <a href={CURSEFORGE_SETTINGS_PATH}>{t('mc.ct.cfAdd')}</a></div>
				{:else if packLimited}
							<RateLimitNote left={packWait.left} total={packWait.total} onretry={() => ((packLimited = false), packRetry++)} />
						{:else if modpacks.length === 0}
							<EmptyState title={t('mc.ct.noResults')} body={t('mc.ct.noResultsBody')} />
						{:else}
							<div class="list" role="radiogroup" aria-label={t('mc.cr.packTitle')}>
								{#each modpacks as m (m.id)}
									<label class="opt" class:on={d.modpack === m.id}>
										<input type="radio" class="sr-only" name="pack" checked={d.modpack === m.id} onchange={() => (d.modpack = m.id)} />
										<span class="otxt"><strong>{m.name}</strong><span class="muted small">{m.summary}</span><span class="dim small mono">{m.loader} · {m.mc_version}{#if m.mods > 0} · {t('mc.cr.modsN', { n: m.mods })}{/if}</span></span>
									</label>
								{/each}
							</div>
						{/if}
						{#if e('modpack')}<p class="err" role="alert">{e('modpack')}</p>{/if}
					{/if}
					{#if previewing}<p class="note" role="status">{t('mc.cr.packReading')}</p>{/if}
					{#if previewError}<p class="err" role="alert">{previewError}</p>{/if}
				{:else if step === 'software'}
					<h2>{t('mc.cr.swTitle')}</h2>
					<div class="list" role="radiogroup" aria-label={t('mc.cr.swTitle')}>
						{#each options as s (s.id)}
							<label class="opt" class:on={d.software === s.id}>
								<input type="radio" class="sr-only" name="sw" checked={d.software === s.id} onchange={() => pickSoftware(s.id)} />
								<span class="otxt"><strong>{s.name}{#if s.experimental} <span class="exp">{t('mc.cr.experimental')}</span>{/if}</strong><span class="muted small">{tSoftware(s.id, s.description)}</span></span>
							</label>
						{/each}
					</div>
					{#if e('software')}<p class="err" role="alert">{e('software')}</p>{/if}

					{#if d.software}
						<h2 class="vh">{t('mc.cr.versionTitle')}</h2>
						{#if offline}<p class="note warn" role="status">{t('mc.cr.offline')}</p>{/if}
						{#if versionsError}
							<EmptyState tone="error" title={t('mc.cr.versionsError')} body={versionsError}><button class="btn" onclick={() => pickSoftware(d.software)}>{t('common.retry')}</button></EmptyState>
						{:else if loadingVersions}
							<div class="skeleton" style="height:160px"></div>
						{:else}
							<div class="vtools">
								<input class="input" type="search" bind:value={versionQuery} placeholder={t('mc.cr.versionSearch')} aria-label={t('mc.cr.versionSearch')} autocomplete="off" />
							</div>
							{#if visible.length === 0}
								<p class="muted">{t('console.noMatch')}</p>
							{:else}
								<div class="vlist" role="radiogroup" aria-label={t('mc.cr.versionTitle')}>
									{#each visible as v (v.id)}
										<label class="vrow" class:on={d.version === v.id} class:off={!v.stable}>
											<input type="radio" class="sr-only" name="ver" checked={d.version === v.id} disabled={!v.stable} aria-describedby={v.stable ? undefined : `vw-${v.id}`} onchange={() => (d.version = v.id)} />
											<span class="mono vid">{v.id}</span>
											<span class="vtag" class:unstable={!v.stable}>{v.stable ? t('mc.cr.stable') : t('mc.cr.unstable')}</span>
											<span class="dim small">Java {v.java_major}</span>
											{#if !v.stable}<span class="vwhy small" id="vw-{v.id}">{t('mc.cr.unstableWhy', { name: sw?.name ?? '' })}</span>{/if}
										</label>
									{/each}
								</div>
							{/if}
						{/if}
						{#if e('version')}<p class="err" role="alert">{e('version')}</p>{/if}
					{/if}
				{:else if step === 'resources'}
					<h2>{advanced ? t('mc.cr.resTitle') : t('mc.cr.nameTitle')}</h2>
					{#if d.kind === 'modpack'}{@render verdict()}{/if}
					<form class="form" onsubmit={(ev) => { ev.preventDefault(); next(); }} novalidate>
						<div class="field">
							<label for="c-name">{t('settings.name')}</label>
							<input id="c-name" class="input" bind:value={d.name} maxlength="60" placeholder={t('wizard.namePh')} aria-invalid={e('name') ? 'true' : undefined} aria-describedby="c-name-h" autocomplete="off" />
							<p class={e('name') ? 'err' : 'hint'} id="c-name-h">{e('name') || t('settings.nameHelp')}</p>
						</div>
						{#if advanced}
						<div class="field">
							<label for="c-ram">{t('settings.ram')} <span class="mono">{formatMb(d.ram_mb)}</span></label>
							<input id="c-ram" class="range" type="range" min={MIN_RAM_MB} max={Math.min(MAX_RAM_MB, 16384)} step="512" value={d.ram_mb} aria-valuetext={formatMb(d.ram_mb)} oninput={(ev) => { ramTouched = true; d.ram_mb = Number(ev.currentTarget.value); }} />
							<p class={e('ram_mb') ? 'err' : 'hint'}>
								{e('ram_mb') || t('mc.cr.ramHelp', { size: formatMb(recommendedRam(d.kind, d.max_players)) })}
								{#if d.ram_mb !== recommendedRam(d.kind, d.max_players)}<button type="button" class="arrow-link" onclick={() => { ramTouched = false; d.ram_mb = recommendedRam(d.kind, d.max_players); }}>{t('mc.cr.useRecommended')}</button>{/if}
							</p>
							{#if lowDistance(d)}<p class="hint" role="status">{t('mc.cr.lowDistance', { n: lowDistance(d) ?? 10 })}</p>{/if}
						</div>
						<div class="two">
							<div class="field">
								<label for="c-port">{t('mc.cr.port')}</label>
								<input id="c-port" class="input mono" type="number" inputmode="numeric" bind:value={d.port} oninput={() => (portTouched = true)} aria-invalid={e('port') ? 'true' : undefined} aria-describedby="c-port-h" />
								<p class={e('port') ? 'err' : 'hint'} id="c-port-h">{e('port') || t('mc.cr.portHelp')}</p>
							</div>
							<div class="field">
								<label for="c-players">{t('field.players')}</label>
								<input id="c-players" class="input mono" type="number" inputmode="numeric" value={d.max_players} oninput={(ev) => setPlayers(Number(ev.currentTarget.value))} aria-invalid={e('max_players') ? 'true' : undefined} />
								{#if e('max_players')}<p class="err">{e('max_players')}</p>{/if}
							</div>
						</div>
						<div class="field">
							<label for="c-motd">{t('mc.cr.motd')}</label>
							<input id="c-motd" class="input" bind:value={d.motd} aria-invalid={e('motd') ? 'true' : undefined} autocomplete="off" />
							{#if e('motd')}<p class="err">{e('motd')}</p>{/if}
						</div>
						<details class="more">
							<summary>{t('mc.cr.moreOpts')}</summary>
							<div class="morebody">
								<fieldset class="pick">
									<legend>{t('mc.ov.difficulty')}</legend>
									<div class="seg">
										{#each ['peaceful', 'easy', 'normal', 'hard'] as const as o (o)}
											<label class="pill" class:on={d.difficulty === o}>
												<input type="radio" class="sr-only" name="c-diff" value={o} bind:group={d.difficulty} />{t(`mc.diff.${o}` as MessageKey)}
											</label>
										{/each}
									</div>
								</fieldset>
								<fieldset class="pick">
									<legend>{t('mc.ov.mode')}</legend>
									<div class="seg">
										{#each ['survival', 'creative', 'adventure'] as const as o (o)}
											<label class="pill" class:on={d.gamemode === o}>
												<input type="radio" class="sr-only" name="c-mode" value={o} bind:group={d.gamemode} />{t(`mc.mode.${o}` as MessageKey)}
											</label>
										{/each}
									</div>
								</fieldset>
								{#if can.admin}<div class="field"><label for="c-jvm">{t('mc.cr.jvm')}</label>
									<select id="c-jvm" class="input" bind:value={d.jvm_profile}><option value="recommended">{t('mc.cr.jvmRec')}</option><option value="advanced">{t('mc.cr.jvmAdv')}</option></select>
									<p class="hint">{t('mc.cr.jvmHelp')}</p></div>{/if}
								{#if !plan && can.admin}<FolderField id="c-dir" bind:value={d.dir} />{/if}
							</div>
						</details>
						{/if}
					</form>
					{@render modeSwitch()}
				{:else if step === 'eula'}
					<h2>{t('mc.cr.eulaTitle')}</h2>
					<p class="lead">{t('mc.cr.eulaLead')}</p>
					<p><a class="arrow-link" href={EULA_URL} target="_blank" rel="noopener noreferrer">{t('mc.cr.eulaLink')} <ArrowSquareOut size={15} /></a></p>
					<label class="check eula"><input type="checkbox" bind:checked={d.eula} aria-invalid={e('eula') ? 'true' : undefined} aria-describedby="eula-h" />{t('mc.cr.eulaCheck')}</label>
					<p class={e('eula') ? 'err' : 'hint'} id="eula-h" role={e('eula') ? 'alert' : undefined}>{e('eula') || t('mc.cr.eulaHelp')}</p>
					<p class="hint">{t('mc.cr.notAffiliated')}</p>
				{:else if step === 'network'}
					<h2>{t('mc.cr.accessTitle')}</h2>
					<p class="muted lead">{t('mc.cr.accessLead')}</p>
					<h3 class="sub" id="net-h">{t('mc.cr.netTitle')}</h3>
					<div class="list" role="radiogroup" aria-labelledby="net-h">
						{#each ['home', 'tunnel', 'lan'] as m (m)}
							{@const off = m === 'tunnel'}
							<label class="opt" class:on={d.network === m} class:off>
								<input type="radio" class="sr-only" name="net" checked={d.network === m} disabled={off} onchange={() => pickNetwork(m as CreateDraft['network'])} />
								<span class="otxt"><strong>{t(`mc.net.mode.${m}` as MessageKey)}{#if off} <span class="exp">{t('mc.cr.tunnelLater')}</span>{/if}</strong><span class="muted small">{t(`mc.net.mode.${m}.help` as MessageKey)}</span></span>
							</label>
						{/each}
					</div>
					<h3 class="sub" id="acc-h">{t('mc.cr.accessWho')}</h3>
					<div class="list" role="radiogroup" aria-labelledby="acc-h">
						{#each ['open', 'whitelist', 'gate'] as a (a)}
							<label class="opt" class:on={d.access === a}>
								<input type="radio" class="sr-only" name="access" checked={d.access === a} onchange={() => pickAccess(a as AccessMode)} />
								<span class="otxt"><strong>{t(`mc.cr.access.${a}` as MessageKey)}{#if recommendedAccess(d.network) === a} <span class="rec">{t('mc.cr.recommended')}</span>{/if}</strong><span class="muted small">{t(`mc.cr.access.${a}.help` as MessageKey)}</span></span>
							</label>
						{/each}
					</div>
					{#if d.access === 'whitelist'}<p class="note warn" role="status">{t('mc.cr.accessWhitelistWarn')}</p>{/if}
					<label class="check"><input type="checkbox" bind:checked={d.online_mode} />{t('mc.cr.online')}</label>
					<p class="note" class:warn={!d.online_mode} role="status">{d.online_mode ? t('mc.cr.accessOpenOnline') : t('mc.cr.accessOpenOffline')}</p>
				{:else if step === 'review'}
					<h2>{t('mc.cr.reviewTitle')}</h2>
					<dl class="sum">
						<div><dt>{t('settings.name')}</dt><dd>{d.name.trim()}</dd></div>
						{#each summary as r (r.k)}<div><dt>{t(r.k as MessageKey)}</dt><dd class="mono">{r.v}</dd></div>{/each}
						<div><dt>{t('mc.cr.sum.eula')}</dt><dd>{d.eula ? t('wizard.yes') : t('wizard.no')}</dd></div>
					</dl>
					{#if plan && planNames.length}<p class="note" role="status">{t('mc.plan.willInstall', { list: planNames.join(', ') })}</p>{/if}
					{#if d.kind === 'modpack' && preview}
						<div class="packinfo">
							{@render verdict()}
							{#if packMods.length}
								<div>
									<p class="packhead">{t('mc.pk.toInstall', { n: serverMods })}{#if preview.server_pack}{' '}{t('mc.pk.serverPack')}{/if}</p>
									{#each packMods as g (g.group)}
										<ModReasons title={t(`mc.pk.group.${g.group}` as MessageKey, { n: g.mods.length })} help={t(`mc.pk.help.${g.group}` as MessageKey)} mods={g.mods} open={g.group === 'client'} />
									{/each}
								</div>
							{:else}
								<p>{t('mc.cr.packInfo', { files: preview.files, client: preview.client_only })}</p>
							{/if}
							{#each preview.warnings as w, i (i)}<p class="note warn" role="status">{tModpackWarning(w)}</p>{/each}
							{#if preview.manual?.length}
							<div class="note warn" role="status">
								<p>{t('mc.cr.packManual', { n: preview.manual.length })}</p>
								<ul>
									{#each preview.manual as m (m.url + m.file)}
										{@const href = safeHref(m.url)}
										<li>{m.name} · <span class="mono">{m.file}</span>{#if href} · <a {href} target="_blank" rel="noopener noreferrer">{t('mc.cr.packManualOpen')}</a>{/if}</li>
									{/each}
								</ul>
							</div>
						{/if}
						{#if preview.scripts.length}
								<details class="more">
									<summary>{t('mc.cr.packScripts', { n: preview.scripts.length })}</summary>
									<p class="hint">{t('mc.cr.packScriptsHelp')}</p>
									{#each preview.scripts as sc (sc.path)}
										<p class="mono small">{sc.path}</p>
										<pre class="script">{sc.text}{sc.truncated ? '\n…' : ''}</pre>
									{/each}
								</details>
							{/if}
						</div>
					{/if}
					<p class="hint">{t('mc.cr.reviewHelp')}</p>
					{#if error}<p class="err" role="alert">{error}</p>{/if}
				{/if}

				{#if plan && !created && step !== 'kind'}
					<p class="note planbar" role="status"><Sparkle size={14} /> <span>{t('mc.plan.active', { summary: tPlanSummary(plan.draft), n: plan.picked.length })}</span> <button class="btn sm ghost" onclick={dropPlan}>{t('mc.plan.drop')}</button></p>
				{/if}

				{#if !created && !(step === 'kind' && helperOpen)}
					<div class="nav">
						<button class="btn" disabled={idx === 0} onclick={back}>{t('wizard.back')}</button>
						{#if step !== 'review'}
							<button class="btn primary" onclick={next} disabled={previewing || loadingVersions}>{previewing ? t('mc.cr.packReadingBtn') : t('wizard.next')}</button>
						{:else}
							<button class="btn primary" disabled={creating} onclick={create}>{creating ? t('wizard.creatingBtn') : t('mc.cr.create')}</button>
						{/if}
					</div>
				{/if}
			</section>

			<aside class="side" aria-label={t('wizard.preview')}>
				<div class="stick">
					<h3>{t('mc.cr.yourServer')}</h3>
					<dl class="facts">
						{#each summary as r (r.k)}<div><dt class="dim">{t(r.k as MessageKey)}</dt><dd class="mono">{r.v || '-'}</dd></div>{/each}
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
	/* Pasos en casillas cuadradas: el actual en verde con relieve, los hechos con marca. */
	.steps {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
		margin: 20px 0 26px;
		padding: 0;
		list-style: none;
	}
	.steps li {
		display: flex;
		align-items: center;
		gap: 8px;
		padding: 0 16px 0 6px;
		min-height: 40px;
		border-radius: var(--r-ctl);
		background: var(--card);
		color: var(--dim);
		font-size: 14px;
		font-weight: 700;
		min-width: 0;
	}
	.steps li[aria-current='step'] {
		background: var(--accent-fill);
		box-shadow: var(--bevel);
		color: var(--on-accent);
	}
	.steps li.done {
		color: var(--text);
	}
	.num {
		display: inline-grid;
		place-items: center;
		flex: none;
		width: 28px;
		height: 28px;
		border-radius: var(--r-ctl);
		background: var(--control);
		color: var(--text);
		font-size: 13px;
	}
	.lbl {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	@media (max-width: 720px) {
		.steps {
			flex-wrap: nowrap;
			gap: 6px;
		}
		.steps li:not([aria-current='step']) .lbl {
			display: none;
		}
		.steps li:not([aria-current='step']) {
			padding: 0 6px;
		}
	}
	.hero {
		position: relative;
		display: flex;
		align-items: flex-end;
		min-height: 200px;
		margin-top: 6px;
		padding: 18px 24px;
		border: 2px solid var(--line-dark);
		border-bottom: 4px solid var(--accent);
		overflow: hidden;
		background: #7fdff7;
	}
	.hero :global(canvas) {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
		object-fit: cover;
		object-position: 50% 45%;
	}
	.hero::after {
		content: '';
		position: absolute;
		inset: 0;
		background: linear-gradient(to top right, rgb(8 10 9 / 0.88) 0%, rgb(8 10 9 / 0.5) 40%, transparent 68%);
	}
	.hero h1 {
		position: relative;
		z-index: 1;
		color: #fff;
		text-shadow: 0 3px 0 rgb(0 0 0 / 0.5);
	}
	@media (max-width: 640px) {
		.hero {
			min-height: 150px;
			padding: 12px 14px;
		}
	}
	.layout {
		display: grid;
		grid-template-columns: minmax(0, 1fr) 280px;
		gap: 48px;
		align-items: start;
	}
	@media (max-width: 960px) {
		.layout {
			grid-template-columns: minmax(0, 1fr);
		}
		.side {
			display: none;
		}
	}
	.main {
		display: grid;
		gap: 16px;
		max-width: 720px;
	}
	h2 {
		font-size: 27px;
	}
	.lead {
		max-width: 60ch;
	}
	/* Refero 5b6fe855-d622-4ed8-a989-5062996487dd – IFTTT: «Feature card», elegida con contorno verde y marca de visto. */
	.tiles {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 12px;
	}
	@media (max-width: 560px) {
		.tiles {
			grid-template-columns: minmax(0, 1fr);
		}
	}
	.tile {
		position: relative;
		display: grid;
		grid-template-columns: 64px minmax(0, 1fr);
		gap: 4px 14px;
		align-content: center;
		padding: 18px;
		min-height: 120px;
		border: 3px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--card);
		cursor: pointer;
		transition:
			border-color var(--t),
			background var(--t),
			transform var(--t);
	}
	.tile:hover {
		border-color: var(--edge-hover);
		transform: translateY(-2px);
	}
	.tile.on {
		border-color: var(--accent);
		background: var(--tint);
	}
	.tile.on::after {
		content: '✓';
		position: absolute;
		top: 10px;
		right: 10px;
		display: grid;
		place-items: center;
		width: 26px;
		height: 26px;
		border-radius: var(--r-ctl);
		background: var(--accent-fill);
		color: var(--on-accent);
		font-weight: 800;
	}
	:global(.bk) {
		grid-row: span 2;
		align-self: center;
		width: 64px;
		height: auto;
	}
	.tile:has(input:focus-visible),
	.opt:has(input:focus-visible),
	.vrow:has(input:focus-visible),
	.pill:has(input:focus-visible) {
		outline: 3px solid var(--accent);
		outline-offset: 2px;
	}
	.tn {
		font-family: var(--display);
		font-size: 24px;
		font-weight: 400;
		align-self: end;
		padding-right: 24px;
	}
	.tl {
		font-size: 14px;
		color: var(--muted);
		align-self: start;
	}
	.list {
		display: grid;
		gap: 8px;
	}
	/* Cada opción es una fila propia con su botón redondo: se ve de lejos que se elige. */
	.opt {
		display: flex;
		align-items: flex-start;
		gap: 14px;
		padding: 14px 18px;
		border: 2px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--card);
		cursor: pointer;
		transition:
			background var(--t),
			border-color var(--t);
	}
	.opt::before {
		content: '';
		flex: none;
		width: 22px;
		height: 22px;
		margin-top: 1px;
		border-radius: var(--r-ctl);
		border: 2px solid var(--edge-hover);
		background: var(--well);
	}
	.opt:hover {
		border-color: var(--edge-hover);
	}
	.opt.on {
		background: var(--tint);
		border-color: var(--accent);
	}
	.opt.on::before {
		border: 7px solid var(--accent);
		background: var(--on-accent);
	}
	.opt.off {
		opacity: 0.55;
		cursor: not-allowed;
	}
	.otxt {
		display: grid;
		gap: 2px;
	}
	.otxt strong {
		font-weight: 700;
	}
	.pick {
		margin: 0;
		padding: 0;
		border: 0;
		min-width: 0;
	}
	.pick legend {
		padding: 0;
		margin-bottom: 8px;
		font-size: 15px;
		font-weight: 700;
	}
	.pick .seg {
		border-radius: var(--r-card);
	}
	.pill {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		flex: 1 1 auto;
		min-height: 44px;
		padding: 0 18px;
		border-radius: var(--r-ctl);
		color: var(--muted);
		font-weight: 700;
		cursor: pointer;
	}
	.pill:hover {
		background: var(--control);
		color: var(--text);
	}
	.pill.on {
		box-shadow: var(--bevel);
		background: var(--accent-fill);
		color: var(--on-accent);
	}
	.small {
		font-size: 13px;
	}
	.exp {
		font-size: 11.5px;
		font-weight: 400;
		color: var(--warn-text);
		border: 1px solid color-mix(in srgb, var(--warn-text) 45%, transparent);
		border-radius: 4px;
		padding: 0 6px;
		margin-left: 6px;
	}
	.vh {
		margin-top: 12px;
		font-size: 17px;
	}
	.vtools {
		display: flex;
		gap: 16px;
		align-items: center;
		flex-wrap: wrap;
	}
	.vtools .input {
		flex: 1 1 200px;
		min-width: 0;
	}
	.vlist {
		display: flex;
		flex-direction: column;
		max-height: 260px;
		overflow-y: auto;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
	}
	.vrow {
		display: flex;
		align-items: center;
		gap: 12px;
		min-height: 44px;
		padding: 0 14px;
		border-bottom: 1px solid var(--rule);
		cursor: pointer;
	}
	.vrow:last-child {
		border-bottom: 0;
	}
	.vrow:hover {
		background: var(--card);
	}
	.vrow.on {
		background: var(--tint);
		box-shadow: inset 2px 0 0 var(--accent);
	}
	.vrow {
		flex: none;
		flex-wrap: wrap;
		padding-block: 6px;
	}
	.vrow.off {
		opacity: 0.6;
		cursor: not-allowed;
	}
	.vrow.off:hover {
		background: transparent;
	}
	.vwhy {
		flex: 1 1 100%;
		color: var(--muted);
		padding-bottom: 4px;
	}
	.vid {
		min-width: 90px;
	}
	.fit p {
		margin: 4px 0 0;
	}
	/* Refero afd725f0-1182-48bc-be7a-7e643412f1a9 – Lightdash: «Hatched interlude» (trama diagonal a 135deg). */
	.adv {
		display: flex;
		align-items: center;
		gap: 14px;
		flex-wrap: wrap;
		margin-top: 8px;
		padding: 18px;
		border: 2px solid var(--sun);
		border-radius: var(--r-card);
		background: repeating-linear-gradient(135deg, transparent 0 6px, color-mix(in srgb, var(--sun) 14%, transparent) 6px 12px), var(--card);
		font-size: 14px;
	}
	.adv.on {
		border-color: var(--accent);
	}
	.adv > span {
		display: grid;
		gap: 2px;
		flex: 1 1 220px;
	}
	.adv strong {
		font-size: 16px;
	}
	.packinfo {
		display: grid;
		gap: 10px;
	}
	.packhead {
		margin: 0 0 10px;
	}
	.script {
		margin: 0 0 10px;
		padding: 10px 12px;
		background: var(--well);
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		overflow-x: auto;
		font-size: 12.5px;
		max-height: 220px;
	}
	.sub {
		font-size: 16px;
		margin: 10px 0 0;
	}
	.rec {
		font-size: 11.5px;
		color: var(--ok);
		border: 1px solid currentColor;
		border-radius: 4px;
		padding: 0 6px;
		margin-left: 6px;
		font-weight: 400;
	}
	.vtag {
		font-size: 12px;
		color: var(--ok);
	}
	.vtag.unstable {
		color: var(--warn-text);
	}
	.form {
		display: grid;
		gap: 18px;
	}
	.two {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 14px;
	}
	@media (max-width: 560px) {
		.two {
			grid-template-columns: minmax(0, 1fr);
		}
	}
	.range {
		width: 100%;
		accent-color: var(--accent-fill);
		min-height: 32px;
	}
	.more summary {
		cursor: pointer;
		width: fit-content;
		min-height: 44px;
		display: flex;
		align-items: center;
		gap: 10px;
		padding: 0 18px;
		list-style: none;
		border: 2px solid var(--edge);
		border-radius: var(--r-ctl);
		background: var(--control);
		font-weight: 700;
	}
	.more summary::after {
		content: '+';
		font-size: 20px;
		color: var(--accent-text);
	}
	.more[open] summary::after {
		content: '−';
	}
	.morebody {
		display: grid;
		gap: 18px;
		padding-top: 14px;
	}
	.eula {
		margin-top: 4px;
	}
	.sum {
		display: grid;
		margin: 0;
		border-top: 1px solid var(--rule);
	}
	.sum > div {
		display: flex;
		justify-content: space-between;
		gap: 16px;
		padding: 10px 0;
		border-bottom: 1px solid var(--rule);
		font-size: 14px;
	}
	dt {
		color: var(--dim);
	}
	dd {
		margin: 0;
		text-align: right;
	}
	.nav {
		display: flex;
		justify-content: space-between;
		margin-top: 12px;
	}
	.stick {
		position: sticky;
		top: 80px;
		display: grid;
		gap: 10px;
		padding-left: 20px;
		border-left: 1px solid var(--rule);
	}
	.stick h3 {
		font-size: 13px;
		font-weight: 500;
		color: var(--muted);
	}
	.facts {
		margin: 0;
		display: grid;
		gap: 8px;
	}
	.facts > div {
		display: grid;
		gap: 0;
		font-size: 13px;
	}
	.facts dd {
		text-align: left;
		overflow-wrap: anywhere;
	}
	.prog {
		display: grid;
		gap: 16px;
	}
	.stages {
		display: grid;
		gap: 0;
		border-left: 1px solid var(--edge);
		margin-left: 10px;
	}
	.stages li {
		position: relative;
		display: grid;
		grid-template-columns: auto 1fr;
		gap: 4px 14px;
		padding: 10px 0 14px 20px;
		color: var(--dim);
	}
	.stages li[data-st='now'] {
		color: var(--text);
	}
	.stages li[data-st='done'] {
		color: var(--muted);
	}
	.mk {
		position: absolute;
		left: -11px;
		top: 11px;
		display: grid;
		place-items: center;
		width: 20px;
		height: 20px;
		border-radius: 50%;
		border: 1px solid var(--edge);
		background: var(--canvas);
		color: var(--ok);
	}
	li[data-st='done'] .mk {
		background: var(--control);
	}
	li[data-st='now'] .mk {
		border-color: var(--accent);
	}
	li[data-st='bad'] .mk {
		border-color: var(--bad);
	}
	/* «Listo» en ámbar: solo cuando la instalación terminó de verdad (--ready es el color de «listo», nunca decoración). */
	li[data-ready='true'][data-st='done'] {
		color: var(--ready);
	}
	li[data-ready='true'][data-st='done'] .mk {
		border-color: var(--ready);
		color: var(--ready);
	}
	.lb {
		grid-column: 2;
	}
	.step {
		grid-column: 2;
		font-size: 13px;
	}
	.indet {
		grid-column: 2;
		max-width: 260px;
		height: 4px;
		border-radius: 2px;
		background: linear-gradient(90deg, var(--rule) 30%, var(--accent) 50%, var(--rule) 70%);
		background-size: 200% 100%;
		animation: shimmer 1.6s linear infinite;
	}
	.foot {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
	}
	a[aria-disabled='true'] {
		opacity: 0.45;
		cursor: not-allowed;
	}
	.help {
		display: flex;
		align-items: center;
		gap: 14px;
		width: 100%;
		margin-bottom: 18px;
		padding: 14px 18px;
		text-align: left;
		color: var(--text);
		background: var(--tint);
		border: 2px solid var(--accent);
		border-radius: var(--r-card);
		cursor: pointer;
		min-height: 44px;
		transition: background var(--t), border-color var(--t);
	}
	.help:hover {
		background: color-mix(in srgb, var(--accent) 22%, var(--card));
	}
	.help:focus-visible {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	.help :global(svg) {
		color: var(--accent-text);
		flex: none;
	}
	.htxt {
		display: grid;
		gap: 2px;
		flex: 1;
		font-size: 14px;
	}
	.htxt strong {
		font-weight: 500;
		font-size: 15px;
	}
	.planbar {
		display: flex;
		align-items: center;
		gap: 8px;
		flex-wrap: wrap;
		margin: 14px 0 0;
	}
	.planbar span {
		flex: 1;
		min-width: 0;
		overflow-wrap: anywhere;
	}
</style>
