<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '#lib/api.ts';
	import { t, type MessageKey } from '#lib/i18n/index.ts';
	import { runAction } from '#lib/minecraft/runflow.svelte.ts';
	import { compareMc } from '#lib/minecraft/version.ts';
	import type { McProperties } from '#lib/minecraft/types.ts';
	import { can, errorMessage, toast } from '#lib/stores.svelte.ts';
	import type { Instance, Schedule } from '#lib/types.ts';

	/** Reglas rápidas, mensaje a todos y copia diaria. Las órdenes pasan por el mismo catálogo de acciones de siempre. */
	/** `bare`: sin marco ni título, para meterlo dentro de una tarjeta plegable. */
	let { inst, bare = false }: { inst: Instance; bare?: boolean } = $props();

	let values = $state<McProperties>({});
	let message = $state('');
	let busy = $state(false);
	let daily = $state<Schedule | null>(null);
	let dailyBusy = $state(false);

	const running = $derived(inst.state === 'running');
	const version = $derived(String(inst.variables?.mc_version ?? ''));
	// «latest» es la última: ya usa la regla del mundo.
	const pvpRule = $derived(!/^\d/.test(version) || compareMc(version, '1.21.9') >= 0);

	async function load() {
		if (can.sees(inst, 'files')) api.mcGetProperties(inst.id).then((r) => (values = r.properties), () => {});
		if (can.owns(inst)) api.listSchedules(inst.id).then((list) => (daily = pickDaily(list)), () => {});
	}
	onMount(load);

	/** La copia diaria es cualquier tarea que solo copie, una vez al día a una hora fija. */
	const isDaily = (s: Schedule) => s.trigger.type === 'cron' && /^\d{1,2} \d{1,2} \* \* \*$/.test(s.trigger.cron) && s.steps.length === 1 && s.steps[0].action === 'backup';
	const pickDaily = (list: Schedule[]) => list.filter(isDaily).find((s) => s.enabled) ?? list.find(isDaily) ?? null;
	const dailyTime = $derived.by(() => {
		if (daily?.trigger.type !== 'cron') return '';
		const [m, h] = daily.trigger.cron.split(' ');
		return `${h.padStart(2, '0')}:${m.padStart(2, '0')}`;
	});

	async function setDaily(on: boolean) {
		dailyBusy = true;
		try {
			if (daily) daily = await api.patchSchedule(inst.id, daily.id, { enabled: on });
			else if (on) daily = await api.createSchedule(inst.id, { name: t('rules.dailyName'), enabled: true, trigger: { type: 'cron', cron: '0 4 * * *' }, steps: [{ action: 'backup' }], missed: 'run_once' });
		} catch (e) {
			toast(errorMessage(e), 'error');
			load();
		} finally {
			dailyBusy = false;
		}
	}

	async function run(action: string, params: Record<string, string>, title: MessageKey) {
		busy = true;
		try {
			return await runAction(inst.id, action, params, t(title));
		} finally {
			busy = false;
		}
	}
	/** Los ajustes de server.properties: se guardan siempre; si no se pueden aplicar al momento, se dice. */
	async function save(key: string, value: string, note: MessageKey) {
		busy = true;
		try {
			values = (await api.mcPutProperties(inst.id, { [key]: value })).properties;
			toast(t(note));
		} catch (e) {
			toast(errorMessage(e), 'error');
		} finally {
			busy = false;
		}
	}
	async function difficulty(level: string) {
		if (running) await run('difficulty', { level }, 'rules.difficulty');
		await save('difficulty', level, running ? 'rules.instant' : 'rules.savedOff');
	}
	async function say(e: Event) {
		e.preventDefault();
		if (message.trim() && (await run('say', { message: message.trim() }, 'rules.say'))) message = '';
	}
	const LEVELS = ['peaceful', 'easy', 'normal', 'hard'];
	// Las órdenes van por la consola; lo que se guarda en server.properties, por los archivos.
	const noCmd = $derived(busy || !can.act(inst, 'console'));
	const noFile = $derived(busy || !can.act(inst, 'files'));
</script>

