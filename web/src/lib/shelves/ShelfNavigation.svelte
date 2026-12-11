<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { onMount, untrack } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { deLocalizeHref } from '#lib/paraglide/runtime.js';
	import { listAllLibraries } from '#lib/catalog/api.js';
	import { catalogErrorMessage } from '#lib/catalog/errors.js';
	import { BOOKS_CHANGED_EVENT } from '#lib/catalog/events.js';
	import type { Library } from '#lib/catalog/types.js';
	import { selectedLibrary } from '#lib/libraries/context.js';
	import { libraryDisplayName } from '#lib/libraries/display-name.js';
	import { translate } from '#lib/paging/translate.js';
	import { listAllShelves } from './api.js';
	import { shelfErrorKey } from './form.js';
	import ShelfCreateDialog from './ShelfCreateDialog.svelte';
	import type { Shelf } from './types.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import { entityIcon } from '#lib/navigation-icons.js';

	/** Sidebar groups stay compact; the catalog pages carry the full list. */
	const PREVIEW_LIMIT = 4;

	let { pathname }: { pathname: string } = $props();
	let libraries = $state<Library[]>([]);
	let shelves = $state<Shelf[]>([]);
	let collectionsOpen = $state(true);
	let createOpen = $state(false);
	let loading = $state(true);
	let libraryError = $state('');
	let collectionError = $state('');
	let refreshVersion = $state(0);
	/** The sidebar only exposes the two system libraries, not a paginated library list. */
	const libraryRows = $derived(
		[
			libraries.find((library) => library.personal !== true),
			libraries.find((library) => library.personal === true)
		].filter((library): library is Library => library !== undefined)
	);
	const visibleShelves = $derived(shelves.slice(0, PREVIEW_LIMIT));
	const currentLibraryID = $derived(
		Number(/^\/library\/([1-9]\d*)\/?$/.exec(pathname)?.[1]) || undefined
	);
	const currentShelfID = $derived(
		Number(/^\/shelves\/([1-9]\d*)\/?$/.exec(deLocalizeHref(pathname))?.[1]) || undefined
	);

	$effect(() => {
		refreshVersion;
		const controller = new AbortController();
		let active = true;
		loading = true;
		libraryError = '';
		collectionError = '';
		void Promise.all([
			listAllLibraries(controller.signal).then((items) => {
				if (!active) return;
				libraries = items;
				untrack(() => {
					const current = items.find((library) => library.id === currentLibraryID);
					if (current) selectedLibrary.set({ id: current.id, name: libraryDisplayName(current) });
				});
			}).catch((cause) => {
				if (active) libraryError = catalogErrorMessage(cause, {
					api: m['catalog.error.api'](), connection: m['catalog.error.connection'](),
					notFound: m['catalog.error.not_found']()
				});
			}),
			listAllShelves(controller.signal).then((items) => {
				if (active) shelves = items.filter((shelf) => !shelf.system_key);
			}).catch((cause) => {
				if (active) collectionError = translate(shelfErrorKey(cause, 'load'));
			})
		]).finally(() => { if (active) loading = false; });
		return () => { active = false; controller.abort(); };
	});

	onMount(() => {
		const refresh = () => { refreshVersion += 1; };
		const events = ['pandalibrary-shelves-changed', 'pandalibrary-libraries-changed', BOOKS_CHANGED_EVENT];
		for (const event of events) window.addEventListener(event, refresh);
		return () => {
			for (const event of events) window.removeEventListener(event, refresh);
		};
	});
</script>

