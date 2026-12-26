<script lang="ts">
	import { clock, dayName } from '#lib/cron.ts';
	import { t } from '#lib/i18n/index.ts';
	import type { Schedule } from '#lib/types.ts';
	import { buildGrid, layoutMarks, weekOf } from '#lib/weekGrid.ts';
	import { onMount } from 'svelte';

	let {
		schedules,
		tz,
		now,
		selected = null,
		onselect
	}: { schedules: Schedule[]; tz: string; now: number; selected?: string | null; onselect: (id: string) => void } = $props();

	const ROW = 36; // px por hora
	const week = $derived(weekOf(now, tz));
	const grid = $derived(buildGrid(schedules, week, tz));
	const laid = $derived(layoutMarks(grid.marks));
	const byId = $derived(new Map(schedules.map((s) => [s.id, s])));
	const nameOf = (id: string) => byId.get(id)?.name ?? '';
	const nowTop = $derived((week.nowMinute / 1440) * 24 * ROW);
	let scroller: HTMLDivElement | undefined = $state();

	onMount(() => {
		// Arranca mostrando las próximas horas, no la madrugada vacía.
		if (scroller) scroller.scrollTop = Math.max(0, nowTop - ROW * 2.5);
	});
	const dayLabel = (i: number) => dayName((i + 1) % 7).slice(0, 3);
	const dayNum = (i: number) => week.days[i].day;
</script>

