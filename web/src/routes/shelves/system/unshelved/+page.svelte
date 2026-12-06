<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { onDestroy, untrack } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { page } from '$app/state';
	import { translate } from '#lib/paging/translate.js';
	import { collectionLibraryID, getSystemShelf, listSystemShelfBooks } from '#lib/shelves/api.js';
	import { shelfErrorKey } from '#lib/shelves/form.js';
	import ShelfDescription from '#lib/shelves/ShelfDescription.svelte';
	import BookBrowser from '#lib/catalog/BookBrowser.svelte';
	import type { PageOptions } from '#lib/catalog/api.js';
	import type { SystemShelf } from '#lib/shelves/types.js';
	import type { BookFilters, BookSort } from '#lib/catalog/types.js';

	const KEY = 'unshelved';

	let shelf = $state<SystemShelf | null>(null);
	let error = $state('');
	let requestVersion = 0;
	let libraryID = $state<number | undefined>(undefined);
	let metadataController: AbortController | null = null;

	const libraryScope = $derived(collectionLibraryID(page.url));
	const browseScope = $derived({ library_id: libraryID });
	const showingDetails = $derived(page.url.searchParams.get('manage') === '1');
	const browseHref = $derived.by(() => {
		const params = new URLSearchParams(page.url.searchParams.toString());
		params.delete('manage');
		const query = params.toString();
		return `${page.url.pathname}${query ? `?${query}` : ''}`;
	});

	$effect(() => {
		const scope = libraryScope;
		untrack(() => void loadShelf(scope));
	});

	onDestroy(() => {
		requestVersion += 1;
		metadataController?.abort();
	});

	async function loadShelf(scope: number | undefined | null) {
		const version = ++requestVersion;
		metadataController?.abort();
		metadataController = new AbortController();
		const signal = metadataController.signal;
		libraryID = scope ?? undefined;
		error = '';
		shelf = null;
		if (scope === null) {
			error = m['shelves.error.invalid']();
			return;
		}
		try {
			const loaded = await getSystemShelf(KEY, { library_id: scope, signal });
			if (version !== requestVersion) return;
			shelf = loaded;
		} catch (cause) {
			if (version !== requestVersion) return;
			error = translate(shelfErrorKey(cause, 'load'));
			console.error('Failed to load the unshelved collection:', cause);
		}
	}

	function fetchBooks(filters: BookFilters, sort: BookSort, options: PageOptions = {}) {
		return listSystemShelfBooks(KEY, { ...filters, ...options, sort });
	}

	function bookErrorMessage(cause: unknown, more: boolean): string {
		return translate(shelfErrorKey(cause, more ? 'more_books' : 'load_books'));
	}
</script>

<svelte:head>
	<title>{m['ux3.shelves.unshelved']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="card min-w-0 space-y-5 p-4 sm:p-6" aria-labelledby="system-shelf-heading">
	<h1 id="system-shelf-heading" class="sr-only">{m['ux3.shelves.unshelved']()}</h1>
	{#if error}
		<AppMessage kind="error" inline message={error}
			action={{ label: m['shelves.retry'](), onclick: () => void loadShelf(collectionLibraryID(page.url)) }} />
	{:else if !shelf}
		<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['shelves.loading']()}</p>
	{:else}
		<header class="flex flex-wrap items-center justify-between gap-4 border-b border-slate-200 pb-4">
			<h2 class="text-xl font-semibold">{m['ux3.shelves.unshelved']()}</h2>
		</header>
		{#if showingDetails || shelf.description}
			<div class="space-y-3">
				{#if showingDetails}
				<a class="inline-block text-sm underline underline-offset-4 focus-visible:outline-2" href={browseHref}>{m['collections.back_to_books']()}</a>
				{/if}
				{#if shelf.description}<ShelfDescription description={shelf.description} />{/if}
			</div>
		{/if}
		<BookBrowser scope={browseScope} showHeading={false} {fetchBooks} {bookErrorMessage} />
	{/if}
</section>
