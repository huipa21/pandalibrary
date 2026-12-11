<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { onMount, tick, untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import * as m from '#lib/paraglide/messages.js';
	import { requestNotesExport, saveBlob } from '#lib/notes/export.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import { confirmAction } from '#lib/shell/confirmation.js';
	import type { BookFile } from '#lib/catalog/types.js';
	import { isPdfLocator, type Highlight } from '#lib/reader/types.js';
	import { deleteAnnotationRows } from '#lib/reader/annotations-delete.js';
	import { getBookContext } from '../book-context.svelte.js';
	import { BOOK_STATE_CHANGED_EVENT, notifyBookStateChanged, type BookStateChangedDetail } from '../events.js';
	import HighlightList from '../highlights/HighlightList.svelte';
	import HighlightsSidebar from '../highlights/HighlightsSidebar.svelte';
	import HighlightsToolbar from '../highlights/HighlightsToolbar.svelte';
	import { loadHighlights } from '../highlights/book-state.js';
	import {
		buildMarks,
		chapterKey,
		colorCounts,
		filterMarks,
		groupByChapter,
		markStats,
		parseMarkSort,
		sortMarks,
		type AnnotationType,
		type Mark,
		type MarkSort
	} from '../highlights/highlights-model.js';
	import { derivePdfChapterTitles, titleForPage, type SectionTitles } from '../highlights/pdf-sections.js';

	const COMPACT_KEY = 'pandalibrary.bookview.highlights.compact';
	const context = getBookContext();
	const locale = $derived(getLocale());

	let highlights = $state<Highlight[]>([]);
	let status = $state<'loading' | 'ready' | 'error'>('loading');
	let colors = $state<ReadonlySet<string>>(new Set());
	let types = $state<ReadonlySet<AnnotationType>>(new Set());
	let compact = $state(false);
	let compactLoaded = $state(false);
	let online = $state(true);
	let exporting = $state(false);
	let exportError = $state('');
	let selectedIds = $state<string[]>([]);
	let deleting = $state(false);
	let deleteError = $state('');
	let now = $state(new Date());
	let sectionTitles = $state<Record<number, SectionTitles>>({});
	let requestVersion = 0;

	const bookId = $derived(context.bookId);
	const book = $derived(context.book);
	const files = $derived(book?.files ?? []);
	const query = $derived((page.url.searchParams.get('q') ?? '').trim());
	const sort = $derived(parseMarkSort(page.url.searchParams.get('sort')));
	const untitled = $derived(m['bv9.untitled']());

	/** Chapter name for a mark stored without one, read from the PDF outline of its file. */
	const sectionResolver = (mark: Mark): string | null => {
		const titles = mark.book_file_id === null ? undefined : sectionTitles[mark.book_file_id];
		if (!titles || !isPdfLocator(mark.locator)) return null;
		return titleForPage(titles, mark.locator.page);
	};

	const marks = $derived(buildMarks(highlights));
	const readingOrder = $derived(sortMarks(marks, 'reading'));
	const allChapters = $derived(groupByChapter(readingOrder, untitled, sectionResolver));
	const chapterIds = $derived(new Map(allChapters.map((group, index) => [chapterKey(group), `highlights-chapter-${index}`])));
	const stats = $derived(markStats(marks, now, files, [], sectionResolver));
	const total = $derived(marks.length);
	const colorOptions = $derived(colorCounts(marks));
	const visible = $derived(sortMarks(filterMarks(marks, { query, colors, types }), sort));
	const shown = $derived(visible.length);
	const groups = $derived(groupByChapter(visible, untitled, sectionResolver));
	const filtered = $derived(query !== '' || colors.size > 0 || types.size > 0);
	const offline = $derived(context.offline || !online);
	const selectedMarks = $derived(visible.filter((mark) => selectedIds.includes(mark.id)));
	const hasSelection = $derived(selectedMarks.length > 0);
	const allSelected = $derived(visible.length > 0 && selectedMarks.length === visible.length);

	async function load(quiet = false) {
		const id = bookId;
		const currentBook = book;
		if (id === null || !currentBook) return;
		const version = ++requestVersion;
		if (!quiet) status = 'loading';
		try {
			const rows = await loadHighlights(id, context.offline);
			if (version !== requestVersion) return;
			highlights = rows.filter((row) => row.book_id === id);
			now = new Date();
			status = 'ready';
		} catch (cause) {
			if (version !== requestVersion) return;
			console.error('Could not load book annotations', cause);
			// A failed background refresh keeps the list that is already shown.
			if (!quiet || status !== 'ready') status = 'error';
		}
	}

	// A filter or refresh that hides selected annotations drops them from the selection too, so a
	// bulk delete never reaches a row the reader cannot see.
	$effect(() => {
		const ids = new Set(visible.map((mark) => mark.id));
		if (selectedIds.some((id) => !ids.has(id))) selectedIds = selectedIds.filter((id) => ids.has(id));
	});

	function toggleSelected(id: string, checked: boolean) {
		selectedIds = checked ? [...selectedIds, id] : selectedIds.filter((value) => value !== id);
	}

	function toggleAllSelected() {
		selectedIds = allSelected ? [] : visible.map((mark) => mark.id);
	}

	function clearSelection() {
		selectedIds = [];
	}

	async function removeSelected() {
		if (bookId === null || !hasSelection || deleting) return;
		const targets = selectedMarks;
		const count = targets.length;
		if (!await confirmAction(m['bv9.delete_confirm']({ count }))) return;
		// A multi-page PDF comment is several rows sharing one group; delete every part with it.
		const ids = [...new Set(targets.flatMap((mark) => (mark.rows ?? [mark]).map((row) => row.id)))];
		const previousHighlights = highlights;
		const previousSelection = selectedIds;
		const removed = new Set(ids);
		deleting = true;
		deleteError = '';
		highlights = highlights.filter((row) => !removed.has(row.id));
		selectedIds = [];
		try {
			await deleteAnnotationRows(ids);
			pushToast({ kind: 'success', message: m['bv9.deleted']({ count }) });
			notifyBookStateChanged(bookId);
		} catch (cause) {
			console.error('Could not move annotations to Trash', cause);
			highlights = previousHighlights;
			selectedIds = previousSelection;
			deleteError = m['bv9.delete_error']();
		} finally {
			deleting = false;
		}
	}

	$effect(() => {
		void bookId;
		void book;
		untrack(() => void load());
	});

	/** PDF files whose visible marks have no chapter yet and whose outline is still unknown. */
	function pdfSectionTargets(
		id: number | null,
		marks: readonly Mark[],
		bookFiles: readonly BookFile[],
		resolved: Record<number, SectionTitles>
	): BookFile[] {
		if (id === null) return [];
		const pending = new Set<number>();
		for (const mark of marks) {
			if (mark.chapter?.trim()) continue;
			if (mark.book_file_id === null || resolved[mark.book_file_id]) continue;
			if (!isPdfLocator(mark.locator)) continue;
			pending.add(mark.book_file_id);
		}
		return bookFiles.filter((file) => pending.has(file.id) && file.format.toLowerCase() === 'pdf');
	}

	// Legacy PDF highlights carry no chapter; label them from the outline, one file at a
	// time. A failed or empty outline leaves them in the untitled section.
	$effect(() => {
		const id = bookId;
		const allMarks = marks;
		const bookFiles = files;
		const targets = untrack(() => pdfSectionTargets(id, allMarks, bookFiles, sectionTitles));
		if (id === null || targets.length === 0) return;
		const controller = new AbortController();
		void (async () => {
			for (const file of targets) {
				const titles = await derivePdfChapterTitles(id, file, { signal: controller.signal });
				if (controller.signal.aborted) return;
				sectionTitles = { ...sectionTitles, [file.id]: titles };
			}
		})();
		return () => controller.abort();
	});

	onMount(() => {
		try {
			compact = localStorage.getItem(COMPACT_KEY) === '1';
		} catch {
			compact = false;
		}
		compactLoaded = true;
		online = navigator.onLine;
		// A bookmarked `/highlights?kind=…` URL still carries a parameter this tab no longer reads.
		if (page.url.searchParams.has('kind')) void updateUrl({ kind: null });
		const onState = (event: Event) => {
			const detail = (event as CustomEvent<BookStateChangedDetail | null>).detail;
			if (detail?.bookId === bookId) void load(true);
		};
		const onFocus = () => void load(true);
		const onConnection = () => {
			online = navigator.onLine;
			void load(true);
		};
		window.addEventListener(BOOK_STATE_CHANGED_EVENT, onState);
		window.addEventListener('focus', onFocus);
		window.addEventListener('online', onConnection);
		window.addEventListener('offline', onConnection);
		return () => {
			window.removeEventListener(BOOK_STATE_CHANGED_EVENT, onState);
			window.removeEventListener('focus', onFocus);
			window.removeEventListener('online', onConnection);
			window.removeEventListener('offline', onConnection);
		};
	});

	$effect(() => {
		const value = compact;
		if (!compactLoaded) return;
		try {
			localStorage.setItem(COMPACT_KEY, value ? '1' : '0');
		} catch {
			// Storage can be unavailable; the toggle still applies to this visit.
		}
	});

	async function updateUrl(changes: Record<string, string | null>) {
		const url = new URL(page.url.href);
		for (const [key, value] of Object.entries(changes)) {
			if (value) url.searchParams.set(key, value);
			else url.searchParams.delete(key);
		}
		if (url.href === page.url.href) return;
		await goto(`${url.pathname}${url.search}${url.hash}`, { replace: true, reset: false });
	}

	function setQuery(next: string) {
		void updateUrl({ q: next || null });
	}

	function setSort(next: MarkSort) {
		void updateUrl({ sort: next === 'reading' ? null : next });
	}

	function toggleColor(color: string) {
		const next = new Set(colors);
		if (next.has(color)) next.delete(color);
		else next.add(color);
		colors = next;
	}

	function toggleType(type: AnnotationType) {
		const next = new Set(types);
		if (next.has(type)) next.delete(type);
		else next.add(type);
		types = next;
	}

	async function clearFilters() {
		colors = new Set();
		types = new Set();
		await updateUrl({ q: null });
	}

	async function jumpToChapter(key: string) {
		const id = chapterIds.get(key);
		if (!id) return;
		if (!groups.some((group) => chapterKey(group) === key)) {
			await clearFilters();
			await tick();
		}
		const target = document.getElementById(id);
		if (!target) return;
		const smooth = !window.matchMedia('(prefers-reduced-motion: reduce)').matches;
		target.scrollIntoView({ behavior: smooth ? 'smooth' : 'auto', block: 'start' });
		target.focus({ preventScroll: true });
	}

	async function exportHighlights() {
		if (bookId === null || exporting || offline) return;
		exporting = true;
		exportError = '';
		try {
			const result = await requestNotesExport([bookId]);
			saveBlob(result.blob, result.filename);
			pushToast({ kind: 'success', message: m['bv9.export_done']({ filename: result.filename }) });
		} catch (cause) {
			console.error('Could not export highlights', cause);
			exportError = m['bv9.export_failed']();
		} finally {
			exporting = false;
		}
	}
</script>

{#if book && bookId !== null}
	<section aria-labelledby="highlights-heading" class="space-y-4">
		<h1 id="highlights-heading" class="sr-only">{m['bv9.heading']({ title: book.title })}</h1>

		{#if status === 'loading'}
			<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['bv9.loading']()}</p>
		{:else if status === 'error'}
			<AppMessage kind="error" inline message={m['bv9.error']()}
				action={{ label: m['bv9.retry'](), onclick: () => load() }} />
		{:else if total === 0}
			<p class="rounded-2xl border border-dashed border-slate-300 bg-white p-8 text-center text-slate-600" role="status">{m['bv9.empty']()}</p>
		{:else}
			<div class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_18rem] lg:items-start">
				<div class="lg:order-2">
					<HighlightsSidebar
						{stats}
						chapters={allChapters}
						{colors}
						onToggleColor={toggleColor}
						onJump={jumpToChapter}
						{locale}
					/>
				</div>
				<div class="min-w-0 space-y-4 lg:order-1">
					<HighlightsToolbar
						{query}
						onQuery={setQuery}
						{sort}
						onSort={setSort}
						{colorOptions}
						{colors}
						onToggleColor={toggleColor}
						{types}
						onToggleType={toggleType}
						bind:compact
						{offline}
						{exporting}
						onExport={exportHighlights}
						{allSelected}
						anySelected={hasSelection}
						selectableCount={visible.length}
						selectedCount={selectedMarks.length}
						{deleting}
						onToggleAll={toggleAllSelected}
						onClearSelection={clearSelection}
						onDeleteSelected={removeSelected}
					/>
					{#if exportError}
						<AppMessage kind="error" message={exportError} />
					{/if}
					{#if deleteError}
						<AppMessage kind="error" message={deleteError} />
					{/if}
					{#if filtered}
						<p class="text-sm text-slate-600" role="status">{m['bv9.showing']({ shown, total })}</p>
					{/if}
					{#if shown === 0}
						<div class="space-y-3 rounded-2xl border border-dashed border-slate-300 bg-white p-8 text-center text-slate-600">
							<p>{m['bv9.no_match']()}</p>
							<button
								type="button"
								class="rounded-md border border-slate-300 px-3 py-1.5 text-sm font-medium text-slate-800 hover:bg-slate-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900"
								onclick={clearFilters}
							>
								{m['bv9.clear_filters']()}
							</button>
						</div>
					{:else if visible.length > 0}
						<div class="card px-4 py-5 sm:px-6">
							<HighlightList {groups} {chapterIds} {bookId} {files} {query} {compact} {locale}
								{selectedIds} onselect={toggleSelected} />
						</div>
					{/if}
				</div>
			</div>
		{/if}
	</section>
{/if}
