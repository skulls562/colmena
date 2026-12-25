<script lang="ts">
	import Plus from 'phosphor-svelte/lib/Plus';
	import { formatMb } from '#lib/format.ts';
	import { t } from '#lib/i18n/index.ts';
	import { templates } from '#lib/stores.svelte.ts';
	import { bloqueSrc } from '#lib/bloques.ts';

	// Bienvenida del panel sin instancias. Composición de Refero 39f9e47d-d764-4326-b9e6-0dea27b9c2e0 (Axiom, «Instrument-stage
	// opening»): promesa a la izquierda, acciones compactas, escena de producto en marco doble debajo del texto y los
	// bloques en el lado libre de la derecha (solo en pantallas anchas, nunca detrás del texto).
	const tpl = $derived(templates.list.find((x) => x.supported));
	const port = $derived(tpl?.ports[0]);
</script>

<section class="stage" aria-labelledby="w-t">
	<div class="copy">
		<h2 id="w-t">{t('lib.emptyTitle')}</h2>
		<p class="muted">{t('lib.emptyBody')}</p>
		<div class="actions">
			<a class="btn primary" href="/nuevo"><Plus size={16} />{t('nav.new')}<span class="arr" aria-hidden="true">→</span></a>
		</div>
	</div>

	<!-- Miniatura fiel del asistente de creación: controles, filas ordenadas y un resultado. Es una vista, no se puede usar. -->
	<div class="scene frame" aria-hidden="true">
		<div class="well dissolve" style="--dissolve-h: 30px">
			<div class="tb"><span class="mono">{t('wizard.title')}</span></div>
			<dl class="rows">
				<div><dt>{t('wizard.template')}</dt><dd class="mono">{tpl?.name ?? '-'}</dd></div>
				<div><dt>{port?.label ?? t('wizard.step.resources')}</dt><dd class="mono">{port?.default ?? '-'}</dd></div>
				<div><dt>{t('settings.ram')}</dt><dd class="mono">{tpl ? formatMb(tpl.limits.ram_mb || 2048) : '-'}</dd></div>
			</dl>
			<div class="result"><span class="bar"></span><span>{t('welcome.result')}</span></div>
		</div>
	</div>

	<div class="light" aria-hidden="true">
		{#each ['cesped', 'diamante', 'tronco', 'lava', 'oro'] as const as b (b)}<img class={b} src={bloqueSrc(b)} alt="" width="111" height="128" />{/each}
	</div>
</section>

<style>
	.stage {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		gap: 32px;
		padding: 40px 0 24px;
	}
	.copy {
		display: grid;
		gap: 12px;
		justify-items: start;
		max-width: 560px;
	}
	h2 {
		font-size: clamp(26px, 4vw, 34px);
		line-height: 1.1;
		letter-spacing: -0.015em;
		font-weight: 400;
	}
	.copy p {
		font-size: 15px;
		line-height: 1.5;
		max-width: 46ch;
	}
	.actions {
		margin-top: 12px;
	}
	.scene {
		width: min(100%, 460px);
	}
	.tb {
		display: flex;
		align-items: center;
		height: 40px;
		padding: 0 14px;
		border-bottom: 1px solid var(--rule);
		font-size: 12px;
		color: var(--muted);
	}
	.rows {
		margin: 0;
		display: grid;
	}
	.rows > div {
		display: flex;
		justify-content: space-between;
		gap: 16px;
		padding: 11px 14px;
		border-bottom: 1px solid var(--rule);
		font-size: 13px;
	}
	dt {
		color: var(--muted);
	}
	dd {
		margin: 0;
	}
	.result {
		display: flex;
		align-items: center;
		gap: 10px;
		padding: 14px 14px 34px;
		font-size: 13px;
		color: var(--ready);
	}
	.bar {
		width: 3px;
		height: 14px;
		border-radius: 2px;
		background: var(--ready);
	}
	.light {
		display: none;
	}
	.light img {
		width: 111px;
		height: auto;
		filter: drop-shadow(0 8px 0 rgb(0 0 0 / 0.2));
	}
	@media (min-width: 1024px) {
		.stage {
			grid-template-columns: minmax(0, 560px) minmax(0, 1fr);
			column-gap: 48px;
			align-items: start;
		}
		.copy,
		.scene {
			grid-column: 1;
		}
		.light {
			display: flex;
			flex-wrap: wrap;
			align-content: center;
			justify-content: center;
			gap: 12px;
			position: relative;
			grid-column: 2;
			grid-row: 1 / span 2;
			min-height: 420px;
		}
	}
</style>
