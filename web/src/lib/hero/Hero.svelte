<script lang="ts">
	// Portada del inicio: la escena por capas (paint.ts), el rótulo, la firma y el control de temporada.
	// Solo se anima lo que se mueve (nieve, luces, humo, nubes), a pocos fotogramas, y nada con movimiento reducido o
	// con la pestaña u esta caja fuera de la vista.
	import { onMount } from 'svelte';
	import Snowflake from 'phosphor-svelte/lib/Snowflake';
	import { t } from '#lib/i18n/index.ts';
	import { session } from '#lib/stores.svelte.ts';
	import { M, loadTextures, paint, type Painted, type Textures } from './paint.ts';
	import { seasonPref, winter, type SeasonPref } from './season.ts';
	import Wordmark from './Wordmark.svelte';

	let box: HTMLDivElement;
	let sky: HTMLCanvasElement;
	let far: HTMLCanvasElement;
	let isles: HTMLCanvasElement;
	let front: HTMLCanvasElement;
	let fx: HTMLCanvasElement;

	let tex = $state.raw<Textures>();
	let size = $state({ w: 0, h: 0, p: 3 });
	let still = $state(false);
	let pref = $state<SeasonPref>('auto');
	const night = $derived(winter(pref, new Date()));
	const prefKey = () => `colmena.season.${session.user?.id ?? ''}`;

	function setPref(v: string) {
		pref = seasonPref(v);
		localStorage.setItem(prefKey(), pref);
	}
	onMount(() => {
		pref = seasonPref(localStorage.getItem(prefKey()));
		loadTextures().then((v) => (tex = v), () => {});
		const motion = matchMedia('(prefers-reduced-motion: reduce)');
		still = motion.matches;
		const onmotion = () => (still = motion.matches);
		motion.addEventListener('change', onmotion);
		const watch = new ResizeObserver(() => {
			const p = box.clientWidth < 600 ? 2 : 3;
			const w = Math.ceil(box.clientWidth / p);
			const h = Math.ceil(box.clientHeight / p);
			if (w !== size.w || h !== size.h || p !== size.p) size = { w, h, p };
		});
		watch.observe(box);
		return () => {
			watch.disconnect();
			motion.removeEventListener('change', onmotion);
		};
	});

	function move(e: PointerEvent) {
		if (still || e.pointerType !== 'mouse') return;
		const r = box.getBoundingClientRect();
		box.style.setProperty('--px', String(((e.clientX - r.left) / r.width - 0.5) * 2));
	}

	$effect(() => {
		const { w, h } = size;
		if (!tex || !w || !h) return;
		const scene = paint({ sky, far, isles, front }, tex, w, h, night);
		return animate(scene, w + 2 * M, h, night, still);
	});

	function animate(scene: Painted, w: number, h: number, snowing: boolean, frozen: boolean) {
		fx.width = w;
		fx.height = h;
		const c = fx.getContext('2d')!;
		const flakes = snowing && !frozen ? Array.from({ length: Math.round((w * h) / 230) }, (_, i) => ({ x: Math.random() * w, y: Math.random() * h, v: i % 4 ? 5 + Math.random() * 5 : 12 + Math.random() * 7, s: i % 4 ? 1 : 2, ph: Math.random() * 6 })) : [];
		const clouds = snowing ? [] : [0.04, 0.3, 0.55, 0.93].map((x, i) => ({ x: x * w, y: h * [0.12, 0.3, 0.09, 0.2][i], s: [1, 0.7, 0.8, 0.9][i] }));
		const draw = (s: number, dt: number) => {
			c.clearRect(0, 0, w, h);
			for (const k of clouds) {
				k.x = (k.x + dt * 3 * k.s) % (w + 60);
				const x = Math.round(k.x) - 40;
				const y = Math.round(k.y);
				c.fillStyle = 'rgb(255 255 255 / 0.88)';
				for (const [dx, dy, cw, ch] of [[0, 6, 40, 6], [6, 2, 16, 5], [18, 0, 12, 6], [28, 4, 8, 3]]) c.fillRect(x + dx * k.s, y + dy * k.s, cw * k.s, ch * k.s);
				c.fillStyle = 'rgb(190 222 246 / 0.9)';
				c.fillRect(x + 3 * k.s, y + 12 * k.s, 34 * k.s, 2);
			}
			for (const l of scene.stars) {
				c.fillStyle = `rgb(255 255 255 / ${0.5 + 0.5 * Math.sin(s * 1.5 + l.phase)})`;
				c.fillRect(l.x - 1, l.y, 3, 1);
				c.fillRect(l.x, l.y - 1, 1, 3);
			}
			for (const l of scene.lights) {
				const on = frozen ? 1 : 0.65 + 0.35 * Math.sin(s * 2.4 + l.phase);
				c.fillStyle = l.color;
				c.globalAlpha = on * 0.28;
				c.fillRect(l.x - 2, l.y - 1, 6, 4);
				c.fillRect(l.x - 1, l.y - 2, 4, 6);
				c.globalAlpha = 0.35 + 0.65 * on;
				c.fillRect(l.x, l.y, 2, 2);
				c.globalAlpha = 1;
			}
			const [sx, sy] = scene.smoke;
			for (let i = 0; i < 5; i++) {
				const k = ((frozen ? 0 : s * 0.22) + i / 5) % 1;
				const r = 2 + Math.round(k * 4);
				c.fillStyle = `rgb(220 225 240 / ${0.5 * (1 - k)})`;
				c.fillRect(Math.round(sx + k * 12 + Math.sin(k * 7) * 2 - r / 2), Math.round(sy - k * 30), r, r);
			}
			for (const f of flakes) {
				f.y = (f.y + f.v * dt) % h;
				c.fillStyle = f.s === 2 ? '#fff' : 'rgb(220 232 255 / 0.75)';
				c.fillRect(Math.round((f.x + Math.sin(s * 0.8 + f.ph) * 4 + w) % w), Math.round(f.y), f.s, f.s);
			}
		};
		draw(0, 0);
		if (frozen) return;
		let timer: ReturnType<typeof setInterval> | undefined;
		let visible = true;
		let last = performance.now();
		const tick = () => {
			const now = performance.now();
			draw(now / 1000, Math.min(0.2, (now - last) / 1000));
			last = now;
		};
		const sync = () => {
			clearInterval(timer);
			last = performance.now();
			timer = visible && !document.hidden ? setInterval(tick, 60) : undefined;
		};
		const seen = new IntersectionObserver(([e]) => {
			visible = e.isIntersecting;
			sync();
		});
		seen.observe(box);
		document.addEventListener('visibilitychange', sync);
		sync();
		return () => {
			clearInterval(timer);
			seen.disconnect();
			document.removeEventListener('visibilitychange', sync);
		};
	}

	// Cada capa mide en pantalla un múltiplo exacto de sus píxeles, para que no se emborronen.
	const style = $derived(`width:${(size.w + 2 * M) * size.p}px;height:${size.h * size.p}px;left:${-M * size.p}px`);
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="hero" class:night bind:this={box} onpointermove={move} onpointerleave={() => box.style.setProperty('--px', '0')}>
	<div class="scene" aria-hidden="true">
		<canvas bind:this={sky} {style} style:--depth="2"></canvas>
		<canvas bind:this={far} {style} style:--depth="6"></canvas>
		<canvas bind:this={isles} {style} style:--depth="12" class="isles"></canvas>
		<canvas bind:this={front} {style} style:--depth="18"></canvas>
		<canvas bind:this={fx} {style} style:--depth="18"></canvas>
	</div>

	<div class="title">
		<div class="mark"><Wordmark frost={night} /></div>
		<h1 class="plate"><span class="sr-only">{'Colmena '}</span>by skulls</h1>
	</div>

	<label class="season">
		<Snowflake size={16} weight="bold" />
		<span>{t('season.label')}</span>
		<select value={pref} onchange={(e) => setPref(e.currentTarget.value)}>
			<option value="auto">{t('season.auto')}</option>
			<option value="on">{t('season.on')}</option>
			<option value="off">{t('season.off')}</option>
		</select>
	</label>
