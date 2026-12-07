<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { onDestroy, tick, untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import * as m from '#lib/paraglide/messages.js';
	import { CursorPager } from '#lib/paging/CursorPager.svelte.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { translate } from '#lib/paging/translate.js';
	import { requestErrorKind } from '#lib/paging/errors.js';
	import { normalizeSearchInput, queryTooLong, SEARCH_QUERY_PARAM, searchBooks, searchErrorKey } from '#lib/search/api.js';
	import { bookGridStyle } from '#lib/catalog/book-display.svelte.js';
	import { viewMode } from '#lib/catalog/view-mode.svelte.js';
	import SearchResultCard from '#lib/search/SearchResultCard.svelte';
	import type { SearchResult } from '#lib/search/types.js';

	const pager = new CursorPager<SearchResult>();
	const query = $derived(normalizeSearchInput(page.url.searchParams.get(SEARCH_QUERY_PARAM)));
	const tooLong = $derived(queryTooLong(query));
	$effect(() => {
		const current = query;
		const rejected = tooLong;
		untrack(() => {
			void pager.reset(current && !rejected ? (cursor, signal) => searchBooks(current, { cursor, signal }) : null);
		});
	});

	onDestroy(() => pager.dispose());

	async function restart() {
		await goto('/search');
		await tick();
		document.getElementById('app-search')?.focus();
	}

	const errorRestarts = $derived(requestErrorKind(pager.error) === 'invalid');
	const moreErrorRestarts = $derived(requestErrorKind(pager.moreError) === 'invalid');
</script>

<svelte:head>
	<title>{query ? `${query} · ${m['search.title']()}` : m['search.title']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="card min-w-0 space-y-4 p-4 sm:p-6" aria-labelledby="search-heading">
	<h1 id="search-heading" class="sr-only">{m['search.title']()}</h1>

	{#if tooLong}
		<p id="search-validation" class="text-sm text-red-700" role="alert">{m['search.too_long']()}</p>
	{:else if !query}
		<p class="text-slate-600">{m['search.prompt']()}</p>
	{:else}
		<header class="flex flex-wrap items-center justify-between gap-4 border-b border-slate-200 pb-4">
			<h2 id="search-results-heading" class="text-xl font-semibold break-words">{m['search.results_heading']({ query })}</h2>
		</header>
		<section class="space-y-4" aria-labelledby="search-results-heading" aria-busy={pager.status === 'loading'}>
			{#if pager.status === 'error'}
				<AppMessage kind="error" inline message={translate(searchErrorKey(pager.error))}
					action={errorRestarts
						? { label: m['search.restart'](), onclick: restart }
						: { label: m['search.retry'](), onclick: () => pager.retry() }} />
			{:else if pager.status === 'loading' || pager.status === 'idle'}
				<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['search.loading']()}</p>
			{:else if pager.empty}
				<p class="rounded-lg bg-slate-50 px-4 py-3 text-slate-600" role="status">{m['search.empty']({ query })}</p>
			{:else}
				<ol
					class={viewMode.mode === 'grid' ? 'book-grid book-grid-configurable' : 'space-y-3'}
					style={bookGridStyle()}
				>
					{#each pager.items as result (result.id)}
						<SearchResultCard {result} mode={viewMode.mode} />
					{/each}
				</ol>
				{#if pager.moreError}
					<AppMessage kind="error" inline message={translate(searchErrorKey(pager.moreError))}
						action={moreErrorRestarts
							? { label: m['search.restart'](), onclick: () => pager.reload() }
							: { label: m['search.retry'](), onclick: () => pager.loadMore() }} />
				{/if}
				{#if pager.hasMore}
					<button
						class="button-primary rounded-md px-4 py-2 font-medium disabled:opacity-60"
						disabled={pager.loadingMore}
						onclick={() => pager.loadMore()}
					>{pager.loadingMore ? m['search.loading_more']() : m['search.load_more']()}</button>
				{:else}
					<p class="text-center text-sm text-slate-500" role="status">{m['search.end']()}</p>
				{/if}
			{/if}
		</section>
	{/if}
</section>
