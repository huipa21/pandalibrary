<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import type { ReadStatus } from '#lib/bookview/user-book.js';
	import { controlButtonClass, controlIconClass, filterControlClass } from './filter-styles.js';
	import ReadingStatusFilter from './ReadingStatusFilter.svelte';
	import type { CatalogFilterKey } from './filters.js';
	import type { CatalogEntity } from './types.js';

	let {
		authors,
		seriesOptions,
		tags,
		author,
		seriesFilter,
		tag,
		statuses,
		showStatus = false,
		activeCount,
		optionsLoading = false,
		optionsError = '',
		onchange
	}: {
		authors: readonly CatalogEntity[];
		seriesOptions: readonly CatalogEntity[];
		tags: readonly CatalogEntity[];
		author: string;
		seriesFilter: string;
		tag: string;
		statuses: readonly ReadStatus[];
		/** Library pages only: the status filter reads the viewer's own reading data. */
		showStatus?: boolean;
		activeCount: number;
		optionsLoading?: boolean;
		optionsError?: string;
		onchange: (key: CatalogFilterKey, value: string) => void;
	} = $props();

	const panelId = $props.id();
	const disabled = $derived(optionsLoading || Boolean(optionsError));
	let open = $state(false);
	let trigger = $state<HTMLButtonElement | null>(null);
	let panel = $state<HTMLDivElement | null>(null);

	function close(restoreFocus: boolean) {
		open = false;
		if (restoreFocus) trigger?.focus();
	}

	$effect(() => {
		if (!open) return;
		const onPointer = (event: PointerEvent) => {
			const target = event.target as Node | null;
			if (target && !panel?.contains(target) && !trigger?.contains(target)) close(false);
		};
		const onKey = (event: KeyboardEvent) => {
			if (event.key !== 'Escape') return;
			event.preventDefault();
			close(true);
		};
		window.addEventListener('pointerdown', onPointer);
		window.addEventListener('keydown', onKey);
		return () => {
			window.removeEventListener('pointerdown', onPointer);
			window.removeEventListener('keydown', onKey);
		};
	});
</script>

<div class="relative">
	<button
		bind:this={trigger}
		type="button"
		class={controlButtonClass}
		data-active={activeCount > 0 ? '' : undefined}
		aria-expanded={open}
		aria-controls={panelId}
		aria-label={activeCount > 0 ? m['catalog.books.filters_active']({ count: activeCount }) : m['catalog.books.filters']()}
		onclick={() => (open = !open)}
	>
		<Icon name="sliders" class={controlIconClass} />
		<span>{m['catalog.books.filters']()}</span>
		{#if activeCount > 0}
			<span
				aria-hidden="true"
				class="min-w-5 rounded-full bg-[var(--shell-active)] px-1.5 text-center text-xs font-semibold text-white tabular-nums"
			>{activeCount}</span>
		{/if}
		<span aria-hidden="true" class="transition-transform" class:rotate-180={open}>
			<Icon name="chevron-down" class="size-3.5 shrink-0" />
		</span>
	</button>
	{#if open}
		<div
			bind:this={panel}
			id={panelId}
			class="absolute left-0 z-30 mt-2 grid max-h-[min(32rem,80dvh)] w-80 max-w-[calc(100vw-2rem)] gap-3 overflow-y-auto rounded-lg border border-slate-200 bg-white p-4 shadow-lg"
			role="group"
			aria-label={m['catalog.books.filters']()}
		>
			<label class="grid gap-1 text-sm font-medium" for="filter-author">
				<span>{m['catalog.books.author_filter']()}</span>
				<select
					id="filter-author"
					class="{filterControlClass} w-full"
					{disabled}
					value={author}
					onchange={(event) => onchange('author_id', event.currentTarget.value)}
				>
					<option value="">{m['catalog.books.all_authors']()}</option>
					{#each authors as item (item.id)}
						<option value={String(item.id)}>{item.name}</option>
					{/each}
				</select>
			</label>
			<label class="grid gap-1 text-sm font-medium" for="filter-series">
				<span>{m['catalog.books.series_filter']()}</span>
				<select
					id="filter-series"
					class="{filterControlClass} w-full"
					{disabled}
					value={seriesFilter}
					onchange={(event) => onchange('series_id', event.currentTarget.value)}
				>
					<option value="">{m['catalog.books.all_series']()}</option>
					{#each seriesOptions as item (item.id)}
						<option value={String(item.id)}>{item.name}</option>
					{/each}
				</select>
			</label>
			<label class="grid gap-1 text-sm font-medium" for="filter-tag">
				<span>{m['catalog.books.tag_filter']()}</span>
				<select
					id="filter-tag"
					class="{filterControlClass} w-full"
					{disabled}
					value={tag}
					onchange={(event) => onchange('tag_id', event.currentTarget.value)}
				>
					<option value="">{m['catalog.books.all_tags']()}</option>
					{#each tags as item (item.id)}
						<option value={String(item.id)}>{item.name}</option>
					{/each}
				</select>
			</label>
			{#if showStatus}
				<ReadingStatusFilter selected={statuses} onchange={(value) => onchange('reading_status', value)} />
			{/if}
		</div>
	{/if}
</div>
