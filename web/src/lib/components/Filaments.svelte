<script lang="ts">
	// Refero 39f9e47d-d764-4326-b9e6-0dea27b9c2e0 – Axiom: «Diagonal light filaments». Capa recortada de 720 x 670 con 5
	// trazos de 1 px a ~45° separados 40-80 px, degradado transparente -> rgba(ámbar, .25) -> transparente, un destello
	// blanco al 50 % con su copia desenfocada (12 px) debajo, y los bordes difuminados contra el lienzo.
	// Decorativo: aria-hidden, sin eventos, y solo en una zona sin texto (lo decide quien lo coloca).
	const uid = $props.id();
	const lines = [-190, -110, -40, 40, 130];
</script>

<div class="fil" aria-hidden="true">
	<svg viewBox="0 0 720 670" width="720" height="670" focusable="false">
		<defs>
			<linearGradient id="fil-{uid}" x1="0" y1="1" x2="1" y2="0">
				<stop offset="0" stop-color="rgb(245 179 46)" stop-opacity="0" />
				<stop offset="0.5" stop-color="rgb(245 179 46)" stop-opacity="0.25" />
				<stop offset="1" stop-color="rgb(245 179 46)" stop-opacity="0" />
			</linearGradient>
			<filter id="glow-{uid}" x="-300%" y="-300%" width="700%" height="700%"><feGaussianBlur stdDeviation="12" /></filter>
		</defs>
		{#each lines as x (x)}
			<path d="M{x} 670 L{x + 670} 0" fill="none" stroke="url(#fil-{uid})" stroke-width="1" />
		{/each}
		<g class="glint">
			<path d="M466 174 L494 146" stroke="rgb(255 255 255 / 0.5)" stroke-width="2" filter="url(#glow-{uid})" opacity="0.6" />
			<path d="M466 174 L494 146" stroke="rgb(255 255 255 / 0.5)" stroke-width="1" />
		</g>
	</svg>
</div>

<style>
	.fil {
		position: absolute;
		inset: 0;
		overflow: hidden;
		pointer-events: none;
		-webkit-mask-image: radial-gradient(closest-side at 55% 45%, #000 45%, transparent 100%);
		mask-image: radial-gradient(closest-side at 55% 45%, #000 45%, transparent 100%);
	}
	svg {
		position: absolute;
		right: -90px;
		top: -30px;
		width: 720px;
		height: 670px;
		max-width: none;
	}
	@media (prefers-reduced-motion: no-preference) {
		.fil {
			animation: fil-in 1.2s var(--ease-out) both;
		}
		.glint {
			animation: glint 5s var(--ease) infinite alternate;
		}
		@keyframes fil-in {
			from {
				opacity: 0;
			}
		}
		@keyframes glint {
			from {
				opacity: 0.35;
			}
			to {
				opacity: 1;
			}
		}
	}
</style>
