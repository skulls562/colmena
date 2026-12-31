<script lang="ts">
	// La columna del perfil: orden, activar, quitar. El asidero se arrastra (dedo o ratón) y con el teclado sube y baja.
	// Refero 1383e2df-8a27-4b20-868e-40286effd350 (Playdate): el color va en láminas enteras, aquí la cabecera de miel.
	import X from 'phosphor-svelte/lib/X';
	import { tick } from 'svelte';
	import { flip } from 'svelte/animate';
	import { scale, slide } from 'svelte/transition';
	import { prefersReducedMotion } from 'svelte/motion';
	import type { Drag } from '#lib/drag.svelte.ts';
	import { t } from '#lib/i18n/index.ts';
	import type { SetItem } from '#lib/minecraft/types.ts';
	import { keyOf, step, without } from '#lib/sets.ts';
	import Bee from '../Bee.svelte';
	import ModIcon from './ModIcon.svelte';

	let { items, pending, drag, onchange }: { items: SetItem[]; pending: Set<string>; drag: Drag; onchange: (next: SetItem[]) => void } = $props();

	const ms = $derived(prefersReducedMotion.current ? 0 : 220);
	const over = $derived(drag.current?.zone === 'profile' ? drag.current : null);
	let announce = $state('');
	let list: HTMLUListElement | undefined = $state();

	async function onkey(e: KeyboardEvent, item: SetItem) {
		const key = keyOf(item);
		if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
			e.preventDefault();
			const next = step(items, key, e.key === 'ArrowUp' ? -1 : 1);
			if (next === items) return;
			onchange(next);
			announce = t('sets.moved', { name: item.name, n: next.findIndex((i) => keyOf(i) === key) + 1, total: next.length });
			const button = e.currentTarget as HTMLElement;
			await tick();
			// Al moverse el nodo, algunos navegadores sueltan el foco.
			button.focus();
		} else if (e.key === 'Delete') {
			e.preventDefault();
			remove(item);
		}
	}
	async function remove(item: SetItem) {
		const at = items.findIndex((i) => keyOf(i) === keyOf(item));
		onchange(without(items, keyOf(item)));
		await tick();
		const handles = list?.querySelectorAll<HTMLElement>('[data-drag]');
		handles?.[Math.min(at, handles.length - 1)]?.focus();
	}
</script>

<p class="sr-only" role="status">{announce}</p>
{#if !items.length}
	<div class="void" class:over={!!over}>
		<Bee mode="rest" scale={4} />
		<strong>{t('sets.noItemsTitle')}</strong>
		<p class="muted">{t('sets.noItemsBody')}</p>
	</div>
{:else}
	<ul bind:this={list}>
		{#each items as item, n (keyOf(item))}
			{@const key = keyOf(item)}
			<li
				data-drop-row
				class:off={!item.enabled}
				class:lifted={drag.current?.from === 'profile' && keyOf(drag.current.item) === key}
				class:before={over?.index === n}
				class:after={over?.index === items.length && n === items.length - 1}
				animate:flip={{ duration: ms }}
				in:scale={{ start: 0.92, duration: ms }}
				out:slide={{ duration: ms }}
				onpointerdown={(e) => drag.start(e, 'profile', item)}
			>
				<button type="button" class="grip" data-drag aria-label={t('sets.handle', { name: item.name })} onkeydown={(e) => onkey(e, item)}>
					<ModIcon src={item.icon} size={48} />
				</button>
				<div class="txt">
					<strong>{item.name}</strong>
					<span class="dim">{item.version ? t('sets.pinned', { version: item.version }) : t('sets.anyVersion')}</span>
				</div>
				{#if pending.has(key)}<span class="carrier" title={t('sets.saving')}><Bee mode="fly" /></span>{/if}
				<div class="acts">
					<label class="check">
						<input
							type="checkbox"
							role="switch"
							aria-label={t('sets.enableName', { name: item.name })}
							checked={item.enabled}
							onchange={() => onchange(items.map((i) => (keyOf(i) === key ? { ...i, enabled: !i.enabled } : i)))}
						/>
						<span>{item.enabled ? t('sets.on') : t('sets.off')}</span>
					</label>
					<button type="button" class="btn sm ghost danger" aria-label={t('sets.takeName', { name: item.name })} onclick={() => remove(item)}><X size={16} />{t('sets.take')}</button>
				</div>
			</li>
		{/each}
	</ul>
{/if}

<style>
	.void {
		display: grid;
		justify-items: center;
		gap: 8px;
		padding: 44px 20px;
		border: 2px dashed var(--rule);
		border-radius: var(--r-card);
		text-align: center;
		transition: border-color var(--t);
	}
	.void.over {
		border-color: var(--accent);
		background: var(--tint);
	}
	ul {
		display: grid;
		gap: 6px;
	}
	li {
		position: relative;
		display: grid;
		grid-template-columns: auto minmax(0, 1fr) auto;
		align-items: center;
		gap: 4px 12px;
		padding: 8px 10px 4px 8px;
		border: 2px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--card);
		cursor: grab;
		transition:
			border-color var(--t),
			box-shadow var(--t),
			opacity var(--t);
	}
	li:hover {
		border-color: var(--edge-hover);
		/* Refero 1383e2df-8a27-4b20-868e-40286effd350 (Playdate): sombra dura desplazada, como carta levantada. */
		box-shadow: 5.3px 5.3px 0px 0px rgba(0, 0, 0, 0.25);
	}
	li.lifted {
		opacity: 0.35;
	}
	li.before::before,
	li.after::after {
		content: '';
		position: absolute;
		left: 0;
		right: 0;
		height: 4px;
		background: var(--accent);
	}
	li.before::before {
		top: -7px;
	}
	li.after::after {
		bottom: -7px;
	}
	.off .txt,
	.off .grip :global(.mi) {
		filter: grayscale(1);
		opacity: 0.6;
	}
	.grip {
		grid-row: span 2;
		align-self: start;
		padding: 0;
		border: 0;
		background: none;
		cursor: grab;
		touch-action: none;
		transition: transform 0.15s ease-out;
	}
	.grip:hover {
		transform: scale(1.08) rotate(-4deg);
	}
	.txt {
		display: grid;
		min-width: 0;
		overflow-wrap: anywhere;
		font-size: 13px;
	}
	.txt strong {
		font-size: 15px;
	}
	.carrier {
		grid-column: 3;
		grid-row: 1;
	}
	.acts {
		grid-column: 2 / -1;
		display: flex;
		flex-wrap: wrap;
		justify-content: space-between;
		align-items: center;
		gap: 8px;
	}
</style>
