<script lang="ts">
	import { t } from '#lib/i18n/index.ts';
	import { validateVariable } from '#lib/variables.ts';
	import type { TemplateVariable } from '#lib/types.ts';
	import Help from './Help.svelte';
	import McVersionSelect from './mc/McVersionSelect.svelte';

	let {
		variable,
		value = $bindable(),
		show = false,
		secretSet = false,
		disabled = false,
		idPrefix = 'v',
		software,
		compact = false
	}: { variable: TemplateVariable; value: unknown; show?: boolean; secretSet?: boolean; disabled?: boolean; idPrefix?: string;	software?: string; compact?: boolean } = $props();

	const id = $derived(`${idPrefix}-${variable.key}`);
	const err = $derived(show ? validateVariable(variable, value) : null);
	const errText = $derived(err ? t(`var.err.${err.key}`, { n: 'n' in err ? err.n : 0 }) : null);
	const help = $derived(variable.description || (variable.type === 'secret' && secretSet ? t('var.secretSet') : ''));
	let reveal = $state(false);
</script>

<div class="field">
	{#if variable.type === 'bool'}
		<label class="check" for={id}>
			<input {id} type="checkbox" bind:checked={() => !!value, (v) => (value = v)} {disabled} aria-describedby="{id}-h" />
			<span class="box" aria-hidden="true"></span>
			<span>{variable.label}</span>
		</label>
		{#if compact && help}<Help topic={variable.label} text={help} />{/if}
	{:else}
		<div class="shead">
			<label for={id}>{variable.label}{#if variable.required}<span class="req" aria-hidden="true"> *</span>{/if}</label>
			{#if compact && help}<Help topic={variable.label} text={help} />{/if}
		</div>
		{#if software && variable.key === 'mc_version'}
			<McVersionSelect {id} {software} bind:value {disabled} describedby="{id}-h" />
		{:else if variable.type === 'enum'}
			<select {id} class="input" bind:value {disabled} aria-describedby="{id}-h">
				{#each variable.options ?? [] as o (o)}<option value={o}>{o}</option>{/each}
			</select>
		{:else if variable.type === 'int'}
			<input {id} class="input mono" type="number" inputmode="numeric" bind:value {disabled} min={variable.min} max={variable.max || undefined} aria-invalid={errText ? 'true' : undefined} aria-describedby="{id}-h" />
		{:else if variable.type === 'secret'}
			<div class="pw">
				<input {id} class="input mono" type={reveal ? 'text' : 'password'} bind:value {disabled} autocomplete="new-password" placeholder={secretSet ? t('var.secretKeep') : ''} aria-invalid={errText ? 'true' : undefined} aria-describedby="{id}-h" />
				<button type="button" class="btn sm ghost" aria-pressed={reveal} onclick={() => (reveal = !reveal)} {disabled}>{reveal ? t('auth.hide') : t('auth.show')}</button>
			</div>
		{:else}
			<input {id} class="input" bind:value {disabled} autocomplete="off" aria-invalid={errText ? 'true' : undefined} aria-describedby="{id}-h" />
		{/if}
	{/if}
	<p class={errText ? 'err' : 'hint'} id="{id}-h" aria-live="polite">{errText ?? (compact ? '' : help)}</p>
</div>

<style>
	.req {
		color: var(--accent-text);
	}
	.pw {
		display: flex;
		gap: 6px;
	}
	.hint:empty {
		display: none;
	}
	.check {
		display: flex;
		align-items: center;
		gap: 10px;
		min-height: var(--ctl-h);
		cursor: pointer;
		font-size: 14px;
		font-weight: 500;
		color: var(--text);
	}
	.check input {
		position: absolute;
		opacity: 0;
		width: 1px;
		height: 1px;
	}
	.box {
		width: 36px;
		height: 20px;
		border-radius: 4px;
		border: 1px solid var(--edge);
		background: var(--well);
		position: relative;
		flex: none;
		transition: background var(--t), border-color var(--t);
	}
	.box::after {
		content: '';
		position: absolute;
		top: 2px;
		left: 2px;
		width: 14px;
		height: 14px;
		border-radius: 3px;
		background: var(--dim);
		transition: transform var(--t), background var(--t);
	}
	.check input:checked + .box {
		background: color-mix(in srgb, var(--accent) 20%, transparent);
		border-color: var(--accent);
	}
	.check input:checked + .box::after {
		transform: translateX(16px);
		background: var(--accent-text);
	}
	.check input:focus-visible + .box {
		outline: 2px solid var(--accent);
		outline-offset: 2px;
	}
	.check input:disabled + .box {
		opacity: 0.45;
	}
</style>
