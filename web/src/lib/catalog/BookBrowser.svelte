<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import { onMount, tick, type Snippet } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import * as m from '#lib/paraglide/messages.js';
	import { catalogErrorMessage } from './errors.js';
	import { listAllEntities, listBooks, type BulkBookOutcome } from './api.js';
	import { controlIconClass, iconControlClass } from './filter-styles.js';
	import { allowsCatalogFilters, bookFiltersFromSearch, bookPageOptions, hasNextPage, readingStatuses, selectedSort, setCatalogFilter } from './query.js';
	import { catalogFilterChips, type CatalogFilterChip } from './filters.js';
	import { readStatusLabel } from '#lib/bookview/user-book.js';
	import type { Book, BookFilters, BookSort, BulkAction, CatalogEntity, EntityKind, LibraryBookPermissions } from './types.js';
	import BookCard from './BookCard.svelte';
	import BulkBookActions from './BulkBookActions.svelte';
	import CatalogFilters from './CatalogFilters.svelte';
	import CatalogSort from './CatalogSort.svelte';
	import ViewToggle from './ViewToggle.svelte';
	import BookDisplayPresets from './BookDisplayPresets.svelte';
	import { bookGridStyle } from './book-display.svelte.js';
	import { setViewMode, viewMode } from './view-mode.svelte.js';
	import { rememberBrowseContext } from '#lib/bookview/browse-context.js';
	import { BOOKS_CHANGED_EVENT } from '#lib/catalog/events.js';
	import { requestErrorKind } from '#lib/paging/errors.js';
	import { getSessionViewer } from '#lib/shelves/api.js';
	import { isAdministrator } from '#lib/shelves/form.js';
	import Icon from '#lib/bookview/Icon.svelte';

	let {
		scope,
		showHeading = true,
		rememberSettings = false,
		fetchBooks = listBooks,
		bookErrorMessage,
		bookActions,
		refreshKey = 0,
		selectionEnabled = false,
		bulkShelf,
		bulkCopy,
		showCoverSize = false,
		permissions,
		includeHidden = false,
		showReadingStatus = false,
		toolbarActions,
		toolbarTrailingActions,
		subheader
	}: {
		scope: BookFilters;
		showHeading?: boolean;
		rememberSettings?: boolean;
		fetchBooks?: typeof listBooks;
		bookErrorMessage?: (cause: unknown, more: boolean) => string;
		bookActions?: Snippet<[Book]>;
		refreshKey?: number;
		/** Offers multi-select; the effective permission comes from `permissions` or the viewer role. */
		selectionEnabled?: boolean;
		/** Collection context: id is used for bulk move/remove; canManage reflects the viewer's collection permission. */
		bulkShelf?: { id: number; canManage: boolean };
		/** Restricts library-scope Copy: 'none' hides it, 'submit' renders the review-submission copy. */
		bulkCopy?: 'none' | 'submit';
		/** Shows the one-button cover-size cycle control. */
		showCoverSize?: boolean;
		/** Parent-resolved library permissions; omitted for admin/system pages that keep the viewer fallback. */
		permissions?: LibraryBookPermissions;
		/** Requests hidden personal-shelf books and appends the detail query to book links. */
		includeHidden?: boolean;
		/** Shows the viewer's reading-status multi-select; only library pages offer it. */
		showReadingStatus?: boolean;
		/** Extra toolbar controls, rendered before the selection toggle and inline bulk actions. */
		toolbarActions?: Snippet;
		/** Controls pinned after the inline bulk actions, e.g. the private-shelf eye. */
		toolbarTrailingActions?: Snippet;
		/** Optional line rendered directly below the toolbar, for collection context. */
		subheader?: Snippet;
	} = $props();
	const filtersKey = 'pandalibrary.books.filters';
	const settingKeys = ['author_id', 'series_id', 'tag_id', 'sort'] as const;
	let settingsReady = $state(false);
	let books = $state<Book[]>([]);
	let nextCursor = $state<string | null>(null);
	let loading = $state(true);
	let loadingMore = $state(false);
	let error = $state('');
	let moreError = $state('');
	let staleMore = $state(false);
	let optionsError = $state('');
	let optionsLoading = $state(false);
	let authors = $state<CatalogEntity[]>([]);
	let series = $state<CatalogEntity[]>([]);
	let tags = $state<CatalogEntity[]>([]);
	let reloadVersion = $state(0);
	let requestVersion = 0;
	let adminCanManage = $state(false);
	let selectionToggle = $state<HTMLButtonElement | null>(null);
	let selecting = $state(false);
	let selectedIDs = $state<number[]>([]);
	let bulkError = $state('');
	const fallbackManage = $derived(bulkShelf ? bulkShelf.canManage : adminCanManage);
	const canSelect = $derived(selectionEnabled && (permissions ? permissions.canSelect : fallbackManage));
	const canCopy = $derived(bulkCopy === 'none' ? false : permissions ? permissions.canCopy : fallbackManage);
	const copyIntent = $derived<'copy' | 'submit'>(bulkCopy === 'submit' ? 'submit' : 'copy');
	const canDelete = $derived(permissions ? permissions.canDelete : bulkShelf ? false : adminCanManage);
	const canArchive = $derived(!bulkShelf && !permissions && adminCanManage);
	const canRemove = $derived(bulkShelf?.canManage ?? false);
	const canHide = $derived(permissions?.canHide ?? false);
	const detailQuery = $derived(includeHidden ? '?include_hidden=1' : '');
	const selectedBooks = $derived(books.filter((book) => selectedIDs.includes(book.id)));
	const showBulkBar = $derived(selecting && selectedBooks.length > 0);
	const selectedAuthor = $derived(page.url.searchParams.get('author_id') ?? '');
	const selectedSeries = $derived(page.url.searchParams.get('series_id') ?? '');
	const selectedTag = $derived(page.url.searchParams.get('tag_id') ?? '');
	const selectedReadingStatuses = $derived(readingStatuses(page.url.searchParams.get('reading_status')));
	const sort = $derived(
		selectedSort(
			page.url.searchParams,
			bookFiltersFromSearch(scope, page.url.searchParams).series_id
		)
	);
	const hasSeriesFilter = $derived(
		bookFiltersFromSearch(scope, page.url.searchParams).series_id !== undefined
	);

	const filterable = $derived(allowsCatalogFilters(scope));
	const activeFilterChips = $derived(
		filterable
			? catalogFilterChips({
					authors,
					series,
					tags,
					author: selectedAuthor,
					seriesFilter: selectedSeries,
					tag: selectedTag,
					statuses: selectedReadingStatuses
				})
			: []
	);

	function chipLabel(chip: CatalogFilterChip): string {
		const prefix = chip.key === 'author_id'
			? m['catalog.books.author_filter']()
			: chip.key === 'series_id'
				? m['catalog.books.series_filter']()
				: chip.key === 'tag_id'
					? m['catalog.books.tag_filter']()
					: m['catalog.books.status_filter']();
		const value = chip.key === 'reading_status' ? readStatusLabel(chip.status) : chip.name;
		return `${prefix}: ${value}`;
	}

	function removeFilterChip(chip: CatalogFilterChip) {
		void changeQuery(chip.key, chip.key === 'reading_status' ? chip.next : '');
	}

	onMount(() => {
		if (filterable) void loadFilterOptions();
		if (selectionEnabled && !bulkShelf && !permissions) void loadSelectionAccess();
		void restoreSettings();
		const changed = () => { reloadVersion += 1; };
		window.addEventListener(BOOKS_CHANGED_EVENT, changed);
		return () => {
			window.removeEventListener(BOOKS_CHANGED_EVENT, changed);
		};
	});

	async function loadSelectionAccess() {
		try {
			adminCanManage = isAdministrator(await getSessionViewer());
		} catch (cause) {
			console.error('Could not determine whether bulk book actions are available', cause);
		}
	}

	$effect(() => {
		if (!selectionEnabled) {
			selecting = false;
			selectedIDs = [];
		}
	});

	async function restoreSettings() {
		try {
			if (rememberSettings) {
				const savedFilters = localStorage.getItem(filtersKey);
				if (savedFilters && !settingKeys.some((key) => page.url.searchParams.has(key))) {
					const params = new URLSearchParams(page.url.searchParams.toString());
					const saved = new URLSearchParams(savedFilters);
					for (const key of settingKeys) {
						const value = saved.get(key);
						if (value) params.set(key, value);
					}
					if (params.toString() !== page.url.searchParams.toString()) {
						await goto(`${page.url.pathname}?${params}`, { replaceState: true });
					}
				}
			}
		} catch {
		} finally {
			settingsReady = true;
		}
	}

	$effect(() => {
		if (!rememberSettings || !settingsReady || page.url.pathname !== '/books') return;
		const params = new URLSearchParams();
		for (const key of settingKeys) {
			const value = page.url.searchParams.get(key);
			if (value) params.set(key, value);
		}
		try {
			// View mode is global now; only the filter selection is /books-scoped.
			localStorage.setItem(filtersKey, params.toString());
		} catch {
		}
	});

	$effect(() => { if (!loading && !error) rememberBrowseContext({ ids: books.map((book) => book.id), label: document.querySelector('main h1')?.textContent?.trim() || m['catalog.books.title'](), href: `${page.url.pathname}${page.url.search}` }); });

	$effect(() => {
		if (!settingsReady) return;
		const search = page.url.searchParams.toString();
		const currentScope = scope;
		const refresh = reloadVersion;
		refreshKey;
		includeHidden;
		const fetch = fetchBooks;
		void loadFirstPage(search, currentScope, refresh, fetch);
	});

	function browseError(cause: unknown, more: boolean): string {
		return bookErrorMessage?.(cause, more) ?? catalogErrorMessage(cause, {
			api: m['catalog.error.api'](),
			connection: m['catalog.error.connection'](),
			notFound: m['catalog.error.not_found']()
		});
	}

	async function loadFilterOptions() {
		optionsLoading = true;
		optionsError = '';
		try {
			[authors, series, tags] = await Promise.all([
				listAllEntities('authors'),
				listAllEntities('series'),
				listAllEntities('tags')
			]);
		} catch (cause) {
			optionsError = catalogErrorMessage(cause, {
				api: m['catalog.error.api'](),
				connection: m['catalog.error.connection'](),
				notFound: m['catalog.error.not_found']()
			});
		} finally {
			optionsLoading = false;
		}
	}

	async function loadFirstPage(search: string, filters: BookFilters, _refresh: number, fetch: typeof listBooks) {
		const request = ++requestVersion;
		books = [];
		nextCursor = null;
		loading = true;
		loadingMore = false;
		error = '';
		moreError = '';
		staleMore = false;
		try {
			const params = new URLSearchParams(search);
			const effectiveFilters = withHidden(bookFiltersFromSearch(filters, params));
			const effectiveSort: BookSort = selectedSort(params, effectiveFilters.series_id);
			const result = await fetch(effectiveFilters, effectiveSort);
			if (request !== requestVersion) return;
			books = result.items;
			selectedIDs = selectedIDs.filter((id) => result.items.some((book) => book.id === id));
			nextCursor = result.next_cursor;
		} catch (cause) {
			if (request !== requestVersion) return;
			error = browseError(cause, false);
		} finally {
			if (request === requestVersion) loading = false;
		}
	}

	function withHidden(filters: BookFilters): BookFilters {
		return includeHidden ? { ...filters, include_hidden: true } : filters;
	}

	async function loadMore() {
		if (!nextCursor || loadingMore) return;
		const request = requestVersion;
		const cursor = nextCursor;
		loadingMore = true;
		moreError = '';
		staleMore = false;
		try {
			const params = new URLSearchParams(page.url.searchParams.toString());
			const effectiveFilters = withHidden(bookFiltersFromSearch(scope, params));
			const effectiveSort = selectedSort(params, effectiveFilters.series_id);
			const result = await fetchBooks(effectiveFilters, effectiveSort, bookPageOptions(cursor));
			if (request !== requestVersion) return;
			books = [...books, ...result.items];
			nextCursor = result.next_cursor;
		} catch (cause) {
			if (request !== requestVersion) return;
			moreError = browseError(cause, true);
			staleMore = requestErrorKind(cause) === 'invalid';
		} finally {
			if (request === requestVersion) loadingMore = false;
		}
	}

	async function changeQuery(key: 'author_id' | 'series_id' | 'tag_id' | 'reading_status' | 'sort', value: string) {
		clearBulkError();
		const params = setCatalogFilter(
			new URLSearchParams(page.url.searchParams.toString()),
			key,
			value
		);
		const query = params.toString();
		const href = `${page.url.pathname}${query ? `?${query}` : ''}`;
		try {
			await goto(href, { replaceState: true });
		} catch {
			error = m['catalog.error.navigation']();
		}
	}

	async function clearFilters() {
		clearBulkError();
		const params = new URLSearchParams(page.url.searchParams.toString());
		for (const key of [...settingKeys, 'reading_status', 'cursor']) params.delete(key);
		const query = params.toString();
		try {
			await goto(`${page.url.pathname}${query ? `?${query}` : ''}`, { replaceState: true });
		} catch {
			error = m['catalog.error.navigation']();
		}
	}

	function clearBulkError() {
		bulkError = '';
	}

	function toggleSelectionMode() {
		selecting = !selecting;
		if (!selecting) selectedIDs = [];
		clearBulkError();
	}

	function toggleBook(bookID: number, selected: boolean) {
		selectedIDs = selected
			? [...new Set([...selectedIDs, bookID])]
			: selectedIDs.filter((id) => id !== bookID);
		clearBulkError();
	}

	async function exitSelection() {
		selecting = false;
		selectedIDs = [];
		clearBulkError();
		await tick();
		selectionToggle?.focus();
	}

	async function finishBulk(action: BulkAction, outcome: BulkBookOutcome) {
		const succeeded = new Set(outcome.succeeded);
		selectedIDs = selectedIDs.filter((id) => !succeeded.has(id));
		const succeededCount = outcome.succeeded.length;
		const failed = outcome.failed.length;

		if (action === 'copy-library' || action === 'delete-library') {
			if (failed > 0) {
				bulkError = action === 'copy-library'
					? copyIntent === 'submit'
						? m['catalog.selection.submit_partial']({ moved: succeededCount, failed })
						: m['catalog.selection.copy_partial']({ moved: succeededCount, failed })
					: m['catalog.selection.delete_partial']({ deleted: succeededCount, failed });
			} else {
				clearBulkError();
				pushToast({
					kind: 'success',
					message: action === 'copy-library'
						? copyIntent === 'submit'
							? m['catalog.selection.submit_success']({ count: succeededCount })
							: m['catalog.selection.copy_success']({ count: succeededCount })
						: m['catalog.selection.delete_success']({ count: succeededCount })
				});
			}
		} else if (action === 'hide') {
			if (succeededCount > 0) books = books.filter((book) => !succeeded.has(book.id));
			if (failed > 0) {
				bulkError = m['catalog.selection.hide_partial']({ hidden: succeededCount, failed });
			} else {
				clearBulkError();
				pushToast({ kind: 'success', message: m['catalog.selection.hide_success']({ count: succeededCount }) });
			}
		} else if (action === 'archive-library') {
			if (succeededCount > 0) books = books.filter((book) => !succeeded.has(book.id));
			if (failed > 0) {
				bulkError = m['catalog.selection.archive_partial']({ archived: succeededCount, failed });
			} else {
				clearBulkError();
				pushToast({ kind: 'success', message: m['catalog.selection.archive_success']({ count: succeededCount }) });
			}
		} else {
			if (failed === 0) {
				if (succeededCount > 0) reloadVersion += 1;
			} else if (succeededCount > 0) {
				books = books.filter((book) => !succeeded.has(book.id));
			}
			if (failed > 0) {
				bulkError = action === 'move-collection'
					? m['shelves.bulk.move_partial']({ moved: succeededCount, failed })
					: m['shelves.bulk.remove_partial']({ removed: succeededCount, failed });
			} else {
				clearBulkError();
				pushToast({
					kind: 'success',
					message: action === 'move-collection'
						? m['shelves.bulk.move_success']({ count: succeededCount })
						: m['shelves.bulk.remove_success']({ count: succeededCount })
				});
			}
		}

		if (selectedIDs.length === 0) {
			await tick();
			await tick();
			selectionToggle?.focus();
		}
	}
