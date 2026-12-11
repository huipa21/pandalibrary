<script lang="ts">
	import type { Component } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { getPdfReaderContext } from '../context.js';
	import Sidebar from '../../frame/ReaderSidebar.svelte';
	import SearchPanel from '../../SearchPanel.svelte';
	import type { SidebarTab } from './sidebar-state.svelte.js';

	let { ready, hidden = false }: { ready: boolean; hidden?: boolean } = $props();
	const ctx = getPdfReaderContext();
	const controller = ctx.controller;
	const loaders: Record<Exclude<SidebarTab, 'search'>, () => Promise<{ default: Component<any> }>> = {
		toc: () => import('./toc/TocTab.svelte'),
		pages: () => import('./pages/PagesTab.svelte'),
		annotations: () => import('./annotations/AnnotationsTab.svelte'),
		bookmarks: () => import('./bookmarks/BookmarksTab.svelte'),
		words: () => import('./words/WordsPanel.svelte')
	};
	const count = $derived(
		controller.highlights.filter((row) => row.book_file_id === controller.file?.id).length
	);

	function failed(error: unknown) {
		console.error('Could not load the sidebar tab', error);
		return m['reader.error.render']();
	}
</script>

<Sidebar sidebar={ctx.sidebar} {count} {hidden}>
	{#snippet children(tab)}
		{#if ready}
			{#if tab === 'search'}
				<SearchPanel engine={ctx.engine} />
			{:else}
				{#await loaders[tab]() then module}
					<module.default {controller} />
				{:catch error}
					<p class="pv-sidebar-placeholder" role="alert">{failed(error)}</p>
				{/await}
			{/if}
		{/if}
	{/snippet}
</Sidebar>
