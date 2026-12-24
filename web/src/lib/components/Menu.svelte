<script lang="ts" module>
	export interface MenuItem {
		key: string;
		label: string;
		disabled?: boolean;
		/** Por qué está apagada; se muestra bajo el nombre. */
		reason?: string;
		danger?: boolean;
		separator?: boolean;
	}
</script>

<script lang="ts">
	import DotsThree from 'phosphor-svelte/lib/DotsThree';
	import { tick } from 'svelte';
	import { t } from '#lib/i18n/index.ts';

	let { items, label, onpick }: { items: MenuItem[]; label: string; onpick: (key: string) => void } = $props();
	let open = $state(false);
	let root: HTMLDivElement | undefined = $state();
	let list: HTMLUListElement | undefined = $state();
	let flip = $state(false);

	async function toggle() {
		open = !open;
		if (!open) return;
		await tick();
		const r = list?.getBoundingClientRect();
		flip = !!r && r.bottom > window.innerHeight - 8;
		list?.querySelector<HTMLButtonElement>('button:not([disabled])')?.focus();
	}
	function close(focusBack = false) {
		open = false;
		if (focusBack) root?.querySelector<HTMLButtonElement>('.trigger')?.focus();
	}
	function key(e: KeyboardEvent) {
		if (!open) return;
		if (e.key === 'Escape') {
			e.preventDefault();
			close(true);
		}
		const btns = [...(list?.querySelectorAll<HTMLButtonElement>('button:not([disabled])') ?? [])];
		const i = btns.indexOf(document.activeElement as HTMLButtonElement);
		if (e.key === 'ArrowDown') (e.preventDefault(), btns[(i + 1) % btns.length]?.focus());
		if (e.key === 'ArrowUp') (e.preventDefault(), btns[(i - 1 + btns.length) % btns.length]?.focus());
		if (e.key === 'Tab') close();
	}
	function pick(it: MenuItem) {
		if (it.disabled) return;
		close(true);
		onpick(it.key);
	}
</script>

<svelte:window onclick={(e) => open && root && !root.contains(e.target as Node) && close()} />

<div class="menu" bind:this={root} onkeydown={key} role="presentation">
	<button class="btn sm ghost icon trigger" aria-haspopup="menu" aria-expanded={open} aria-label={label} title={label} onclick={toggle}><DotsThree size={20} weight="bold" /></button>
	{#if open}
		<ul class="list" class:flip bind:this={list} role="menu" aria-label={label}>
			{#each items as it (it.key)}
				{#if it.separator}<li role="separator" class="sep"></li>{/if}
				<li role="none">
					<button role="menuitem" class="item" class:danger={it.danger} disabled={it.disabled} onclick={() => pick(it)}>
						<span>{it.label}</span>
						{#if it.disabled && it.reason}<small>{it.reason}</small>{/if}
					</button>
				</li>
			{/each}
			{#if !items.length}<li class="empty muted">{t('common.nothing')}</li>{/if}
		</ul>
	{/if}
</div>

<style>
	.menu {
		position: relative;
		display: inline-block;
	}
	.list {
		position: absolute;
		right: 0;
		top: calc(100% + 4px);
		z-index: var(--z-pop);
		min-width: 220px;
		max-width: 280px;
		padding: 4px;
		border: 1px solid var(--edge);
		border-radius: var(--r-card);
		background: var(--card);
		box-shadow: 0 16px 48px rgba(0, 0, 0, 0.55);
	}
	.list.flip {
		top: auto;
		bottom: calc(100% + 4px);
	}
	.item {
		display: grid;
		gap: 2px;
		width: 100%;
		min-height: var(--ctl-h);
		padding: 6px 10px;
		border: 0;
		border-radius: var(--r-ctl);
		background: none;
		color: var(--text);
		text-align: left;
		font-size: 14px;
		cursor: pointer;
	}
	.item:hover:not(:disabled),
	.item:focus-visible {
		background: var(--control);
	}
	.item:disabled {
		color: var(--dim);
		cursor: not-allowed;
	}
	.item.danger:not(:disabled) {
		color: var(--bad-text);
	}
	small {
		font-size: 12px;
		color: var(--dim);
		white-space: normal;
	}
	.sep {
		height: 1px;
		margin: 4px 0;
		background: var(--rule);
	}
	.empty {
		padding: 8px 10px;
		font-size: 13px;
	}
</style>
