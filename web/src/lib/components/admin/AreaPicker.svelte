<script lang="ts">
	// Qué servidores alcanza una cuenta y con qué áreas: las mismas para todos, o una fila por servidor.
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { CAPS, toggleCap, type AreaChoice } from '#lib/perms.ts';
	import { instances } from '#lib/stores.svelte.ts';
	import type { Cap } from '#lib/types.ts';

	let { value = $bindable() }: { value: AreaChoice } = $props();
	const uid = $props.id();
	const label = (c: Cap) => t(`area.${c}` as MessageKey);
</script>

{#snippet boxes(list: Cap[], name: string, set: (next: Cap[]) => void)}
	<div class="caps" role="group" aria-label={name}>
		{#each CAPS as c (c)}
			<label class="check"><input type="checkbox" checked={list.includes(c)} onchange={(e) => set(toggleCap(list, c, e.currentTarget.checked))} />{label(c)}</label>
		{/each}
	</div>
{/snippet}

<fieldset class="areas">
	<legend>{t('admin.areas')}</legend>
	<label class="check"><input type="radio" name="{uid}-mode" checked={value.all} onchange={() => (value.all = true)} />{t('admin.areasAll')}</label>
	{#if value.all}
		<p class="hint">{t('admin.areasAllHelp')}</p>
		{@render boxes(value.every, t('admin.areasAll'), (next) => (value.every = next))}
	{/if}
	<label class="check"><input type="radio" name="{uid}-mode" checked={!value.all} onchange={() => (value.all = false)} />{t('admin.areasChoose')}</label>
	{#if !value.all}
		{#each instances.list as i (i.id)}
			<div class="srv">
				<strong>{i.name}</strong>
				{@render boxes(value.rows[i.id] ?? [], i.name, (next) => (value.rows[i.id] = next))}
			</div>
		{:else}
			<p class="muted">{t('admin.areasNone')}</p>
		{/each}
	{/if}
	<p class="hint">{t('admin.areasRoleNote')}</p>
	<p class="note warn">{t('admin.areasConsoleNote')}</p>
	<p class="note warn">{t('admin.areasBackupsNote')}</p>
</fieldset>

<style>
	.areas {
		display: grid;
		gap: 10px;
		min-width: 0;
		margin: 0;
		padding: 0;
		border: 0;
		font-size: 14px;
	}
	legend {
		margin-bottom: 8px;
		padding: 0;
	}
	.caps {
		display: flex;
		flex-wrap: wrap;
		gap: 6px 16px;
	}
	.srv {
		display: grid;
		gap: 6px;
		padding-top: 10px;
		border-top: 1px solid var(--rule);
		overflow-wrap: anywhere;
	}
	.srv strong {
		font-weight: 500;
	}
</style>
