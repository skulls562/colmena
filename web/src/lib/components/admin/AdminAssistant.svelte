<script lang="ts">
	import { api } from '#lib/api.ts';
	import { t, tAssistantMissing, type MessageKey } from '#lib/i18n/index.ts';
	import {
		budgetShare,
		formatTokens,
		formFromSettings,
		keyWillBeLost,
		needsAllowLan,
		providerHasFixedUrl,
		providerNeedsKey,
		PROVIDERS,
		reachOf,
		DEFAULT_URLS,
		settingsBody,
		settingsDirty,
		totalTokens,
		validateSettings,
		type SettingsForm
	} from '#lib/minecraft/assistant.ts';
	import { isSoon } from '#lib/minecraft/soon.ts';
	import type { AssistantSettings } from '#lib/minecraft/types.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import EmptyState from '../EmptyState.svelte';

	/**
	 * Ajustes del asistente de IA (solo administrador). La clave nunca se muestra de vuelta: solo «guardada». El texto de privacidad cambia
	 * según adónde van los datos: con Ollama en este equipo no sale nada; con un servicio de internet se envían datos del servidor ya redactados.
	 */
	let saved = $state<AssistantSettings | null>(null);
	let f = $state<SettingsForm | null>(null);
	let error = $state<string | null>(null);
	let soon = $state(false);
	let top = $state('');
	let busy = $state(false);
	let showErrors = $state(false);
	let testing = $state(false);
	let models = $state<string[] | null>(null);
	let testError = $state('');

	function apply(s: AssistantSettings) {
		saved = s;
		f = formFromSettings(s);
	}
	async function load() {
		error = null;
		try {
			apply(await api.mcAssistantSettings());
		} catch (e) {
			if (isSoon(e)) soon = true;
			else error = errorMessage(e);
		}
	}
	$effect(() => {
		void load();
	});

	const errors = $derived(f && saved ? validateSettings(f, saved.key_set) : {});
	const dirty = $derived(!!f && !!saved && settingsDirty(saved, f));
	const reach = $derived(f ? reachOf(f.provider, f.url) : 'local');
	const lanNeeded = $derived(!!f && needsAllowLan(f.provider, f.url));
	const lost = $derived(!!f && !!saved && keyWillBeLost(saved, f));
	const share = $derived(saved ? budgetShare(saved.used_today, saved.daily_tokens) : null);
	const err = (k: keyof typeof errors) => (showErrors && errors[k] ? t(`mc.as.set.err.${errors[k]}` as MessageKey) : '');

	function pickProvider(p: SettingsForm['provider']) {
		if (!f) return;
		const wasDefault = !f.url || f.url === DEFAULT_URLS[f.provider];
		f.provider = p;
		if (wasDefault) f.url = '';
		models = null;
	}
	async function save(e: Event) {
		e.preventDefault();
		if (!f || busy) return;
		showErrors = true;
		if (Object.keys(errors).length) return;
		busy = true;
		top = '';
		try {
			apply(await api.mcAssistantSave(settingsBody(f)));
			showErrors = false;
			models = null;
			testError = '';
			toast(t('settings.saved'));
		} catch (er) {
			top = errorMessage(er);
		} finally {
			busy = false;
		}
	}
	async function test() {
		testing = true;
		testError = '';
		models = null;
		try {
			models = (await api.mcAssistantTest()).models;
		} catch (er) {
			testError = errorMessage(er);
		} finally {
			testing = false;
		}
	}
	const usedLine = $derived(
		saved ? `${t('mc.as.set.usedToday', { n: formatTokens(totalTokens(saved.used_today)) })} ${saved.daily_tokens > 0 ? t('mc.as.set.ofDaily', { n: formatTokens(saved.daily_tokens) }) : t('mc.as.set.noCap')}` : ''
	);
	const modelFound = $derived(!!models && !!f && models.includes(f.model.trim()));
</script>

