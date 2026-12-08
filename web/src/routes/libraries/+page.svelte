<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import * as m from '#lib/paraglide/messages.js';
	import { catalogErrorMessage } from '#lib/catalog/errors.js';
	import { listLibraries } from '#lib/catalog/api.js';
	import { BOOKS_CHANGED_EVENT } from '#lib/catalog/events.js';
	import { hasNextPage } from '#lib/catalog/query.js';
	import { BOOKHEAP_CHANGED_EVENT } from '#lib/bookheap/events.js';
	import type { Library } from '#lib/catalog/types.js';
	import { getSessionViewer } from '#lib/shelves/api.js';
	import { isAdministrator } from '#lib/shelves/form.js';
	import EntityManagementCover from '#lib/EntityManagementCover.svelte';
	import { entityIcon } from '#lib/navigation-icons.js';
	import LibraryCreateDialog from '#lib/libraries/LibraryCreateDialog.svelte';
	import { libraryDisplayName } from '#lib/libraries/display-name.js';
	import { bookGridStyle } from '#lib/catalog/book-display.svelte.js';
	import { viewMode, setViewMode } from '#lib/catalog/view-mode.svelte.js';
	import ViewToggle from '#lib/catalog/ViewToggle.svelte';

	let libraries = $state<Library[]>([]);
	let nextCursor = $state<string | null>(null);
	let loading = $state(true);
	let loadingMore = $state(false);
	let error = $state('');
	let moreError = $state('');
	let isAdmin = $state(false);
	let dialogOpen = $state(false);
	let loadVersion = 0;

	$effect(() => {
		if (isAdmin && page.url.searchParams.get('create') === '1') dialogOpen = true;
	});

	function closeCreate() {
		dialogOpen = false;
		if (page.url.searchParams.get('create') === '1') {
			const url = new URL(page.url.href);
			url.searchParams.delete('create');
			void goto(`${url.pathname}${url.search}`, { replace: true, reset: false });
		}
	}

	onMount(() => {
		void loadLibraries();
		const changed = () => { void loadLibraries(); };
		const events = ['pandalibrary-libraries-changed', BOOKS_CHANGED_EVENT, BOOKHEAP_CHANGED_EVENT];
		for (const event of events) window.addEventListener(event, changed);
		return () => {
			loadVersion++;
			for (const event of events) window.removeEventListener(event, changed);
		};
	});

	async function loadLibraries() {
		const version = ++loadVersion;
		loading = true;
		loadingMore = false;
		error = '';
		moreError = '';
		libraries = [];
		nextCursor = null;
		try {
			const [result, viewer] = await Promise.all([listLibraries(), getSessionViewer()]);
			if (version !== loadVersion) return;
			libraries = result.items;
			nextCursor = result.next_cursor;
			isAdmin = isAdministrator(viewer);
		} catch (cause) {
			if (version !== loadVersion) return;
			error = catalogErrorMessage(cause, {
				api: m['catalog.error.api'](),
				connection: m['catalog.error.connection'](),
				notFound: m['catalog.error.not_found']()
			});
		} finally {
			if (version === loadVersion) loading = false;
		}
	}

	async function loadMore() {
		if (!nextCursor || loadingMore) return;
		const version = loadVersion;
		loadingMore = true;
		moreError = '';
		try {
			const result = await listLibraries({ cursor: nextCursor });
			if (version !== loadVersion) return;
			libraries = [...libraries, ...result.items];
			nextCursor = result.next_cursor;
		} catch (cause) {
			if (version !== loadVersion) return;
			moreError = catalogErrorMessage(cause, {
				api: m['catalog.error.api'](),
				connection: m['catalog.error.connection'](),
				notFound: m['catalog.error.not_found']()
			});
		} finally {
			if (version === loadVersion) loadingMore = false;
		}
	}
</script>

<svelte:head>
	<title>{m['ux1.library.manage']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="card min-w-0 space-y-5 p-4 sm:p-6" aria-labelledby="libraries-heading">
	<h1 id="libraries-heading" class="sr-only">{m['ux1.library.manage']()}</h1>
	<header class="flex flex-wrap items-center justify-between gap-4 border-b border-slate-200 pb-4">
		<h2 class="text-xl font-semibold">{m['ux1.library.manage']()}</h2>
		<ViewToggle view={viewMode.mode} onchange={(next) => setViewMode(next)} />
	</header>
	{#if error}
		<AppMessage kind="error" inline message={error} action={{ label: m['catalog.retry'](), onclick: loadLibraries }} />
	{:else if loading}
		<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['catalog.loading']()}</p>
	{:else if libraries.length === 0}
		<p class="rounded-md border border-slate-200 bg-slate-50 p-4 text-slate-600">{m['catalog.home.empty']()}</p>
	{:else}
		<ul class={viewMode.mode === 'grid' ? 'book-grid book-grid-configurable' : 'space-y-3'} style={bookGridStyle()}>
			{#each libraries as library (library.id)}
				<li class={viewMode.mode === 'grid' ? 'min-w-0 space-y-3' : 'flex items-center gap-4 rounded-lg border border-slate-200 bg-slate-50 p-3 sm:p-4'}>
					<EntityManagementCover
						href={`/libraries/${library.id}`}
						name={libraryDisplayName(library)}
						icon={entityIcon(library.icon, `library:${library.id}`)}
						mode={viewMode.mode}
					/>
					<div class={viewMode.mode === 'grid' ? 'min-w-0' : 'min-w-0 flex-1'}>
						<h2 class="font-semibold break-words">{libraryDisplayName(library)}</h2>
						<p class="text-sm text-slate-600">{m['catalog.library.book_count']({ count: library.visible_book_count })}</p>
						<p class="break-words text-sm text-slate-500">{library.slug}</p>
					</div>
				</li>
			{/each}
		</ul>
		{#if moreError}
			<AppMessage kind="error" inline message={moreError} action={{ label: m['catalog.retry'](), onclick: loadMore }} />
		{/if}
		{#if hasNextPage(nextCursor)}
			<button
				class="button-primary rounded-md px-4 py-2 font-medium disabled:opacity-60"
				disabled={loadingMore}
				onclick={loadMore}
			>{loadingMore ? m['catalog.loading_more']() : m['catalog.load_more']()}</button>
		{:else}
			<p class="text-center text-sm text-slate-500" role="status">{m['catalog.end']()}</p>
		{/if}
	{/if}
</section>

{#if isAdmin}
	<LibraryCreateDialog open={dialogOpen} onclose={closeCreate} />
{/if}
