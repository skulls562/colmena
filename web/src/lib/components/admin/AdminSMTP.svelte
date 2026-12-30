<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import ProofAsk from '#lib/components/ProofAsk.svelte';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { SmtpSettings } from '#lib/types.ts';

	/** El servidor de correo de esta Colmena. La contraseña se escribe y no vuelve. */
	let info = $state<SmtpSettings | null>(null);
	let host = $state('');
	let port = $state(587);
	let security = $state<'starttls' | 'tls'>('starttls');
	let username = $state('');
	let password = $state('');
	let from = $state('');
	let error = $state('');
	let proof = $state<ProofAsk>();

	function show(next: SmtpSettings) {
		info = next;
		host = next.host;
		port = next.port || 587;
		security = next.security || 'starttls';
		username = next.username;
		from = next.from;
		password = '';
	}
	onMount(async () => {
		try {
			show(await api.getSmtp());
		} catch (e) {
			error = errorMessage(e);
		}
	});

	function save(e: Event) {
		e.preventDefault();
		error = '';
		const body = { host: host.trim(), port: Number(port), security, username: username.trim(), password, from: from.trim() };
		if (!body.host || !body.from) return void (error = t('signin.smtp.fill'));
		proof?.ask({
			title: t('signin.smtp.proofTitle'),
			lead: t('signin.smtp.proofLead'),
			run: async (p) => {
				show(await api.putSmtp(body, p));
				toast(t('settings.saved'));
			}
		});
	}
	function remove() {
		proof?.ask({
			title: t('signin.smtp.proofTitle'),
			lead: t('signin.smtp.proofLead'),
			danger: true,
			run: async (p) => {
				show(await api.deleteSmtp(p));
				toast(t('settings.saved'));
			}
		});
	}
</script>

<details>
	<summary>{t('signin.smtp.title')}</summary>
	<form onsubmit={save} novalidate>
		<p class="muted">{t('signin.smtp.lead')}</p>
		{#if info}<p>{t(info.configured ? 'signin.smtp.on' : 'signin.smtp.off')}</p>{/if}
		<div class="field">
			<label for="sm-host">{t('signin.smtp.host')}</label>
			<input id="sm-host" class="input mono" autocomplete="off" spellcheck="false" autocapitalize="off" placeholder="smtp.gmail.com" bind:value={host} />
		</div>
		<div class="row">
			<div class="field">
				<label for="sm-port">{t('signin.smtp.port')}</label>
				<input id="sm-port" class="input mono" type="number" min="1" max="65535" bind:value={port} />
			</div>
			<div class="field">
				<label for="sm-sec">{t('signin.smtp.security')}</label>
				<select id="sm-sec" class="input" bind:value={security} onchange={() => (port = security === 'tls' ? 465 : 587)}>
					<option value="starttls">STARTTLS</option>
					<option value="tls">TLS</option>
				</select>
			</div>
		</div>
		<div class="field">
			<label for="sm-from">{t('signin.smtp.from')}</label>
			<input id="sm-from" class="input" type="email" autocomplete="off" bind:value={from} />
		</div>
		<div class="field">
			<label for="sm-user">{t('signin.smtp.username')}</label>
			<input id="sm-user" class="input" autocomplete="off" autocapitalize="off" spellcheck="false" bind:value={username} />
		</div>
		<div class="field">
			<label for="sm-pw">{t('signin.smtp.password')}</label>
			<input id="sm-pw" class="input" type="password" autocomplete="new-password" bind:value={password} aria-describedby="sm-pw-h" />
			{#if info?.password_set}<p class="hint" id="sm-pw-h">{t('signin.smtp.keep')}</p>{/if}
		</div>
		{#if error}<p class="err" role="alert">{error}</p>{/if}
		<div class="acts">
			{#if info?.configured}<button type="button" class="btn danger" onclick={remove}>{t('signin.smtp.remove')}</button>{/if}
			<button class="btn primary">{t('signin.smtp.save')}</button>
		</div>
	</form>
</details>
<ProofAsk bind:this={proof} />

<style>
	details {
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		padding: 12px 18px;
		margin: 0 0 16px;
		max-width: 520px;
	}
	summary {
		cursor: pointer;
		min-height: 32px;
		font-weight: 500;
	}
	form {
		display: grid;
		gap: 12px;
		margin-top: 8px;
		font-size: 14px;
	}
	.row {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 12px;
	}
	.row .input {
		width: 100%;
		min-width: 0;
	}
	.acts {
		display: flex;
		gap: 8px;
		flex-wrap: wrap;
		justify-content: flex-end;
	}
</style>
