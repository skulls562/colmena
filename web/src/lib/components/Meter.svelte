<script lang="ts">
	/** Medidor circular. Al acercarse al límite cambia de color y lo dice con palabras, no solo con el color. */
	let { label, value, max, text, detail = '', tight = 75, full = 90 }: { label: string; value: number; max: number; text: string; detail?: string; tight?: number; full?: number } = $props();

	import { t } from '#lib/i18n/index.ts';

	const R = 42;
	const LENGTH = 2 * Math.PI * R;
	const pct = $derived(max > 0 ? Math.min(100, Math.max(0, (value / max) * 100)) : 0);
	const level = $derived(max <= 0 ? '' : pct >= full ? 'bad' : pct >= tight ? 'warn' : '');
	const note = $derived(level === 'bad' ? t('meter.full') : level === 'warn' ? t('meter.tight') : '');
</script>

<div class="meter {level}" role="meter" aria-label={label} aria-valuemin="0" aria-valuemax="100" aria-valuenow={Math.round(pct)} aria-valuetext={[text, detail, note].filter(Boolean).join(', ')}>
	<div class="dial">
		<svg viewBox="0 0 100 100" aria-hidden="true">
			<circle class="track" cx="50" cy="50" r={R} />
			<circle class="fill" cx="50" cy="50" r={R} stroke-dasharray={LENGTH} stroke-dashoffset={LENGTH * (1 - pct / 100)} />
		</svg>
		<span class="mono val">{text}</span>
	</div>
	<span class="name">{label}</span>
	{#if detail}<span class="mono dim detail">{detail}</span>{/if}
	{#if note}<span class="note-word">{note}</span>{/if}
</div>

<style>
	.meter {
		--tone: var(--accent);
		display: grid;
		justify-items: center;
		align-content: start;
		gap: 2px;
		min-width: 0;
		text-align: center;
	}
	.meter.warn {
		--tone: var(--warn-text);
	}
	.meter.bad {
		--tone: var(--bad-text);
	}
	.dial {
		position: relative;
		width: min(104px, 100%);
		aspect-ratio: 1;
		display: grid;
		place-items: center;
	}
	svg {
		position: absolute;
		inset: 0;
		transform: rotate(-90deg);
	}
	circle {
		fill: none;
		stroke-width: 10;
	}
	.track {
		stroke: var(--control);
	}
	.fill {
		stroke: var(--tone);
		transition: stroke-dashoffset 200ms cubic-bezier(0.4, 0, 0.2, 1);
	}
	@media (prefers-reduced-motion: reduce) {
		.fill {
			transition: none;
		}
	}
	.val {
		font-size: 16px;
		font-weight: 600;
	}
	.name {
		font-weight: 700;
		font-size: 14px;
	}
	.detail {
		font-size: 12px;
	}
	.note-word {
		font-size: 12px;
		font-weight: 700;
		color: var(--tone);
	}
</style>