</script>

<section class="space-y-5" aria-labelledby="book-results-heading">
	<div class="flex flex-wrap items-end gap-4" class:justify-between={showHeading}>
		<h2 id="book-results-heading" class={showHeading ? 'text-xl font-semibold' : 'sr-only'}>{m['catalog.books.title']()}</h2>
		<div class="min-w-0">
			<div class="flex flex-wrap items-center gap-3" data-testid="catalog-toolbar-row">
				{#if filterable}
					<div class="flex min-w-0 flex-wrap items-center gap-2" role="group" aria-label={m['catalog.books.filter_group']()}>
						<CatalogFilters
							{authors}
							seriesOptions={series}
							{tags}
							author={selectedAuthor}
							seriesFilter={selectedSeries}
							tag={selectedTag}
							statuses={selectedReadingStatuses}
							showStatus={showReadingStatus}
							activeCount={activeFilterChips.length}
							{optionsLoading}
							{optionsError}
							onchange={(key, value) => changeQuery(key, value)}
						/>
					</div>
				{/if}
				<CatalogSort {sort} {hasSeriesFilter} onchange={(value) => changeQuery('sort', value)} />
				<div class="ml-auto flex min-w-0 flex-wrap items-center gap-3">
					<ViewToggle view={viewMode.mode} onchange={(next) => setViewMode(next)} />
					{#if showCoverSize && viewMode.mode === 'grid'}<BookDisplayPresets />{/if}
					{@render toolbarActions?.()}
					{#if selectionEnabled && canSelect}
						<button
							bind:this={selectionToggle}
							type="button"
							class={iconControlClass}
							aria-label={selecting ? m['catalog.books.exit_multi_select']() : m['catalog.books.multi_select']()}
							title={selecting ? m['catalog.books.exit_multi_select']() : m['catalog.books.multi_select']()}
							aria-pressed={selecting}
							onclick={toggleSelectionMode}
						>
							<Icon name="check" class={controlIconClass} />
						</button>
					{/if}
					{#if showBulkBar}
						<BulkBookActions
							selected={selectedBooks}
							excludeLibraryId={bulkShelf ? undefined : scope.library_id}
							shelfID={bulkShelf?.id}
							disabled={loading || loadingMore}
							{canCopy}
							canMove={fallbackManage}
							{canDelete}
							{canArchive}
							{canRemove}
							{canHide}
							{copyIntent}
							onexit={exitSelection}
							onfinished={finishBulk}
						/>
					{/if}
					{@render toolbarTrailingActions?.()}
				</div>
			</div>
			{#if activeFilterChips.length}
				<ul class="mt-2 flex min-w-0 flex-wrap items-center gap-1.5" aria-label={m['catalog.books.active_filters']()}>
					<li>
						<button
							type="button"
							class={iconControlClass}
							aria-label={m['catalog.books.clear_all_filters']()}
							title={m['catalog.books.clear_all_filters']()}
							data-testid="clear-all-filters"
							onclick={clearFilters}
						>
							<Icon name="x" class={controlIconClass} />
						</button>
					</li>
					{#each activeFilterChips as chip (`${chip.key}:${chip.key === 'reading_status' ? chip.status : chip.name}`)}
						<li>
							<button
								type="button"
								class="inline-flex max-w-64 items-center gap-1 rounded-full border border-slate-300 bg-slate-50 py-1 ps-2.5 pe-2 text-xs font-medium text-slate-700 hover:border-slate-400 hover:text-slate-900"
								aria-label={m['catalog.books.remove_filter']({ label: chipLabel(chip) })}
								onclick={() => removeFilterChip(chip)}
							>
								<span class="truncate">{chipLabel(chip)}</span>
								<Icon name="x" class="size-3.5 shrink-0" />
							</button>
						</li>
					{/each}
				</ul>
			{/if}
		</div>
	</div>

	{#if subheader}
		<div class="min-w-0">{@render subheader()}</div>
	{/if}

	{#if bulkError}
		<AppMessage kind="error" message={bulkError} />
	{/if}

	{#if optionsLoading}
		<p use:showLoadingAfterDelay class="text-sm text-slate-600" role="status">{m['catalog.books.loading_filters']()}</p>
	{:else if optionsError}
		<AppMessage kind="error" inline message={optionsError} action={{ label: m['catalog.retry'](), onclick: loadFilterOptions }} />
	{/if}

	{#if error}
		<AppMessage kind="error" inline message={error} action={{ label: m['catalog.retry'](), onclick: () => (reloadVersion += 1) }} />
	{:else if loading}
		<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['catalog.loading']()}</p>
	{:else if books.length === 0}
		<p class="rounded-md border border-slate-200 bg-slate-50 p-4 text-slate-600">{m['catalog.books.empty']()}</p>
	{:else}
		<ul class={viewMode.mode === 'grid' ? 'book-grid book-grid-configurable' : 'space-y-3'} style={bookGridStyle()}>
			{#each books as book (book.id)}
				{#snippet actions()}{@render bookActions?.(book)}{/snippet}
				<BookCard
					{book}
					mode={viewMode.mode}
					actions={bookActions ? actions : undefined}
					selectable={selecting}
					selected={selectedIDs.includes(book.id)}
					selectionLabel={m['catalog.books.select']({ title: book.title })}
					{detailQuery}
					onselect={(selected) => toggleBook(book.id, selected)}
				/>
			{/each}
		</ul>
		{#if moreError}
			<AppMessage kind="error" inline message={moreError}
				action={{ label: m['catalog.retry'](), onclick: () => staleMore ? (reloadVersion += 1) : loadMore() }} />
		{/if}
		{#if hasNextPage(nextCursor)}
			<button
				class="button-primary rounded-md px-4 py-2 font-medium disabled:opacity-60"
				disabled={loadingMore}
				onclick={loadMore}
			>{loadingMore ? m['catalog.books.loading_more']() : m['catalog.books.load_more']()}</button>
		{:else}
			<p class="text-center text-sm text-slate-500" role="status">{m['catalog.books.end']()}</p>
		{/if}
	{/if}
</section>
