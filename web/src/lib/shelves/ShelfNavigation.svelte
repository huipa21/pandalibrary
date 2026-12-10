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
	import { BOOKHEAP_CHANGED_EVENT } from '#lib/bookheap/events.js';
	import LibraryActionsMenu from '#lib/libraries/LibraryActionsMenu.svelte';
	import { selectedLibrary } from '#lib/libraries/context.js';
	import { libraryDisplayName } from '#lib/libraries/display-name.js';
	import { translate } from '#lib/paging/translate.js';
	import { listAllShelves } from './api.js';
	import { shelfErrorKey } from './form.js';
	import ShelfActionsMenu from './ShelfActionsMenu.svelte';
	import type { Shelf } from './types.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import { entityIcon } from '#lib/navigation-icons.js';

	/** Sidebar groups stay compact; the catalog pages carry the full list. */
	const PREVIEW_LIMIT = 4;

	let { pathname, role }: { pathname: string; role: string } = $props();
	let libraries = $state<Library[]>([]);
	let shelves = $state<Shelf[]>([]);
	let librariesOpen = $state(true);
	let collectionsOpen = $state(true);
	let loading = $state(true);
	let libraryError = $state('');
	let collectionError = $state('');
	let refreshVersion = $state(0);
	const visibleLibraries = $derived(libraries.slice(0, PREVIEW_LIMIT));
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
		const events = [
			'pandalibrary-shelves-changed',
			'pandalibrary-libraries-changed',
			BOOKS_CHANGED_EVENT,
			BOOKHEAP_CHANGED_EVENT
		];
		for (const event of events) window.addEventListener(event, refresh);
		return () => {
			for (const event of events) window.removeEventListener(event, refresh);
		};
	});
</script>

<section class="shell-section" aria-labelledby="sidebar-libraries-heading" data-slot="sidebar-libraries">
	<div class="flex items-center justify-between gap-2 pr-1">
		<h2 id="sidebar-libraries-heading" class="shell-heading min-w-0 flex-1">
			<button type="button" class="flex w-full items-center gap-1 text-left" aria-expanded={librariesOpen} aria-controls="sidebar-library-list" onclick={() => { librariesOpen = !librariesOpen; }}>
				<span class="min-w-0 truncate">{m['organize.libraries']()}</span>
				<span class="flex shrink-0 transition-transform" style:transform={librariesOpen ? undefined : 'rotate(-90deg)'}><Icon name="chevron-down" class="size-3.5" /></span>
			</button>
		</h2>
		<LibraryActionsMenu {role} />
	</div>
	<div id="sidebar-library-list" hidden={!librariesOpen}>
		{#if libraryError}
			<AppMessage kind="error" inline class="mt-1" message={libraryError}
				action={{ label: m['ux1.shelves.retry'](), onclick: () => { refreshVersion += 1; } }} />
		{:else if loading}
			<p use:showLoadingAfterDelay class="mt-1 px-3 text-sm text-[color:var(--shell-muted)]" role="status">{m['catalog.loading']()}</p>
		{:else if libraries.length}
			<ul class="mt-1 space-y-0.5">
				{#each visibleLibraries as library (library.id)}
					<li>
						<a class="shell-link" href={`/library/${library.id}`} aria-current={currentLibraryID === library.id ? 'page' : undefined}>
							<Icon name={entityIcon(library.icon, `library:${library.id}`)} class="size-4 shrink-0" />
							<span class="min-w-0 flex-1 truncate">{libraryDisplayName(library)}</span>
							<span class="shell-count-quiet">{library.visible_book_count}</span>
						</a>
					</li>
				{/each}
				{#if libraries.length > PREVIEW_LIMIT}
					<li>
						<a class="shell-link text-[color:var(--shell-muted)]" href="/libraries">
							<Icon name="chevron-right" class="size-4 shrink-0" />
							{m['organize.view_all']()}
						</a>
					</li>
				{/if}
			</ul>
		{:else}
			<p class="mt-1 px-3 text-sm text-[color:var(--shell-muted)]">{m['organize.library_empty']()}</p>
		{/if}
	</div>
</section>

<section class="shell-section" aria-labelledby="sidebar-shelves-heading" data-slot="sidebar-shelves">
	<div class="flex items-center justify-between gap-2 pr-1">
		<h2 id="sidebar-shelves-heading" class="shell-heading min-w-0 flex-1">
			<button type="button" class="flex w-full items-center gap-1 text-left" aria-expanded={collectionsOpen} aria-controls="sidebar-collection-list" onclick={() => { collectionsOpen = !collectionsOpen; }}>
				<span class="min-w-0 truncate">{m['organize.collections']()}</span>
				<span class="flex shrink-0 transition-transform" style:transform={collectionsOpen ? undefined : 'rotate(-90deg)'}><Icon name="chevron-down" class="size-3.5" /></span>
			</button>
		</h2>
		<ShelfActionsMenu {pathname} {role} />
	</div>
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
				{#if shelves.length > PREVIEW_LIMIT}
					<li>
						<a class="shell-link text-[color:var(--shell-muted)]" href="/shelves">
							<Icon name="chevron-right" class="size-4 shrink-0" />
							{m['organize.view_all']()}
						</a>
					</li>
				{/if}
			</ul>
		{:else}
			<p class="mt-1 px-3 text-sm text-[color:var(--shell-muted)]">{m['organize.collection_empty']()}</p>
		{/if}
	</div>
</section>
