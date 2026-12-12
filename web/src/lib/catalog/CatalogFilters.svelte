<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import type { ReadStatus } from '#lib/bookview/user-book.js';
	import { controlIconClass, iconControlClass } from './filter-styles.js';
	import FacetCombobox from './FacetCombobox.svelte';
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
		class="{iconControlClass} relative"
		data-active={activeCount > 0 ? '' : undefined}
		aria-expanded={open}
		aria-controls={panelId}
		aria-label={activeCount > 0 ? m['catalog.books.filters_active']({ count: activeCount }) : m['catalog.books.filters']()}
		title={m['catalog.books.filters']()}
		onclick={() => (open = !open)}
	>
		<Icon name="sliders" class={controlIconClass} />
		{#if activeCount > 0}
			<span
				aria-hidden="true"
				class="absolute -top-1.5 -end-1.5 min-w-4 rounded-full bg-[var(--shell-active)] px-1 text-center text-[10px] font-semibold leading-4 text-white tabular-nums"
			>{activeCount}</span>
		{/if}
	</button>
	{#if open}
		<div
			bind:this={panel}
			id={panelId}
			class="absolute left-0 z-30 mt-2 grid max-h-[min(32rem,80dvh)] w-80 max-w-[calc(100vw-2rem)] gap-3 overflow-y-auto rounded-lg border border-slate-200 bg-white p-4 shadow-lg"
			role="group"
			aria-label={m['catalog.books.filters']()}
		>
			<FacetCombobox
				id="filter-author"
				label={m['catalog.books.author_filter']()}
				allLabel={m['catalog.books.all_authors']()}
				value={author}
				options={authors}
				{disabled}
				onselect={(value) => onchange('author_id', value)}
			/>
			<FacetCombobox
				id="filter-series"
				label={m['catalog.books.series_filter']()}
				allLabel={m['catalog.books.all_series']()}
				value={seriesFilter}
				options={seriesOptions}
				{disabled}
				onselect={(value) => onchange('series_id', value)}
			/>
			<FacetCombobox
				id="filter-tag"
				label={m['catalog.books.tag_filter']()}
				allLabel={m['catalog.books.all_tags']()}
				value={tag}
				options={tags}
				{disabled}
				onselect={(value) => onchange('tag_id', value)}
			/>
			{#if showStatus}
				<ReadingStatusFilter selected={statuses} onchange={(value) => onchange('reading_status', value)} />
			{/if}
		</div>
	{/if}
</div>
