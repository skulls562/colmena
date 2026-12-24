<script lang="ts">
	import { coverSpec, W, H } from '#lib/covers.ts';

	let { cover, label = '' }: { cover: string; label?: string } = $props();
	const uid = $props.id();
	const spec = $derived(coverSpec(cover));
</script>

<svg viewBox="0 0 {W} {H}" preserveAspectRatio="xMidYMid slice" role={label ? 'img' : undefined} aria-label={label || undefined} aria-hidden={label ? undefined : 'true'}>
	<defs>
		<linearGradient id="bg-{uid}" x1="0" y1="0" x2="0" y2="1">
			<stop offset="0" stop-color={spec.bg[0]} />
			<stop offset="1" stop-color={spec.bg[1]} />
		</linearGradient>
		<filter id="blur-{uid}" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="10" /></filter>
	</defs>
	<rect width={W} height={H} fill="url(#bg-{uid})" />
	{#each spec.shapes as s, i (i)}
		{#if s.kind === 'orb'}
			<circle cx={s.cx} cy={s.cy} r={s.r} fill={s.fill} opacity={s.opacity} filter="url(#blur-{uid})" />
		{:else if s.kind === 'ridge'}
			<path d={s.d} fill={s.fill} opacity={s.opacity} />
		{:else}
			<rect x="0" y={s.y} width={W} height={s.h} fill={s.fill} opacity={s.opacity} />
		{/if}
	{/each}
</svg>

<style>
	svg {
		display: block;
		width: 100%;
		height: 100%;
	}
</style>
