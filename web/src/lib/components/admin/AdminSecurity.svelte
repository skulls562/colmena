<script lang="ts">
	import { api } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { ROLE_KEY } from '#lib/perms.ts';
	import { errorMessage, session, toast } from '#lib/stores.svelte.ts';
	import type { Role } from '#lib/types.ts';
	import { isProofNeeded } from '#lib/errors.ts';
	import type { AdminProof } from '#lib/types.ts';
	import EmptyState from '../EmptyState.svelte';
	import ProofAsk from '../ProofAsk.svelte';

	const ROLES: Role[] = ['admin', 'operator', 'viewer'];
	let saved = $state<Role[] | null>(null);
	let chosen = $state<Role[]>([]);
	let error = $state<string | null>(null);
	let top = $state('');
	let busy = $state(false);
	let proof: ReturnType<typeof ProofAsk>;

	async function load() {
		error = null;
		try {
			const s = await api.getSecurity();
			saved = s.totp_required_roles;
			chosen = [...s.totp_required_roles];
		} catch (e) {
			error = errorMessage(e);
		}
	}
	$effect(() => {
		load();
	});

	const dirty = $derived(!!saved && ROLES.some((r) => saved!.includes(r) !== chosen.includes(r)));
	const mine = $derived(session.user);
	// Quien lo cambia debe tener ya la verificación si incluye su propio rol (el servidor responde 409).
	const selfBlock = $derived(!!mine && chosen.includes(mine.role) && !mine.totp.enabled);
	function toggle(r: Role) {
		chosen = chosen.includes(r) ? chosen.filter((x) => x !== r) : [...chosen, r];
	}
	/** Manda la lista; con la prueba de identidad (contraseña y código de quien actúa) si el servidor la pidió. */
	async function put(admin?: AdminProof) {
		const roles = ROLES.filter((r) => chosen.includes(r));
		const s = await api.putSecurity({ totp_required_roles: roles }, admin);
		saved = s.totp_required_roles;
		chosen = [...s.totp_required_roles];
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
			// Quitar roles pide la contraseña de quien actúa: se pregunta y se repite con ella.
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
	<form class="form" onsubmit={save}>
		<fieldset>
			<legend>{t('admin.secTitle')}</legend>
			<p class="muted lead">{t('admin.secLead')}</p>
			{#each ROLES as r (r)}
				<label class="check"><input type="checkbox" checked={chosen.includes(r)} onchange={() => toggle(r)} />{t(ROLE_KEY[r])}</label>
			{/each}
		</fieldset>
		{#if selfBlock}<p class="note warn" role="note">{t('admin.secSelf')} <a href="/cuenta">{t('admin.secSelfLink')}</a></p>{/if}
		{#if top}<p class="err" role="alert">{top}</p>{/if}
		<div class="end">
			<span class="hint">{dirty ? t('settings.unsaved') : ''}</span>
			<button class="btn primary" disabled={!dirty || busy || selfBlock}>{busy ? t('common.saving') : t('common.save')}</button>
		</div>
	</form>
{/if}
<ProofAsk bind:this={proof} />

<style>
	.form {
		display: grid;
		gap: 14px;
		max-width: 520px;
	}
	fieldset {
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		padding: 16px 18px;
		display: grid;
		gap: 4px;
		margin: 0;
	}
	legend {
		padding: 0 6px;
		font-weight: 500;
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
