<script lang="ts">
	import { onDestroy } from 'svelte';
	import { api } from '#lib/api.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { blockedReason, initialValues, optionLabel, requestParams, suggestions, validateParams, type ParamError } from '#lib/minecraft/actions.ts';
	import { runAction } from '#lib/minecraft/runflow.svelte.ts';
	import type { McActionDef, McActionPreview, McPlayers } from '#lib/minecraft/types.ts';
	import { can, errorMessage } from '#lib/stores.svelte.ts';
	import type { Instance } from '#lib/types.ts';
	import ItemPicker from './ItemPicker.svelte';

	/**
	 * El formulario de UNA acción del catálogo: pide solo los datos que faltan (`fixed` son los que ya se saben, como el jugador de
	 * una ficha), enseña el comando exacto que va a recibir el servidor (vista previa del servidor, no inventada aquí) y ejecuta.
	 */
	let {
		inst,
		action,
		players = null,
		fixed = {},
		compact = false,
		ran
	}: { inst: Instance; action: McActionDef; players?: McPlayers | null; fixed?: Record<string, string>; compact?: boolean; ran?: () => void } = $props();

	const uid = $props.id();
	// svelte-ignore state_referenced_locally
	let values = $state<Record<string, string>>(initialValues(action, fixed));
	let touched = $state<Record<string, boolean>>({});
	let tried = $state(false);
	let pv = $state<McActionPreview | null>(null);
	let pvError = $state<string | null>(null);
	let busy = $state(false);
	let timer: ReturnType<typeof setTimeout> | undefined;
	let seq = 0;

	const shown = $derived(action.params.filter((p) => !(p.key in fixed)));
	const all = $derived({ ...values, ...fixed });
	const errors = $derived(validateParams(action, all));
	const blocked = $derived(blockedReason(action, { operate: can.act(inst, 'view'), admin: can.owns(inst) }));
	const params = $derived(requestParams(action, all));
	const ready = $derived(Object.keys(errors).length === 0);

	// Vista previa del servidor cuando los datos son válidos; un contador descarta las respuestas viejas. Depende de un texto
	// (no del objeto `params`) para que un redibujado del padre con los mismos datos no la borre ni la repita.
	const paramsKey = $derived(JSON.stringify(params));
	/** Sube al pulsar «Reintentar» para volver a pedir la vista previa. */
	let retry = $state(0);
	$effect(() => {
		const body = { action: action.id, params: JSON.parse(paramsKey) as Record<string, string> };
		const ok = ready;
		retry;
		clearTimeout(timer);
		pv = null;
		pvError = null;
		if (!ok) return;
		const mine = ++seq;
		timer = setTimeout(async () => {
			try {
				const r = await api.mcActionPreview(inst.id, body);
				if (mine === seq) pv = r;
			} catch (e) {
				if (mine === seq) pvError = errorMessage(e);
			}
		}, 300);
	});
	onDestroy(() => clearTimeout(timer));

	const errText = (e: ParamError) => t(`mc.err.${e}` as MessageKey);
	const set = (k: string, v: string) => {
		values[k] = v;
		touched[k] = true;
	};
	const blockedText = $derived(
		blocked?.kind === 'viewer' ? t('mc.act.viewer') : blocked?.kind === 'admin' ? t('mc.act.adminOnly') : blocked?.kind === 'phase' ? (blocked.why ?? t('mc.action.notNow')) : ''
	);

	async function run() {
		tried = true;
		if (!ready || blocked || busy) return;
		busy = true;
		try {
			if (await runAction(inst.id, action.id, params, action.title)) {
				for (const p of shown) if (p.type === 'text' || p.type === 'player' || p.type === 'item') values[p.key] = '';
				touched = {};
				tried = false;
				ran?.();
			}
		} finally {
			busy = false;
		}
	}
</script>

<form
	class="af"
	class:compact
	onsubmit={(e) => {
		e.preventDefault();
		run();
	}}
	aria-label={action.title}