<div class="wrap">
	<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
	<div class="scroll" bind:this={scroller} role="region" aria-label={t('sched.gridLabel')} tabindex="0">
		<div class="gridbox" style="--row:{ROW}px">
			<div class="heads" role="presentation">
				<div class="corner"></div>
				{#each week.days as d (d.index)}
					<div class="dh" class:today={d.index === week.nowDay} aria-current={d.index === week.nowDay ? 'date' : undefined}>
						<span class="dn">{dayLabel(d.index)}</span>
						<span class="dd mono">{d.day}</span>
					</div>
				{/each}
			</div>
			<div class="body" style="height:{24 * ROW}px">
				<div class="hours" aria-hidden="true">
					{#each Array.from({ length: 24 }, (_, h) => h) as h (h)}<div class="h mono">{clock(h, 0)}</div>{/each}
				</div>
				<div class="cols">
					{#each week.days as d (d.index)}
						<div class="col" class:today={d.index === week.nowDay}>
							{#each laid.filter((m) => m.day === d.index) as m (`${m.scheduleId}-${m.minute}`)}
								<button
									class="mark"
									class:on={selected === m.scheduleId}
									style="top:{(m.minute / 1440) * 24 * ROW}px;left:{(m.lane / m.lanes) * 100}%;width:calc({100 / m.lanes}% - 2px)"
									title="{clock(Math.floor(m.minute / 60), m.minute % 60)} · {nameOf(m.scheduleId)}"
									aria-label={t('sched.markLabel', { name: nameOf(m.scheduleId), day: dayName((d.index + 1) % 7), time: clock(Math.floor(m.minute / 60), m.minute % 60) })}
									onclick={() => onselect(m.scheduleId)}
								>
									<span class="mt mono">{clock(Math.floor(m.minute / 60), m.minute % 60)}</span>
									<span class="mn">{nameOf(m.scheduleId)}</span>
								</button>
							{/each}
						</div>
					{/each}
				</div>
				<div class="now" style="top:{nowTop}px" aria-hidden="true">
					<span class="nl mono">{clock(Math.floor(week.nowMinute / 60), week.nowMinute % 60)}</span>
				</div>
			</div>
		</div>
	</div>

	{#if grid.frequent.length || grid.events.length || grid.unplaced.length}
		<ul class="extra">
			{#each grid.frequent as f (f.scheduleId)}
				<li><button class="link" onclick={() => onselect(f.scheduleId)}>{nameOf(f.scheduleId)}</button> <span class="muted">· {t('sched.frequent', { n: f.label })}</span></li>
			{/each}
			{#each grid.events as id (id)}
				<li><button class="link" onclick={() => onselect(id)}>{nameOf(id)}</button> <span class="muted">· {t('sched.byEvent')}</span></li>
			{/each}
			{#each grid.unplaced as id (id)}
				<li><button class="link" onclick={() => onselect(id)}>{nameOf(id)}</button> <span class="muted">· {t('sched.noNext')}</span></li>
			{/each}
		</ul>
	{/if}
</div>

<style>
	/* Refero ee866469-1df9-47ec-a96c-ed90ca456084 – Amie, cuadrícula semanal oscura: líneas finas de hora y de día, bloques
	   de evento con barra de color a la izquierda, fondo teñido y sombra leve, y una línea roja de «ahora» con remate. */
	.wrap {
		display: grid;
		gap: 10px;
	}
	.scroll {
		max-height: min(62dvh, 520px);
		overflow: auto;
		overscroll-behavior: none;
		border: 1px solid var(--rule);
		border-radius: var(--r-card);
		background: var(--card);
	}
	.gridbox {
		min-width: 540px;
	}
	.heads {
		position: sticky;
		top: 0;
		z-index: 4;
		display: grid;
		grid-template-columns: 52px repeat(7, minmax(0, 1fr));
		background: var(--card);
		border-bottom: 1px solid var(--rule);
	}
	.dh {
		display: flex;
		align-items: baseline;
		justify-content: center;
		gap: 6px;
		padding: 8px 4px;
		font-size: 13px;
		color: var(--muted);
		border-left: 1px solid var(--rule);
	}
	.dh.today {
		color: var(--text);
	}
	.dh.today .dd {
		color: var(--accent-text);
	}
	.dd {
		font-size: 14px;
	}
	.body {
		position: relative;
		display: grid;
		grid-template-columns: 52px minmax(0, 1fr);
	}
	.hours {
		display: grid;
		grid-auto-rows: var(--row);
	}
	.h {
		font-size: 11px;
		color: var(--dim);
		text-align: right;
		padding-right: 8px;
		transform: translateY(-7px);
	}
	.h:first-child {
		visibility: hidden;
	}
	.cols {
		display: grid;
		grid-template-columns: repeat(7, minmax(0, 1fr));
	}
	.col {
		position: relative;
		border-left: 1px solid var(--rule);
		background-image: repeating-linear-gradient(to bottom, transparent 0, transparent calc(var(--row) - 1px), var(--rule) calc(var(--row) - 1px), var(--rule) var(--row));
	}
	.col.today {
		background-color: color-mix(in srgb, var(--accent) 4%, transparent);
	}
	.mark {
		position: absolute;
		min-height: 24px;
		height: 24px;
		display: flex;
		align-items: center;
		gap: 5px;
		padding: 0 6px;
		overflow: hidden;
		border: 0;
		border-left: 3px solid var(--accent);
		border-radius: 4px;
		background: color-mix(in srgb, var(--accent) 20%, transparent);
		box-shadow: 0 1px 2px rgba(0, 0, 0, 0.45);
		transition:
			background var(--t),
			box-shadow var(--t);
		color: var(--text);
		font-size: 11px;
		line-height: 1;
		text-align: left;
		cursor: pointer;
		white-space: nowrap;
		z-index: 2;
	}
	.mark:hover {
		background: color-mix(in srgb, var(--accent) 40%, transparent);
	}
	.mark.on {
		background: var(--accent-fill);
		outline: 1px solid var(--accent-text);
		z-index: 3;
	}
	.mark .mt {
		color: var(--accent-text);
		flex: none;
	}
	.mark.on .mt {
		color: var(--on-accent);
	}
	.mn {
		overflow: hidden;
		text-overflow: ellipsis;
	}
	.now {
		position: absolute;
		left: 0;
		right: 0;
		height: 0;
		border-top: 1px solid var(--bad);
		z-index: 4;
		pointer-events: none;
	}
	.now::before {
		content: '';
		position: absolute;
		left: 52px;
		top: -5px;
		width: 2px;
		height: 9px;
		border-radius: 1px;
		background: var(--bad);
	}
	.nl {
		position: absolute;
		left: 0;
		top: -9px;
		width: 50px;
		padding-right: 6px;
		text-align: right;
		font-size: 11px;
		color: var(--bad-text);
		background: var(--card);
	}
	.extra {
		display: grid;
		gap: 2px;
		font-size: 13px;
	}
	.link {
		background: none;
		border: 0;
		padding: 0;
		min-height: 28px;
		color: var(--accent-text);
		cursor: pointer;
		font: inherit;
	}
	.link:hover {
		text-decoration: underline;
	}
	@media (pointer: coarse) {
		.link {
			min-height: 44px;
		}
	}
</style>