</div>

<style>
	.hero {
		--px: 0;
		position: relative;
		isolation: isolate;
		z-index: 0;
		height: clamp(300px, 50vh, 440px);
		overflow: hidden;
		background: #63b4ee;
	}
	.hero.night {
		background: #101a42;
	}
	canvas {
		position: absolute;
		top: 0;
		max-width: none;
		image-rendering: pixelated;
		translate: calc(var(--px) * var(--depth) * -1px) 0;
		transition: translate 400ms cubic-bezier(0.4, 0, 0.2, 1);
	}
	.isles {
		animation: bob 7s steps(6) infinite alternate;
	}
	@keyframes bob {
		to {
			transform: translateY(9px);
		}
	}
	.title {
		position: absolute;
		top: clamp(14px, 4%, 26px);
		left: 50%;
		translate: -50% 0;
		display: grid;
		justify-items: center;
		gap: 8px;
		width: max-content;
		max-width: calc(100% - 24px);
	}
	.mark {
		width: clamp(232px, 36vw, 430px);
	}
	/* La placa oscura asegura el contraste de la firma sobre cualquier parte del cielo. */
	.plate {
		padding: 2px 18px;
		background: rgb(10 12 22 / 0.82);
		border: 2px solid #140d07;
		border-radius: 3px;
		box-shadow: inset 0 0 0 2px rgb(255 201 60 / 0.35);
		color: #fff;
	}
	h1 {
		margin: 0;
		font-size: 28px;
		line-height: 1.2;
		color: #fff;
	}
	.season {
		position: absolute;
		left: 10px;
		bottom: 10px;
		display: flex;
		align-items: center;
		gap: 6px;
		padding: 2px 4px 2px 10px;
		background: rgb(10 12 22 / 0.82);
		border: 2px solid #140d07;
		border-radius: 3px;
		color: #fff;
		font-size: 12px;
	}
	.season select {
		min-height: 30px;
		border: 0;
		background: #1c2033;
		color: #fff;
		font-size: 12px;
		font-weight: 700;
		cursor: pointer;
	}
	@media (pointer: coarse) {
		.season select {
			min-height: 44px;
		}
	}
	@media (max-width: 760px) {
		.hero {
			height: 270px;
		}
		h1 {
			font-size: 23px;
		}
		/* El botón grande monta sobre la franja de abajo de la escena: el control va por encima de él. */
		.season {
			bottom: 40px;
			left: 6px;
		}
		.season span {
			position: absolute;
			width: 1px;
			height: 1px;
			overflow: hidden;
			clip-path: inset(50%);
		}
	}
	@media (prefers-reduced-motion: reduce) {
		.isles {
			animation: none;
		}
		canvas {
			translate: none;
			transition: none;
		}
	}
</style>
