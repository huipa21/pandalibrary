<script lang="ts">
	import Icon, { type IconName } from '#lib/bookview/Icon.svelte';
	import { coverCloth, coverThumbnailUrl } from '#lib/bookview/cover.js';

	let {
		id,
		href,
		name,
		icon,
		mode = 'grid',
		covers = []
	}: {
		id: number;
		href: string;
		name: string;
		icon: IconName;
		mode?: 'grid' | 'list';
		covers?: readonly string[];
	} = $props();

	const MOSAIC_LIMIT = 9;
	const cloth = $derived(coverCloth(id));
	const mosaic = $derived(covers.slice(0, MOSAIC_LIMIT));
	const cellWidth = $derived(
		mosaic.length === 1 ? '100%' : mosaic.length <= 4 ? '46%' : '31%'
	);
	const board = $derived(
		`background: linear-gradient(180deg, rgb(255 255 255 / 10%), rgb(0 0 0 / 16%)), ${cloth.board}; color: ${cloth.plate};`
	);
	const spine = $derived(`background: ${cloth.spine}; box-shadow: 1px 0 rgb(255 255 255 / 16%);`);
	const frame = $derived(`border-color: color-mix(in srgb, ${cloth.frame} 45%, transparent);`);
</script>

<a
	{href}
	aria-label={name}
	class={[
		'group block rounded-md focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-emerald-800',
		mode === 'grid' && 'book-tile-lift',
		mode === 'list' && 'size-20 shrink-0'
	]}
>
	{#if mode === 'grid'}
		<div
			class="relative flex aspect-[2/3] items-center justify-center overflow-hidden rounded-r-xl rounded-l-sm border border-emerald-900/20 shadow-md"
			style={board}
		>
			{#if mosaic.length}
				<div class="relative z-10 flex h-full w-full flex-wrap content-center items-center justify-center gap-[2px] p-[6px]">
					{#each mosaic as cover (cover)}
						<img
							class="aspect-[2/3] min-w-0 rounded-[2px] object-cover shadow-sm"
							style:width={cellWidth}
							src={coverThumbnailUrl(cover)}
							alt=""
							loading="lazy"
							decoding="async"
						/>
					{/each}
				</div>
			{:else}
				<span class="cover-texture absolute inset-0" aria-hidden="true"></span>
				<span class="absolute inset-y-0 left-0 w-3" style={spine} aria-hidden="true"></span>
				<span class="pointer-events-none absolute inset-[5%] rounded-[1px] border" style={frame} aria-hidden="true"></span>
				<Icon name={icon} class="relative z-10 size-12 shrink-0" />
			{/if}
		</div>
	{:else}
		<div
			class="relative flex size-full items-center justify-center overflow-hidden rounded-r-lg rounded-l-sm border border-emerald-900/20 shadow-sm"
			style={board}
		>
			{#if mosaic.length}
				<div class={['relative z-10 grid size-full gap-px', mosaic.length === 1 ? 'grid-cols-1' : 'grid-cols-2']}>
					{#each mosaic.slice(0, 4) as cover (cover)}
						<img class="size-full min-h-0 min-w-0 object-cover" src={coverThumbnailUrl(cover)} alt="" loading="lazy" decoding="async" />
					{/each}
				</div>
			{:else}
				<span class="absolute inset-y-0 left-0 w-2" style={spine} aria-hidden="true"></span>
				<Icon name={icon} class="relative z-10 size-8 shrink-0" />
			{/if}
		</div>
	{/if}
</a>

<style>
	.cover-texture {
		background-image: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 128 128'%3E%3Cfilter id='n'%3E%3CfeTurbulence type='fractalNoise' baseFrequency='.85' numOctaves='3' stitchTiles='stitch'/%3E%3C/filter%3E%3Crect width='100%25' height='100%25' filter='url(%23n)'/%3E%3C/svg%3E");
		background-size: 128px 128px;
		mix-blend-mode: multiply;
		opacity: 0.18;
	}
</style>