<section class="shell-section" aria-labelledby="sidebar-libraries-heading" data-slot="sidebar-libraries">
	<h2 id="sidebar-libraries-heading" class="shell-heading">{m['organize.libraries']()}</h2>
	{#if libraryError}
		<AppMessage kind="error" inline class="mt-1" message={libraryError}
			action={{ label: m['ux1.shelves.retry'](), onclick: () => { refreshVersion += 1; } }} />
	{:else if loading}
		<p use:showLoadingAfterDelay class="mt-1 px-3 text-sm text-[color:var(--shell-muted)]" role="status">{m['catalog.loading']()}</p>
	{:else if libraryRows.length}
		<ul class="mt-1 space-y-0.5">
			{#each libraryRows as library (library.id)}
				<li>
					<a class="shell-link" href={`/library/${library.id}`} aria-current={currentLibraryID === library.id ? 'page' : undefined}>
						<Icon name={library.personal === true ? 'lock' : 'globe'} class="size-4 shrink-0" />
						<span class="min-w-0 flex-1 truncate">{libraryDisplayName(library)}</span>
						<span class="shell-count-quiet">{library.visible_book_count}</span>
					</a>
				</li>
			{/each}
		</ul>
	{:else}
		<p class="mt-1 px-3 text-sm text-[color:var(--shell-muted)]">{m['organize.library_empty']()}</p>
	{/if}
</section>

<section class="shell-section" aria-labelledby="sidebar-shelves-heading" data-slot="sidebar-shelves">
	<h2 id="sidebar-shelves-heading" class="shell-heading">
		<button type="button" class="flex w-full items-center gap-1 text-left" aria-expanded={collectionsOpen} aria-controls="sidebar-collection-list" onclick={() => { collectionsOpen = !collectionsOpen; }}>
			<span class="min-w-0 truncate">{m['organize.collections']()}</span>
			<span class="flex shrink-0 transition-transform" style:transform={collectionsOpen ? undefined : 'rotate(-90deg)'}><Icon name="chevron-down" class="size-3.5" /></span>
		</button>
	</h2>
	<div id="sidebar-collection-list" hidden={!collectionsOpen}>
		{#if collectionError}
			<AppMessage kind="error" inline class="mt-1" message={collectionError}
				action={{ label: m['ux1.shelves.retry'](), onclick: () => { refreshVersion += 1; } }} />
		{:else if loading}
			<p use:showLoadingAfterDelay class="mt-1 px-3 text-sm text-[color:var(--shell-muted)]" role="status">{m['ux1.shelves.loading']()}</p>
		{:else if shelves.length}
			<ul class="mt-1 space-y-0.5">
				{#each visibleShelves as shelf (shelf.id)}
					<li>
						<a class="shell-link" href={`/shelves/${shelf.id}`} aria-current={currentShelfID === shelf.id ? 'page' : undefined}>
							<Icon name={entityIcon(shelf.icon, `collection:${shelf.id}`)} class="size-4 shrink-0" />
							<span class="min-w-0 flex-1 truncate">{shelf.name}</span>
							<span class="shell-count-quiet" title={m['ux1.shelves.count']({ count: shelf.visible_book_count })}>{shelf.visible_book_count}</span>
						</a>
					</li>
				{/each}
			</ul>
		{:else}
			<p class="mt-1 px-3 text-sm text-[color:var(--shell-muted)]">{m['organize.collection_empty']()}</p>
		{/if}
		<ul class="mt-0.5 space-y-0.5">
			<li>
				<a
					class="shell-link text-[color:var(--shell-muted)]"
					href="/shelves"
					aria-current={deLocalizeHref(pathname).replace(/\/+$/, '') === '/shelves' ? 'page' : undefined}
				>
					<Icon name="list-tree" class="size-4 shrink-0" />
					{m['ux1.shelves.more']()}
				</a>
			</li>
			<li>
				<button
					type="button"
					class="shell-link w-full cursor-pointer text-left text-[color:var(--shell-muted)]"
					aria-haspopup="dialog"
					onclick={() => { createOpen = true; }}
				>
					<Icon name="plus" class="size-4 shrink-0" />
					<span class="min-w-0 flex-1 truncate">{m['ux1.shelves.create']()}</span>
				</button>
			</li>
		</ul>
	</div>
</section>

<ShelfCreateDialog open={createOpen} onclose={() => { createOpen = false; }} />