>
	{#if !compact && action.description}<p class="desc">{action.description}</p>{/if}
	<div class="fields">
	{#each shown as p (p.key)}
		{@const id = `${uid}-${p.key}`}
		{@const err = (touched[p.key] || tried) && errors[p.key]}
		<div class="field">
			<label for={id}>{p.label}{#if p.optional}<span class="dim">{' · '}{t('mc.param.optional')}</span>{/if}</label>
			{#if p.type === 'item'}
				<ItemPicker instance={inst.id} {id} value={values[p.key]} pick={(v) => set(p.key, v)} />
			{:else if p.type === 'enum'}
				<select {id} class="input" value={values[p.key]} onchange={(e) => set(p.key, e.currentTarget.value)} aria-invalid={err ? 'true' : undefined}>
					{#if p.optional}<option value="">{t('mc.param.noReason')}</option>{/if}
					{#each p.options ?? [] as o (o)}<option value={o}>{optionLabel(p, o)}</option>{/each}
				</select>
			{:else if p.type === 'player'}
				<input {id} class="input" list="{id}-l" value={values[p.key]} oninput={(e) => set(p.key, e.currentTarget.value)} onblur={() => (touched[p.key] = true)} placeholder={t('mc.console.playerPh')} maxlength="20" autocomplete="off" autocapitalize="off" spellcheck="false" aria-invalid={err ? 'true' : undefined} aria-describedby={err ? `${id}-e` : undefined} />
				<datalist id="{id}-l">{#each suggestions(p, players) as n (n)}<option value={n}></option>{/each}</datalist>
			{:else if p.type === 'int'}
				<input {id} class="input mono" type="number" inputmode="numeric" min={p.min} max={p.max} value={values[p.key]} oninput={(e) => set(p.key, e.currentTarget.value)} aria-invalid={err ? 'true' : undefined} aria-describedby={err ? `${id}-e` : undefined} />
				{#if p.min !== undefined && p.max}<span class="hint">{t('mc.param.range', { min: p.min, max: p.max })}</span>{/if}
			{:else}
				<input {id} class="input" value={values[p.key]} oninput={(e) => set(p.key, e.currentTarget.value)} maxlength={p.max || 200} autocomplete="off" aria-invalid={err ? 'true' : undefined} aria-describedby={err ? `${id}-e` : undefined} />
			{/if}
			{#if err}<p class="err" id="{id}-e" role="alert">{errText(err)}</p>{/if}
		</div>
	{/each}

	<!-- El sitio de la vista previa está siempre reservado: nada salta al aparecer el comando. -->
	<div class="slot">
	{#if pv}
		<div class="pv">
			<span class="dim">{t('mc.pv.label')}</span>
			<code class="mono">{action.kind === 'command' ? '> ' : ''}{pv.command}</code>
			{#if pv.warning}<p class="warnt">{pv.warning}</p>{/if}
		</div>
	{:else if pvError}
		<p class="err" role="alert">{pvError} <button type="button" class="btn sm" onclick={() => retry++}>{t('common.retry')}</button></p>
	{/if}

	{#if blockedText}<p class="why">{blockedText}</p>{/if}
	</div>
	</div>
	<div class="go">
		{#if action.danger || pv?.danger}<span class="warnt">{t('mc.console.askFirst')}</span>{/if}
		<button class="btn sm" class:primary={!compact} type="submit" disabled={!!blocked || busy}>{busy ? t('common.working') : t('mc.console.run')}</button>
	</div>
</form>

<style>
	.af {
		display: grid;
		gap: 10px;
	}
	/* En la ficha del jugador: los campos ruedan y «Ejecutar» queda siempre abajo, en el mismo sitio. */
	.af.compact {
		grid-template-rows: minmax(0, 1fr) auto;
		height: 100%;
	}
	.fields {
		display: grid;
		gap: 10px;
		align-content: start;
	}
	.compact .fields {
		overflow-y: auto;
		padding-right: 2px;
	}
	.slot {
		display: grid;
		gap: 6px;
		align-content: start;
		min-height: 58px;
	}
	.desc {
		font-size: 13px;
		color: var(--muted);
		margin: 0;
	}
	.pv {
		display: grid;
		gap: 2px;
		padding: 8px 10px;
		border: 1px solid var(--rule);
		border-radius: var(--r-ctl);
		background: var(--canvas);
		font-size: 12px;
	}
	.pv code {
		color: var(--text);
		overflow-wrap: anywhere;
		white-space: pre-wrap;
	}
	.warnt {
		font-size: 12px;
		line-height: 1.3;
		color: var(--warn-text);
		margin: 0;
	}
	.why {
		font-size: 13px;
		color: var(--muted);
		margin: 0;
	}
	.go {
		display: flex;
		align-items: center;
		justify-content: flex-end;
		gap: 10px;
	}
	.hint {
		font-size: 12px;
	}
</style>