<section class="rules" class:bare aria-label={t('rules.title')}>
	<p class="hint">{running ? t('rules.instant') : t('rules.needOn')}</p>

	<div class="rule" role="group" aria-labelledby="r-diff">
		<span id="r-diff">{t('rules.difficulty')}</span>
		<span class="opts">
			{#each LEVELS as l (l)}<button class="chip" aria-pressed={values.difficulty === l} disabled={noFile || (running && noCmd)} onclick={() => difficulty(l)}>{t(`mc.diff.${l}` as MessageKey)}</button>{/each}
		</span>
	</div>
	<div class="rule" role="group" aria-labelledby="r-pvp">
		<span id="r-pvp">{t('rules.pvp')}</span>
		<span class="opts">
			{#each ['true', 'false'] as v (v)}
				<button class="chip" aria-pressed={!pvpRule && values.pvp === v} disabled={pvpRule ? noCmd || !running : noFile} onclick={() => (pvpRule ? run('pvp', { state: v }, 'rules.pvp') : save('pvp', v, running ? 'rules.restart' : 'rules.savedOff'))}>{t(v === 'true' ? 'rules.on' : 'rules.off')}</button>
			{/each}
		</span>
	</div>
	<div class="rule" role="group" aria-labelledby="r-keep">
		<span id="r-keep">{t('rules.keep')}</span>
		<span class="opts">
			{#each ['true', 'false'] as v (v)}<button class="chip" disabled={noCmd || !running} onclick={() => run('keep_inventory', { state: v }, 'rules.keep')}>{t(v === 'true' ? 'rules.on' : 'rules.off')}</button>{/each}
		</span>
	</div>
	<div class="rule" role="group" aria-labelledby="r-time">
		<span id="r-time">{t('rules.time')}</span>
		<span class="opts">
			{#each ['day', 'noon', 'night', 'midnight'] as v (v)}<button class="chip" disabled={noCmd || !running} onclick={() => run('time', { when: v }, 'rules.time')}>{t(`rules.time.${v}` as MessageKey)}</button>{/each}
		</span>
	</div>
	<div class="rule" role="group" aria-labelledby="r-wea">
		<span id="r-wea">{t('rules.weather')}</span>
		<span class="opts">
			{#each ['clear', 'rain', 'thunder'] as v (v)}<button class="chip" disabled={noCmd || !running} onclick={() => run('weather', { kind: v }, 'rules.weather')}>{t(`rules.weather.${v}` as MessageKey)}</button>{/each}
		</span>
	</div>

	<form class="say" onsubmit={say}>
		<label for="say-{inst.id}">{t('rules.say')}</label>
		<div>
			<input id="say-{inst.id}" class="input" bind:value={message} maxlength="200" placeholder={running ? t('rules.sayPh') : t('rules.needOn')} disabled={!running || !can.act(inst, 'console')} autocomplete="off" />
			<button class="btn sm primary" type="submit" disabled={noCmd || !running || !message.trim()}>{t('rules.send')}</button>
		</div>
	</form>

	{#if can.owns(inst)}
		<label class="daily">
			<input type="checkbox" role="switch" checked={!!daily?.enabled} disabled={dailyBusy} onchange={(e) => setDaily(e.currentTarget.checked)} />
			<span><strong>{t('rules.daily')}</strong><small class="hint">{daily?.enabled ? t('rules.dailyOn', { time: dailyTime }) : t('rules.dailyOff')}</small></span>
		</label>
	{/if}
</section>

<style>
	.rules {
		display: grid;
		gap: 10px;
		padding: 16px;
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--card);
	}
	.bare {
		padding: 0;
		border: 0;
		background: none;
	}
	.rule {
		display: flex;
		justify-content: space-between;
		align-items: center;
		flex-wrap: wrap;
		gap: 8px;
		font-size: 14px;
		padding-top: 8px;
		border-top: 1px solid var(--rule);
	}
	.opts {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}
	.chip:disabled {
		opacity: 0.45;
		cursor: not-allowed;
	}
	.say {
		display: grid;
		gap: 6px;
		padding-top: 8px;
		border-top: 1px solid var(--rule);
		font-size: 14px;
	}
	.say div {
		display: flex;
		gap: 8px;
	}
	.daily {
		display: flex;
		gap: 12px;
		align-items: center;
		padding-top: 8px;
		border-top: 1px solid var(--rule);
		font-size: 14px;
		cursor: pointer;
	}
	.daily input {
		width: 20px;
		height: 20px;
		accent-color: var(--accent);
	}
	.daily span {
		display: grid;
	}
</style>
