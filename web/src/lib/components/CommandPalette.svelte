<script lang="ts">
	import { goto } from '$app/navigation';
	import { filterInstances, sortInstances } from '#lib/filters.ts';
	import { t } from '#lib/i18n/index.ts';
	import { can, instances } from '#lib/stores.svelte.ts';
	import Dialog from './Dialog.svelte';
	import StateLabel from './StateLabel.svelte';

	let { open = $bindable(false) }: { open: boolean } = $props();
	let q = $state('');
	let active = $state(0);
	let input: HTMLInputElement | undefined = $state();

	type Item = { key: string; group: 'inst' | 'act'; label: string; sub: string; href: string; inst?: import('#lib/types.ts').Instance };
	const actions: Item[] = $derived([
		{ key: 'a-lib', group: 'act' as const, label: t('palette.library'), sub: '', href: '/' },
		...(can.create ? [{ key: 'a-new', group: 'act' as const, label: t('palette.create'), sub: '', href: '/nuevo' }] : [])
	]);
	const items: Item[] = $derived.by(() => {
		const found = sortInstances(filterInstances(instances.list, { query: q, tags: [], state: 'all' })).map((i) => ({
			key: i.id,
			group: 'inst' as const,
			label: i.name,
			sub: `${i.template_name}  ${i.port ? ':' + i.port : ''}`,
			href: `/i/${i.id}`,
			inst: i
		}));
		const acts = q.trim() ? actions.filter((a) => a.label.toLowerCase().includes(q.trim().toLowerCase())) : actions;
		return [...found, ...acts];
	});

	$effect(() => {
		if (open) {
			q = '';
			active = 0;
			queueMicrotask(() => input?.focus());
		}
	});
	$effect(() => {
		items.length;
		active = 0;
	});

	function go(i: Item | undefined) {
		if (!i) return;
		open = false;
		goto(i.href);
	}
	function key(e: KeyboardEvent) {
		if (e.key === 'ArrowDown') active = Math.min(active + 1, items.length - 1);
		else if (e.key === 'ArrowUp') active = Math.max(active - 1, 0);
		else if (e.key === 'Enter') go(items[active]);
		else return;
		e.preventDefault();
		document.getElementById(`pal-${active}`)?.scrollIntoView({ block: 'nearest' });
	}
</script>

<Dialog bind:open label={t('palette.title')} align="top">
	<div class="pal">
		<input
			bind:this={input}
			class="q"
			role="combobox"
			aria-expanded="true"
			aria-controls="pal-list"
			aria-activedescendant={items.length ? `pal-${active}` : undefined}
			aria-label={t('palette.title')}
			placeholder={t('palette.placeholder')}
			bind:value={q}
			onkeydown={key}
			autocomplete="off"
			spellcheck="false"
		/>
		<ul id="pal-list" role="listbox" aria-label={t('palette.results')}>
			{#each items as it, i (it.key)}
				{#if i === 0 || items[i - 1].group !== it.group}
					<li class="grp mono" role="presentation" aria-hidden="true">{it.group === 'inst' ? t('palette.groupInstances') : t('palette.groupActions')}</li>
				{/if}
				<!-- svelte-ignore a11y_click_events_have_key_events -->
				<li id="pal-{i}" role="option" aria-selected={i === active} class:on={i === active} onclick={() => go(it)} onpointermove={() => (active = i)}>
					<span class="txt">
						<span class="l">{it.label}</span>
						{#if it.sub.trim()}<span class="s mono dim">{it.sub}</span>{/if}
					</span>
					{#if it.inst}<StateLabel state={it.inst.state} install={it.inst.install.status} asleep={it.inst.asleep} />{/if}
				</li>
			{:else}
				<li class="none muted">{t('palette.none')}</li>
			{/each}
		</ul>
		<p class="foot dim"><span class="mono">↑↓</span> {t('palette.move')} <span class="mono">Enter</span> {t('palette.open')} <span class="mono">Esc</span> {t('common.close').toLowerCase()}</p>
	</div>
</Dialog>

<style>
	/* Refero 96a95e41-7c23-4cf7-85fd-2485e62dbe26 – Linear, paleta de búsqueda: campo arriba sin caja, etiqueta de grupo
	   pequeña, filas de dos líneas (nombre y descripción debajo) y la fila activa con relleno suave redondeado.
	   Fondo atenuado y borroso detrás: ver Dialog.svelte. */
	.pal {
		display: grid;
	}
	.q {
		width: 100%;
		min-height: 54px;
		padding: 0 18px;
		background: transparent;
		border: 0;
		border-bottom: 1px solid var(--rule);
		font-size: 16px;
		color: var(--text);
	}
	.q:focus-visible {
		outline: none;
		box-shadow: inset 0 -2px 0 var(--accent);
		border-radius: 0;
	}
	ul {
		max-height: min(50dvh, 380px);
		overflow: auto;
		overscroll-behavior: none;
		padding: 6px;
	}
	.grp {
		padding: 10px 12px 4px;
		font-size: 11px;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		color: var(--dim);
	}
	li[role='option'] {
		min-height: 48px;
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		padding: 6px 12px;
		border-radius: var(--r-tile);
		cursor: pointer;
		font-size: 14px;
		transition: background var(--t);
	}
	li.on {
		background: color-mix(in srgb, var(--text) 7%, transparent);
	}
	/* Sobre el relleno de la fila activa el gris tenue no llega a 4,5:1; se sube un escalón. */
	li.on .s.dim {
		color: var(--muted);
	}
	.txt {
		display: grid;
		gap: 1px;
		min-width: 0;
	}
	.l {
		font-weight: 500;
	}
	.s {
		font-size: 12px;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.none {
		padding: 16px 12px;
	}
	.foot {
		margin: 0;
		padding: 8px 14px;
		font-size: 12px;
		border-top: 1px solid var(--rule);
	}
	.foot .mono {
		color: var(--muted);
		margin-left: 6px;
	}
</style>
