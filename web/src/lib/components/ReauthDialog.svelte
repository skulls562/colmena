<script lang="ts">
	import { tick } from 'svelte';
	import { t } from '#lib/i18n/index.ts';
	import { ApiError } from '#lib/api.ts';
	import { buildProof, classifyFailure, formatWait, proofProblems, type ProofField } from '#lib/reauth.ts';
	import { errorMessage } from '#lib/stores.svelte.ts';
	import type { AdminProof } from '#lib/types.ts';
	import Dialog from './Dialog.svelte';

	/**
	 * «Confirma con tu contraseña»: la prueba de identidad de quien actúa (docs/API.md). La contraseña y el código viven solo
	 * en este componente mientras el diálogo está abierto: se vacían al cerrar y nunca van a la consola, al almacenamiento ni a una URL.
	 */
	let {
		open = $bindable(false),
		title = t('reauth.title'),
		lead = t('reauth.lead'),
		submitLabel = t('reauth.confirm'),
		danger = false,
		needsCode,
		run,
		oncancel
	}: {
		open: boolean;
		title?: string;
		lead?: string;
		submitLabel?: string;
		danger?: boolean;
		/** La cuenta de quien actúa tiene verificación en dos pasos (`totp.enabled` de `GET /api/me`). */
		needsCode: boolean;
		/** La acción que se confirma; recibe la prueba para meterla en su cuerpo. */
		run: (proof: AdminProof) => Promise<void>;
		/** Se llama si se cierra sin haber hecho la acción (para deshacer lo que la mostró, p. ej. un selector). */
		oncancel?: () => void;
	} = $props();

	let password = $state('');
	let code = $state('');
	let errors = $state<Partial<Record<ProofField, string>>>({});
	let top = $state('');
	let busy = $state(false);
	// El servidor puede pedir el código aunque la interfaz no lo esperase (se activó la verificación hace un momento).
	let forceCode = $state(false);
	const withCode = $derived(needsCode || forceCode);
	let wait = $state(0);
	let ready = $state('');
	let done = false;
	let timer: ReturnType<typeof setInterval> | undefined;
	const uid = Math.random().toString(36).slice(2, 7);
	const idOf = (f: ProofField) => `${uid}-${f}`;

	function stopTimer() {
		clearInterval(timer);
		timer = undefined;
	}
	function reset() {
		password = '';
		code = '';
		errors = {};
		top = '';
		busy = false;
		forceCode = false;
		wait = 0;
		ready = '';
		stopTimer();
	}
	function focus(f: ProofField) {
		tick().then(() => document.getElementById(idOf(f))?.focus());
	}

	let wasOpen = false;
	$effect(() => {
		if (open) {
			wasOpen = true;
			done = false;
			reset();
			focus('admin_password');
		} else if (wasOpen) {
			wasOpen = false;
			reset();
			if (!done) oncancel?.();
		}
	});

	function startWait(seconds: number) {
		stopTimer();
		wait = seconds;
		top = t('reauth.throttled', { n: formatWait(seconds) });
		timer = setInterval(() => {
			wait -= 1;
			if (wait > 0) return;
			wait = 0;
			stopTimer();
			top = '';
			ready = t('reauth.waitDone');
			focus('admin_password');
		}, 1000);
	}

	const messages = { password: 'reauth.passwordEmpty', code: 'reauth.codeEmpty', codeFormat: 'acct.codeInvalid' } as const;

	async function go(e: Event) {
		e.preventDefault();
		if (busy || wait > 0) return;
		const problems = proofProblems(password, code, withCode);
		errors = Object.fromEntries(Object.entries(problems).map(([f, p]) => [f, t(messages[p!])]));
		top = '';
		ready = '';
		const first = (['admin_password', 'admin_code'] as const).find((f) => problems[f]);
		if (first) return focus(first);
		busy = true;
		try {
			await run(buildProof(password, code, withCode));
			done = true;
			open = false;
		} catch (err) {
			fail(err);
		} finally {
			busy = false;
		}
	}

	function fail(err: unknown) {
		const known = classifyFailure(err);
		if (known?.wait) {
			password = '';
			code = '';
			return startWait(known.wait);
		}
		if (known?.field) {
			errors = { [known.field]: known.message };
			if (known.field === 'admin_code') forceCode = true;
			if (known.field === 'admin_password') password = '';
			else code = '';
			return focus(known.field);
		}
		// No es de la prueba (nombre repetido, último administrador, red...): se dice tal cual. Un código de la
		// aplicación aceptado ya se gastó aunque la acción falle después, así que se pide uno nuevo.
		top = errorMessage(err) + (withCode && err instanceof ApiError && err.status !== 0 ? ` ${t('reauth.codeSpent')}` : '');
		password = '';
		code = '';
		focus('admin_password');
	}
</script>

<Dialog bind:open label={title} locked={busy}>
	<form class="box" onsubmit={go} novalidate>
		<h2>{title}</h2>
		<p class="muted lead">{lead}</p>
		<div class="field">
			<label for={idOf('admin_password')}>{t('reauth.password')}</label>
			<input
				id={idOf('admin_password')}
				class="input"
				type="password"
				autocomplete="current-password"
				bind:value={password}
				aria-invalid={errors.admin_password ? 'true' : undefined}
				aria-describedby="{idOf('admin_password')}-e"
				aria-required="true"
			/>
			<p class="err" id="{idOf('admin_password')}-e" role={errors.admin_password ? 'alert' : undefined}>{errors.admin_password ?? ''}</p>
		</div>
		{#if withCode}
			<div class="field">
				<label for={idOf('admin_code')}>{t('reauth.code')}</label>
				<input
					id={idOf('admin_code')}
					class="input mono"
					inputmode="text"
					autocomplete="one-time-code"
					autocapitalize="off"
					spellcheck="false"
					bind:value={code}
					aria-invalid={errors.admin_code ? 'true' : undefined}
					aria-describedby="{idOf('admin_code')}-h {idOf('admin_code')}-e"
					aria-required="true"
				/>
				<p class="hint" id="{idOf('admin_code')}-h">{t('reauth.codeHelp')}</p>
				<p class="err" id="{idOf('admin_code')}-e" role={errors.admin_code ? 'alert' : undefined}>{errors.admin_code ?? ''}</p>
			</div>
		{/if}
		{#if top}<p class="err" role="alert">{top}</p>{/if}
		<p class="sr-only" role="status">{ready}</p>
		<div class="row">
			<button type="button" class="btn" disabled={busy} onclick={() => (open = false)}>{t('common.cancel')}</button>
			<button type="submit" class="btn" class:primary={!danger} class:danger class:solid={danger} disabled={busy || wait > 0}>
				{busy ? t('reauth.busy') : wait > 0 ? `${submitLabel} (${formatWait(wait)})` : submitLabel}
			</button>
		</div>
	</form>
</Dialog>

<style>
	.box {
		display: grid;
		gap: 14px;
		padding: 22px;
	}
	.lead {
		margin-top: -6px;
		font-size: 14px;
	}
	.row {
		display: flex;
		justify-content: flex-end;
		gap: 8px;
		margin-top: 4px;
	}
	.err:empty {
		display: none;
	}
</style>
