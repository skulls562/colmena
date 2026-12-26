<script lang="ts">
	import { api } from '#lib/api.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { checkCurseKey, CURSEFORGE_CONSOLE } from '#lib/minecraft/curseforge.ts';
	import { isSoon } from '#lib/minecraft/soon.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import ConfirmDialog from '../ConfirmDialog.svelte';
	import EmptyState from '../EmptyState.svelte';

	/**
	 * Clave personal de CurseForge (solo administrador). La clave se escribe y se envía; no se muestra de vuelta, no se guarda en el
	 * navegador (ni localStorage ni sessionStorage) y no se registra en ningún log: tras guardar, el campo se vacía.
	 */
	let keySet = $state<boolean | null>(null);
	let error = $state<string | null>(null);
	let soon = $state(false);
	let value = $state('');
	let busy = $state(false);
	let showErrors = $state(false);
	let top = $state('');
	let unverified = $state(false);
	let delOpen = $state(false);

	async function load() {
		error = null;
		try {
			keySet = (await api.mcCurseforge()).key_set;
		} catch (e) {
			if (isSoon(e)) soon = true;
			else error = errorMessage(e);
		}
	}
	$effect(() => {
		void load();
	});

	const problem = $derived(checkCurseKey(value).problem);
	const message = $derived(showErrors && problem ? t(`admin.cf.err.${problem}` as MessageKey) : '');

	async function save(e: Event) {
		e.preventDefault();
		if (busy) return;
		showErrors = true;
		const c = checkCurseKey(value);
		if (c.problem) return;
		busy = true;
		top = '';
		unverified = false;
		try {
			const r = await api.mcCurseforgeSave(c.key);
			keySet = r.key_set;
			unverified = r.verified === false;
			value = '';
			showErrors = false;
			toast(t('admin.cf.saved'));
		} catch (er) {
			top = errorMessage(er);
		} finally {
			busy = false;
		}
	}
	async function remove() {
		top = '';
		unverified = false;
		try {
			keySet = (await api.mcCurseforgeSave('')).key_set;
			toast(t('admin.cf.removed'));
		} catch (er) {
			toast(errorMessage(er), 'error');
		}
	}
</script>

{#if soon}
	<EmptyState title={t('mc.adm.soonTitle')} body={t('mc.adm.soonBody')} />
{:else if error}
	<EmptyState tone="error" title={t('admin.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if keySet === null}
	<div class="skeleton" style="height:200px" aria-busy="true"></div>
{:else}
	<form class="form" onsubmit={save} novalidate>
		<h2>{t('admin.cf.title')}</h2>
		<p class="muted lead">{t('admin.cf.lead')}</p>

		<div class="status" data-ok={keySet || undefined} role="status">
			<strong>{keySet ? t('admin.cf.set') : t('admin.cf.unset')}</strong>
			{#if keySet}<span class="dim">{t('admin.cf.setHelp')}</span>{/if}
		</div>
		{#if unverified}<p class="note" role="status">{t('admin.cf.unverified')}</p>{/if}

		<div class="field">
			<label for="cf-key">{keySet ? t('admin.cf.replace') : t('admin.cf.label')}</label>
			<input id="cf-key" class="input mono" type="password" bind:value autocomplete="off" autocapitalize="off" spellcheck="false" data-lpignore="true" data-1p-ignore placeholder={keySet ? t('admin.cf.keptPlaceholder') : ''} aria-invalid={message ? 'true' : undefined} aria-describedby="cf-key-h" />
			<p id="cf-key-h" class={message ? 'err' : 'hint'}>{message || t('admin.cf.keyHelp')}</p>
		</div>
		{#if top}<p class="err" role="alert">{top}</p>{/if}
		<div class="actions">
			<button class="btn primary" type="submit" disabled={busy}>{busy ? t('admin.cf.saving') : t('admin.cf.save')}</button>
			{#if keySet}<button class="btn" type="button" disabled={busy} onclick={() => (delOpen = true)}>{t('admin.cf.remove')}</button>{/if}
		</div>

		<section class="how" aria-labelledby="cf-how">
			<h3 id="cf-how">{t('admin.cf.howTitle')}</h3>
			<ol>
				<li>{t('admin.cf.how1')} <a href={CURSEFORGE_CONSOLE} target="_blank" rel="noopener noreferrer">{t('admin.cf.console')}<span class="sr-only"> {t('admin.cf.newTab')}</span></a></li>
				<li>{t('admin.cf.how2')}</li>
				<li>{t('admin.cf.how3')}</li>
				<li>{t('admin.cf.how4')}</li>
			</ol>
			<ul>
				<li>{t('admin.cf.privacy')}</li>
				<li>{t('admin.cf.limits')}</li>
				<li>{t('admin.cf.manual')}</li>
				<li>{t('admin.cf.terms')}</li>
			</ul>
		</section>
	</form>
{/if}

<ConfirmDialog bind:open={delOpen} title={t('admin.cf.removeTitle')} body={t('admin.cf.removeBody')} confirmLabel={t('admin.cf.remove')} onconfirm={remove} />

<style>
	.form {
		display: grid;
		gap: 16px;
		max-width: 720px;
	}
	h2,
	h3 {
		margin: 0;
	}
	.lead {
		font-size: 14px;
		margin: 0;
	}
	.status {
		display: flex;
		gap: 10px;
		flex-wrap: wrap;
		align-items: baseline;
		padding: 10px 14px;
		border-left: 2px solid var(--warn-text);
		background: var(--well);
		font-size: 14px;
	}
	.status[data-ok] {
		border-left-color: var(--ok);
	}
	.actions {
		display: flex;
		gap: 10px;
		flex-wrap: wrap;
	}
	.how {
		display: grid;
		gap: 8px;
		padding-top: 8px;
		border-top: 1px solid var(--rule);
		font-size: 14px;
		line-height: 1.55;
	}
	.how a {
		text-decoration: underline;
	}
	.how ol {
		list-style: decimal;
	}
	.how ul {
		list-style: disc;
	}
	.how ol,
	.how ul {
		margin: 0;
		padding-left: 22px;
		display: grid;
		gap: 6px;
	}
</style>
