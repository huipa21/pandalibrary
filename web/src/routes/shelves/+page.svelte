<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { CursorPager } from '#lib/paging/CursorPager.svelte.js';
	import { requestErrorKind } from '#lib/paging/errors.js';
	import { translate } from '#lib/paging/translate.js';
	import { listShelves } from '#lib/shelves/api.js';
	import { shelfErrorKey } from '#lib/shelves/form.js';
	import type { Shelf } from '#lib/shelves/types.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import CollectionCover from '#lib/shelves/CollectionCover.svelte';
	import ShelfCreateDialog from '#lib/shelves/ShelfCreateDialog.svelte';
	import { entityIcon } from '#lib/navigation-icons.js';
	import { bookGridStyle } from '#lib/catalog/book-display.svelte.js';
	import { viewMode, setViewMode } from '#lib/catalog/view-mode.svelte.js';
	import ViewToggle from '#lib/catalog/ViewToggle.svelte';

	const pager = new CursorPager<Shelf>();
	let created = $state<Shelf | null>(null);
	let createOpen = $state(false);

	onMount(() => {
		void pager.reset((cursor, signal) => listShelves({ cursor, signal }));
		const refresh = (event: Event) => {
			const detail = event instanceof CustomEvent ? event.detail as { createdShelf?: Shelf } | null : null;
			created = detail?.createdShelf ?? null;
			void pager.reload();
		};
		window.addEventListener('pandalibrary-shelves-changed', refresh);
		return () => {
			window.removeEventListener('pandalibrary-shelves-changed', refresh);
			pager.dispose();
		};
	});
</script>

<svelte:head>
	<title>{m['ux1.shelves.more']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="card min-w-0 space-y-5 p-4 sm:p-6" aria-labelledby="shelves-heading">
	<h1 id="shelves-heading" class="sr-only">{m['ux1.shelves.more']()}</h1>
	<div class="flex flex-wrap items-center justify-between gap-4">
		<button
			type="button"
			class="button-primary inline-flex items-center gap-2 rounded-md px-4 py-2 text-sm font-medium"
			aria-haspopup="dialog"
			onclick={() => { createOpen = true; }}
		>
			<Icon name="plus" class="size-4 shrink-0" />
			{m['ux1.shelves.create']()}
		</button>
		<ViewToggle view={viewMode.mode} onchange={(next) => setViewMode(next)} />
	</div>

	{#if created}
		<AppMessage kind="success">
			<p class="min-w-0 flex-1">
				{m['shelves.create.success']()}
				<a class="ml-1 inline-flex items-center gap-2 font-medium underline underline-offset-4 focus-visible:outline-2" href={`/shelves/${created.id}?manage=1`}><Icon name={entityIcon(created.icon, `collection:${created.id}`)} class="size-4 shrink-0" />{created.name}</a>
			</p>
		</AppMessage>
	{/if}

	<div class="space-y-4" aria-busy={pager.status === 'loading'}>
		{#if pager.status === 'error'}
			<AppMessage kind="error" inline message={translate(shelfErrorKey(pager.error, 'load'))}
				action={{ label: m['shelves.retry'](), onclick: () => pager.retry() }} />
		{:else if pager.status !== 'ready'}
			<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['shelves.loading']()}</p>
		{:else if pager.empty}
			<div class="space-y-2 rounded-md border border-slate-200 bg-slate-50 p-4 text-slate-600">
				<p>{m['shelves.empty']()}</p>
				<p>{m['ux1.shelves.create_help']()}</p>
			</div>
		{:else}
			<ul class={viewMode.mode === 'grid' ? 'book-grid book-grid-configurable' : 'space-y-3'} style={bookGridStyle()}>
				{#each pager.items as shelf (shelf.id)}
					<li class={viewMode.mode === 'grid' ? 'min-w-0 space-y-3' : 'flex items-center gap-4 rounded-lg border border-slate-200 bg-slate-50 p-3 sm:p-4'}>
						<CollectionCover
							id={shelf.id}
							href={`/shelves/${shelf.id}`}
							name={shelf.name}
							icon={entityIcon(shelf.icon, `collection:${shelf.id}`)}
							mode={viewMode.mode}
							covers={shelf.preview_cover_urls ?? []}
						/>
						<div class={viewMode.mode === 'grid' ? 'min-w-0' : 'min-w-0 flex-1'}>
							<h2 class="font-semibold break-words">
								{shelf.name}
							</h2>
							<p class="text-sm text-slate-600">{m['catalog.library.book_count']({ count: shelf.visible_book_count })}</p>
							{#if shelf.description}
								<p class="mt-3 line-clamp-3 text-sm whitespace-pre-wrap text-slate-600">{shelf.description}</p>
							{/if}
						</div>
					</li>
				{/each}
			</ul>
			{#if pager.moreError}
				<AppMessage kind="error">
					<p class="min-w-0 flex-1">{translate(shelfErrorKey(pager.moreError, 'more_shelves'))}</p>
					{#if requestErrorKind(pager.moreError) === 'invalid'}
						<button class="shrink-0 rounded-sm underline underline-offset-4 focus-visible:outline-2" onclick={() => pager.reload()}>{m['shelves.books.restart']()}</button>
					{:else}
						<button class="shrink-0 rounded-sm underline underline-offset-4 focus-visible:outline-2" onclick={() => pager.loadMore()}>{m['shelves.retry']()}</button>
					{/if}
				</AppMessage>
			{/if}
			{#if pager.hasMore}
				<button
					class="button-primary rounded-md px-4 py-2 font-medium disabled:opacity-60"
					disabled={pager.loadingMore}
					onclick={() => pager.loadMore()}
				>{pager.loadingMore ? m['shelves.loading_more']() : m['shelves.load_more']()}</button>
			{:else}
				<p class="text-center text-sm text-slate-500" role="status">{m['shelves.end']()}</p>
			{/if}
		{/if}
	</div>
</section>

<ShelfCreateDialog open={createOpen} onclose={() => { createOpen = false; }} />