{#if soon}
	<EmptyState title={t('mc.as.soonTitle')} body={t('mc.as.soonBody')} />
{:else if error}
	<EmptyState tone="error" title={t('admin.errorTitle')} body={error}><button class="btn" onclick={load}>{t('common.retry')}</button></EmptyState>
{:else if !f || !saved}
	<div class="skeleton" style="height:260px" aria-busy="true"></div>
{:else}
	<form class="form" onsubmit={save} novalidate>
		<p class="muted lead">{t('mc.as.set.lead')}</p>

		<div class="status" data-ok={saved.ready || undefined} role="status">
			<strong>{saved.ready ? t('mc.as.set.ready') : saved.enabled ? t('mc.as.set.notReady') : t('mc.as.set.off')}</strong>
			{#if !saved.ready && saved.missing}<span class="dim">{tAssistantMissing(saved.missing_code, saved.missing)}</span>{/if}
		</div>

		<label class="check big"><input type="checkbox" bind:checked={f.enabled} />{t('mc.as.set.enable')}</label>

		<fieldset>
			<legend>{t('mc.as.set.provider')}</legend>
			<div class="provs" role="radiogroup" aria-label={t('mc.as.set.provider')}>
				{#each PROVIDERS as p (p)}
					<label class="prov" class:on={f.provider === p}>
						<input type="radio" name="provider" value={p} checked={f.provider === p} onchange={() => pickProvider(p)} />
						<span class="pn">{t(`mc.as.set.p.${p}` as MessageKey)}</span>
						<span class="pd">{t(`mc.as.set.p.${p}.d` as MessageKey)}</span>
					</label>
				{/each}
			</div>
		</fieldset>

		<div class="grid">
			{#if !providerHasFixedUrl(f.provider)}
				<div class="field">
					<label for="as-url">{t('mc.as.set.url')}</label>
					<input id="as-url" class="input mono" bind:value={f.url} placeholder={DEFAULT_URLS[f.provider]} autocomplete="off" spellcheck="false" aria-invalid={err('url') ? 'true' : undefined} aria-describedby="as-url-h" />
					<p id="as-url-h" class={err('url') ? 'err' : 'hint'}>{err('url') || t('mc.as.set.urlHelp')}</p>
				</div>
			{/if}
			<div class="field">
				<label for="as-model">{t('mc.as.set.model')}</label>
				<input id="as-model" class="input mono" bind:value={f.model} list="as-models" placeholder="llama3.1:8b" autocomplete="off" spellcheck="false" aria-invalid={err('model') ? 'true' : undefined} aria-describedby="as-model-h" />
				<datalist id="as-models">{#each models ?? [] as m (m)}<option value={m}></option>{/each}</datalist>
				<p id="as-model-h" class={err('model') ? 'err' : 'hint'}>{err('model') || t('mc.as.set.modelHelp')}</p>
			</div>
			<div class="field">
				<label for="as-key">{t('mc.as.set.key')}{#if !providerNeedsKey(f.provider)}<span class="dim">{' · '}{t('mc.as.set.optional')}</span>{/if}</label>
				<input id="as-key" class="input mono" type="password" bind:value={f.key} autocomplete="new-password" spellcheck="false" placeholder={saved.key_set && !f.clearKey ? t('mc.as.set.keyKept') : ''} aria-invalid={err('key') ? 'true' : undefined} aria-describedby="as-key-h" disabled={f.clearKey} />
				<p id="as-key-h" class={err('key') ? 'err' : 'hint'}>{err('key') || (saved.key_set ? t('mc.as.set.keyIsSet') : t('mc.as.set.keyHelp'))}</p>
				{#if saved.key_set}<label class="check"><input type="checkbox" bind:checked={f.clearKey} />{t('mc.as.set.keyClear')}</label>{/if}
				{#if lost}<p class="note warn" role="note">{t('mc.as.set.keyLost')}</p>{/if}
			</div>
		</div>

		{#if lanNeeded || f.allow_lan}
			<label class="check"><input type="checkbox" bind:checked={f.allow_lan} />{t('mc.as.set.lan')}</label>
			{#if lanNeeded && !f.allow_lan}<p class="note warn" role="note">{t('mc.as.set.lanNeeded')}</p>{/if}
		{/if}

		<fieldset>
			<legend>{t('mc.as.set.limits')}</legend>
			<div class="grid3">
				<div class="field">
					<label for="as-max">{t('mc.as.set.maxTokens')}</label>
					<input id="as-max" class="input" type="number" inputmode="numeric" min="100" step="100" bind:value={f.max_tokens} aria-invalid={err('max_tokens') ? 'true' : undefined} />
					<p class={err('max_tokens') ? 'err' : 'hint'}>{err('max_tokens') || t('mc.as.set.maxTokensHelp')}</p>
				</div>
				<div class="field">
					<label for="as-to">{t('mc.as.set.timeout')}</label>
					<input id="as-to" class="input" type="number" inputmode="numeric" min="10" step="10" bind:value={f.timeout_s} aria-invalid={err('timeout_s') ? 'true' : undefined} />
					<p class={err('timeout_s') ? 'err' : 'hint'}>{err('timeout_s') || t('mc.as.set.timeoutHelp')}</p>
				</div>
				<div class="field">
					<label for="as-day">{t('mc.as.set.daily')}</label>
					<input id="as-day" class="input" type="number" inputmode="numeric" min="0" step="10000" bind:value={f.daily_tokens} aria-invalid={err('daily_tokens') ? 'true' : undefined} />
					<p class={err('daily_tokens') ? 'err' : 'hint'}>{err('daily_tokens') || t('mc.as.set.dailyHelp')}</p>
				</div>
			</div>
			<div class="usage">
				<span>{usedLine}</span>
				{#if share !== null}<span class="meter" role="progressbar" aria-label={t('mc.as.set.daily')} aria-valuemin="0" aria-valuemax="100" aria-valuenow={Math.round(share * 100)}><i style="width:{Math.round(share * 100)}%" data-hot={share > 0.85 || undefined}></i></span>{/if}
			</div>
		</fieldset>

		<!-- Privacidad: depende de adónde van la pregunta, no del nombre del proveedor. -->
		<div class="privacy" data-reach={reach} role="note">
			<strong>{t('mc.as.set.privacy')}</strong>
			<p>{reach === 'local' ? t('mc.as.privLocalLong') : reach === 'lan' ? t('mc.as.privLanLong') : t('mc.as.privNetLong')}</p>
			<p class="dim">{t('mc.as.privAlways')}</p>
		</div>

		{#if top}<p class="err" role="alert">{top}</p>{/if}
		<div class="end">
			<div class="test">
				<button class="btn" type="button" onclick={test} disabled={testing || dirty || !saved.ready}>{testing ? t('mc.as.set.testing') : t('mc.as.set.test')}</button>
				{#if dirty}<span class="hint">{t('mc.as.set.testSaveFirst')}</span>{/if}
			</div>
			<span class="hint">{dirty ? t('settings.unsaved') : ''}</span>
			<button class="btn primary" disabled={!dirty || busy}>{busy ? t('common.saving') : t('common.save')}</button>
		</div>
		{#if models}
			<p class={modelFound ? 'note' : 'note warn'} role="status">
				{t('mc.as.set.testOk', { n: models.length })}
				{#if f.model.trim() && !modelFound}{t('mc.as.set.modelMissing', { m: f.model.trim() })}{/if}
			</p>
			{#if models.length}
				<div class="chips" role="group" aria-label={t('mc.as.set.models')}>
					{#each models as m (m)}<button type="button" class="chip" aria-pressed={f.model.trim() === m} onclick={() => f && (f.model = m)}>{m}</button>{/each}
				</div>
			{/if}
		{/if}
		{#if testError}<p class="err" role="alert">{testError}</p>{/if}
	</form>
{/if}

<style>
	.form {
		display: grid;
		gap: 16px;
		max-width: 720px;
	}
	.lead {
		font-size: 14px;
		margin: 0;
	}
	fieldset {
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		padding: 14px 16px 16px;
		margin: 0;
		display: grid;
		gap: 12px;
		min-width: 0;
	}
	legend {
		padding: 0 6px;
		font-weight: 500;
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
	.check.big {
		font-size: 15px;
		font-weight: 500;
	}
	.provs {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 10px;
	}
	.prov {
		position: relative;
		display: grid;
		gap: 4px;
		align-content: start;
		padding: 12px 14px;
		border: 1px solid var(--rule);
		border-radius: var(--r-tile);
		background: var(--well);
		cursor: pointer;
		min-height: 44px;
		transition: border-color var(--t);
	}
	.prov:hover {
		border-color: var(--edge-hover);
	}
	.prov.on {
		border-color: var(--accent);
		background: color-mix(in srgb, var(--accent) 8%, transparent);
	}
	.prov:focus-within {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	.prov input {
		position: absolute;
		opacity: 0;
		inset: 0;
		cursor: pointer;
	}
	.pn {
		font-weight: 500;
		font-size: 14.5px;
	}
	.pd {
		font-size: 12.5px;
		color: var(--muted);
		line-height: 1.45;
	}
	.grid {
		display: grid;
		gap: 14px;
	}
	.grid3 {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 14px;
	}
	.usage {
		display: flex;
		align-items: center;
		gap: 12px;
		flex-wrap: wrap;
		font-size: 13px;
		color: var(--muted);
	}
	.meter {
		flex: 1 1 160px;
		height: 6px;
		border-radius: 3px;
		background: var(--control);
		overflow: hidden;
	}
	.meter i {
		display: block;
		height: 100%;
		background: var(--accent);
	}
	.meter i[data-hot] {
		background: var(--warn-text);
	}
	.privacy {
		display: grid;
		gap: 4px;
		padding: 12px 14px 12px 16px;
		border-left: 2px solid var(--ok);
		background: var(--well);
		font-size: 13.5px;
	}
	.privacy[data-reach='internet'] {
		border-left-color: var(--warn-text);
	}
	.privacy p {
		margin: 0;
		color: var(--muted);
	}
	.end {
		display: flex;
		justify-content: flex-end;
		align-items: center;
		gap: 12px;
		flex-wrap: wrap;
	}
	.test {
		display: flex;
		align-items: center;
		gap: 10px;
		margin-right: auto;
		flex-wrap: wrap;
	}
	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}
	@media (max-width: 640px) {
		.provs,
		.grid3 {
			grid-template-columns: 1fr;
		}
	}
</style>
