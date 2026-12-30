<script lang="ts">
	import ShieldCheck from 'phosphor-svelte/lib/ShieldCheck';
	import Panel from '#lib/components/Panel.svelte';
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { ROLE_KEY } from '#lib/perms.ts';
	import { errorMessage, session, toast } from '#lib/stores.svelte.ts';
	import type { Role, Security } from '#lib/types.ts';
	import { isProofNeeded } from '#lib/errors.ts';
	import type { AdminProof } from '#lib/types.ts';
	import EmptyState from '../EmptyState.svelte';
	import ProofAsk from '../ProofAsk.svelte';

	const ROLES: Role[] = ['owner', 'member'];
	let saved = $state<Security | null>(null);
	let chosen = $state<Role[]>([]);
	let strict = $state(false);
	let signup = $state(false);
	let error = $state<string | null>(null);
	let top = $state('');
	let busy = $state(false);
	let proof: ReturnType<typeof ProofAsk>;

	function show(s: Security) {
		saved = s;
		chosen = [...s.totp_required_roles];
		strict = s.require_confinement;
		signup = s.signup_open;
	}
	async function load() {
		error = null;
		try {
			show(await api.getSecurity());
		} catch (e) {
			error = errorMessage(e);
		}
	}
	$effect(() => {
		load();
	});

	const dirty = $derived(!!saved && (strict !== saved.require_confinement || signup !== saved.signup_open || ROLES.some((r) => saved!.totp_required_roles.includes(r) !== chosen.includes(r))));
	const confined = $derived(saved?.confinement.level === 'full' || saved?.confinement.level === 'partial');
	const mine = $derived(session.user);
	// Quien lo cambia debe tener ya la verificación si incluye su propio rol (el servidor responde 409).
	const selfBlock = $derived(!!mine && chosen.includes(mine.role) && !mine.totp.enabled);
	function toggle(r: Role) {
		chosen = chosen.includes(r) ? chosen.filter((x) => x !== r) : [...chosen, r];
	}
	/** Manda los ajustes; con la prueba de identidad (contraseña y código de quien actúa) si el servidor la pidió. */
	async function put(admin?: AdminProof) {
		const roles = ROLES.filter((r) => chosen.includes(r));
		show(await api.putSecurity({ totp_required_roles: roles, require_confinement: strict, signup_open: signup }, admin));
		toast(t('settings.saved'));
	}
	async function save(e: Event) {
		e.preventDefault();
		if (busy || !dirty || selfBlock) return;
		busy = true;
		top = '';
		try {
			await put();
		} catch (er) {
			// Quitar una protección pide la contraseña de quien actúa: se pregunta y se repite con ella.
			if (isProofNeeded(er)) await proof.ask({ title: t('admin.secProofTitle'), lead: t('admin.secProofLead'), label: t('common.save'), danger: true, run: put });
			else top = errorMessage(er);
		} finally {
			busy = false;
		}
	}
</script>

{#if error}
	<EmptyState tone="error" title={t('admin.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !saved}
	<div class="skeleton" style="height:180px" aria-busy="true"></div>
{:else}
	<Panel id="h-sec" title={t('admin.secTitle')} icon={ShieldCheck} hue="leaf">
	<form class="form" onsubmit={save}>
		<fieldset aria-labelledby="h-sec">
			<p class="muted lead">{t('admin.secLead')}</p>
			{#each ROLES as r (r)}
				<label class="check"><input type="checkbox" checked={chosen.includes(r)} onchange={() => toggle(r)} />{t(ROLE_KEY[r])}</label>
			{/each}
		</fieldset>
		{#if selfBlock}<p class="note warn" role="note">{t('admin.secSelf')} <a href="/cuenta">{t('admin.secSelfLink')}</a></p>{/if}
		<fieldset>
			<legend>{t('admin.signupTitle')}</legend>
			<p class="muted lead">{t('admin.signupLead')}</p>
			<label class="check"><input type="checkbox" bind:checked={signup} />{t('admin.signupOpen')}</label>
			{#if signup}<p class="note warn" role="note">{t('admin.signupWarn')}</p>{/if}
		</fieldset>
		<!-- Lo técnico, aparte. El aviso de que no hay confinamiento sí se ve sin abrirlo. -->
		{#if saved.confinement.level !== 'full'}<p class="note warn" role="note">{t(`admin.conf.${saved.confinement.level}`)}</p>{/if}
		<details>
			<summary>{t('sec.advanced')}</summary>
		<fieldset>
			<legend>{t('admin.confTitle')}</legend>
			<p class="muted lead">{t('admin.confLead')}</p>
			<p class="note" class:warn={saved.confinement.level !== 'full'} role="note">{t(`admin.conf.${saved.confinement.level}`)} {saved.confinement.detail}</p>
			<!-- Sin confinamiento no se puede exigir: ningún juego encendería. Quitarlo, siempre. -->
			<label class="check"><input type="checkbox" bind:checked={strict} disabled={!confined && !saved.require_confinement} />{t('admin.confRequire')}</label>
		</fieldset>
		</details>
		{#if top}<p class="err" role="alert">{top}</p>{/if}
		<div class="end">
			<span class="hint">{dirty ? t('settings.unsaved') : ''}</span>
			<button class="btn primary" disabled={!dirty || busy || selfBlock}>{busy ? t('common.saving') : t('common.save')}</button>
		</div>
	</form>
	</Panel>
{/if}
<ProofAsk bind:this={proof} />

<style>
	.form {
		display: grid;
		gap: 12px;
	}
	fieldset {
		border: 0;
		padding: 0;
		display: grid;
		gap: 4px;
		margin: 0;
		min-width: 0;
	}
	legend {
		padding: 0;
		font-weight: 700;
	}
	summary {
		cursor: pointer;
		min-height: var(--ctl-h);
		display: flex;
		align-items: center;
		gap: 8px;
		font-weight: 700;
	}
	summary::before {
		content: '+';
	}
	details[open] summary::before {
		content: '−';
	}
	.lead {
		font-size: 14px;
		margin-bottom: 6px;
	}
	.end {
		display: flex;
		justify-content: flex-end;
		align-items: center;
		gap: 12px;
	}
</style>
