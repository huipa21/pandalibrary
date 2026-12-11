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
	import Icon from '#lib/bookview/Icon.svelte';

	let { pathname }: { pathname: string } = $props();
	let libraries = $state<Library[]>([]);
	let loading = $state(true);
	let libraryError = $state('');
	let refreshVersion = $state(0);
	/** The sidebar only exposes the two system libraries, not a paginated library list. */
	const libraryRows = $derived(
		[
			libraries.find((library) => library.personal !== true),
			libraries.find((library) => library.personal === true)
		].filter((library): library is Library => library !== undefined)
	);
	const currentLibraryID = $derived(
		Number(/^\/library\/([1-9]\d*)\/?$/.exec(pathname)?.[1]) || undefined
	);
	/** Collections is a single destination that owns every collection page. */
	const onCollections = $derived((() => {
		const path = deLocalizeHref(pathname).replace(/\/+$/, '') || '/';
		return path === '/shelves' || path.startsWith('/shelves/');
	})());

	$effect(() => {
		refreshVersion;
		const controller = new AbortController();
		let active = true;
		loading = true;
		libraryError = '';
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
		}).finally(() => { if (active) loading = false; });
		return () => { active = false; controller.abort(); };
	});

	onMount(() => {
		const refresh = () => { refreshVersion += 1; };
		const events = ['pandalibrary-libraries-changed', BOOKS_CHANGED_EVENT];
		for (const event of events) window.addEventListener(event, refresh);
		return () => {
			for (const event of events) window.removeEventListener(event, refresh);
		};
	});
</script>

<div class="space-y-0.5" data-slot="sidebar-shelves">
	{#if libraryError}
		<AppMessage kind="error" inline class="mb-1" message={libraryError}
			action={{ label: m['ux1.shelves.retry'](), onclick: () => { refreshVersion += 1; } }} />
	{:else if loading}
		<p use:showLoadingAfterDelay class="px-3 text-sm text-[color:var(--shell-muted)]" role="status">{m['catalog.loading']()}</p>
	{:else}
		<ul class="space-y-0.5" data-slot="sidebar-libraries">
			{#each libraryRows as library (library.id)}
				<li>
					<a class="shell-link" href={`/library/${library.id}`} aria-current={currentLibraryID === library.id ? 'page' : undefined}>
						<Icon name={library.personal === true ? 'lock' : 'globe'} class="size-4.5 shrink-0" />
						<span class="min-w-0 flex-1 truncate">{libraryDisplayName(library)}</span>
						<span class="shell-count-quiet">{library.visible_book_count}</span>
					</a>
				</li>
			{/each}
		</ul>
	{/if}
	<ul class="space-y-0.5" data-slot="sidebar-collections">
		<li>
			<a class="shell-link" href="/shelves" aria-current={onCollections ? 'page' : undefined}>
				<Icon name="list-tree" class="size-4.5 shrink-0" />
				<span class="min-w-0 flex-1 truncate">{m['organize.collections']()}</span>
			</a>
		</li>
	</ul>
</div>
