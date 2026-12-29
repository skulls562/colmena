<script lang="ts" module>
	export interface FormField {
		key: string;
		label: string;
		type?: 'text' | 'password' | 'number' | 'textarea' | 'checkbox' | 'select';
		value?: string | number | boolean;
		hint?: string;
		placeholder?: string;
		options?: { value: string; label: string }[];
		mono?: boolean;
		autocomplete?: string;
		inputmode?: 'numeric' | 'text' | 'url';
		disabled?: boolean;
		/** Por qué está apagado, visible junto al campo. */
		reason?: string;
		optional?: boolean;
	}
	export type FormValues = Record<string, string | number | boolean>;
</script>

<script lang="ts">
	import type { Snippet } from 'svelte';
	import { ApiError } from '#lib/api.ts';
	import { t } from '#lib/i18n/index.ts';
	import { errorMessage } from '#lib/stores.svelte.ts';
	import Dialog from './Dialog.svelte';

	let {
		open = $bindable(false),
		title,
		lead = '',
		fields,
		submitLabel,
		busyLabel = '',
		danger = false,
		validate,
		onsubmit,
		children
	}: {
		open: boolean;
		title: string;
		lead?: string;
		fields: FormField[];
		submitLabel: string;
		busyLabel?: string;
		danger?: boolean;
		validate?: (v: FormValues) => Record<string, string | undefined>;
		onsubmit: (v: FormValues) => Promise<void>;
		/** Recibe lo que hay escrito en los campos. */
		children?: Snippet<[FormValues]>;
	} = $props();

	let values = $state<FormValues>({});
	let errors = $state<Record<string, string>>({});
	let top = $state('');
	let busy = $state(false);
	const uid = Math.random().toString(36).slice(2, 7);

	$effect(() => {
		if (open) {
			values = Object.fromEntries(fields.map((f) => [f.key, f.value ?? (f.type === 'checkbox' ? false : '')]));
			errors = {};
			top = '';
		} else {
			// Lo escrito (contraseñas incluidas) no se queda en memoria con el diálogo cerrado.
			values = {};
		}
	});

	async function go(e: Event) {
		e.preventDefault();
		if (busy) return;
		const local = Object.fromEntries(Object.entries(validate?.(values) ?? {}).filter(([, m]) => m)) as Record<string, string>;
		errors = local;
		top = '';
		if (Object.keys(local).length) {
			document.getElementById(`${uid}-${Object.keys(local)[0]}`)?.focus();
			return;
		}
		busy = true;
		try {
			await onsubmit(values);
			open = false;
		} catch (err) {
			if (err instanceof ApiError && err.field && fields.some((f) => f.key === err.field)) {
				errors = { [err.field]: err.message };
				document.getElementById(`${uid}-${err.field}`)?.focus();
			} else top = errorMessage(err);
		} finally {
			busy = false;
		}
	}
</script>

<Dialog bind:open label={title}>
	<form class="box" onsubmit={go} novalidate>
		<h2>{title}</h2>
		{#if lead}<p class="muted lead">{lead}</p>{/if}
		{#each fields as f (f.key)}
			{@const id = `${uid}-${f.key}`}
			{#if f.type === 'checkbox'}
				<div class="field">
					<label class="check" for={id}>
						<input {id} type="checkbox" checked={!!values[f.key]} disabled={f.disabled} onchange={(e) => (values[f.key] = e.currentTarget.checked)} aria-describedby="{id}-h" />
						{f.label}
					</label>
					<p class="hint" id="{id}-h">{f.reason || f.hint || ''}</p>
				</div>
			{:else}
				<div class="field">
					<label for={id}>{f.label}{#if f.optional}<span class="dim">&nbsp;·&nbsp;{t('common.optional')}</span>{/if}</label>
					{#if f.type === 'textarea'}
						<textarea {id} class="input" class:mono={f.mono} rows="4" placeholder={f.placeholder} disabled={f.disabled} bind:value={values[f.key] as string} aria-invalid={errors[f.key] ? 'true' : undefined} aria-describedby="{id}-h"></textarea>
					{:else if f.type === 'select'}
						<select {id} class="input" disabled={f.disabled} bind:value={values[f.key] as string} aria-describedby="{id}-h">
							{#each f.options ?? [] as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
						</select>
					{:else}
						<input
							{id}
							class="input"
							class:mono={f.mono}
							type={f.type === 'number' ? 'number' : f.type === 'password' ? 'password' : 'text'}
							inputmode={f.inputmode}
							placeholder={f.placeholder}
							disabled={f.disabled}
							autocomplete={(f.autocomplete ?? 'off') as 'off'}
							autocapitalize="off"
							spellcheck="false"
							bind:value={values[f.key] as string}
							aria-invalid={errors[f.key] ? 'true' : undefined}
							aria-describedby="{id}-h"
						/>
					{/if}
					<p class={errors[f.key] ? 'err' : 'hint'} id="{id}-h" aria-live="polite">{errors[f.key] || f.reason || f.hint || ''}</p>
				</div>
			{/if}
		{/each}
		{@render children?.(values)}
		{#if top}<p class="err" role="alert">{top}</p>{/if}
		<div class="row">
			<button type="button" class="btn" onclick={() => (open = false)}>{t('common.cancel')}</button>
			<button type="submit" class="btn" class:primary={!danger} class:danger={danger} class:solid={danger} disabled={busy}>{busy && busyLabel ? busyLabel : submitLabel}</button>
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
	.hint:empty {
		display: none;
	}
</style>
