<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount, untrack } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { archiveBook, deleteBook, hideBook, unhideBook } from '#lib/catalog/api.js';
	import { notifyBooksChanged } from '#lib/catalog/events.js';
	import { readerFormat } from '#lib/reader/types.js';
	import { getSessionViewer } from '#lib/shelves/api.js';
	import { isAdministrator } from '#lib/shelves/form.js';
	import { confirmAction } from '#lib/shell/confirmation.js';
	import { currentAccount, offlineStatus } from '#lib/sync/client.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import BookCover from '../BookCover.svelte';
	import Icon from '../Icon.svelte';
	import { getBookContext } from '../book-context.svelte.js';
	import { readBookOrigin } from '../book-origin.js';
	import { BOOK_STATE_CHANGED_EVENT, type BookStateChangedDetail } from '../events.js';
	import { detailsVisibleIdentifiers } from '../identifiers.js';
	import { readTarget } from '../read.js';
	import MoveBookButton from '../details/MoveBookButton.svelte';
	import DetailsHero from '../details/DetailsHero.svelte';
	import DetailsPanel from '../details/DetailsPanel.svelte';
	import EditionsCard from '../details/EditionsCard.svelte';
	import FavoriteButton from '../details/FavoriteButton.svelte';
	import OverviewCard from '../details/OverviewCard.svelte';
	import RelatedBooks from '../details/RelatedBooks.svelte';
	import ReviewsCard from '../details/ReviewsCard.svelte';
	import { createBookShelves } from '../details/book-shelves.svelte.js';
	import { loadCachedDetailsState, loadDetailsState, loadRelated, type DetailsState, type RelatedBooks as RelatedBookLists } from '../details/details-data.js';
	import ShelfPopover from '../ShelfPopover.svelte';

	const context = getBookContext();
	const book = $derived(context.book);
	const bookId = $derived(book?.id ?? null);
	const offline = $derived(context.offline || !$offlineStatus.online);
	const visibleIdentifiers = $derived(detailsVisibleIdentifiers(book?.identifiers ?? []));
	const shelves = createBookShelves(() => bookId);
	let details = $state<DetailsState | null>(null);
	let detailsLoading = $state(true);
	let detailsError = $state('');
	let detailsRevision = $state(0);
	let detailsBookId: number | null = null;
	let related = $state<RelatedBookLists | null>(null);
	let relatedError = $state('');
	let relatedRevision = $state(0);
	let readBusy = $state(false);
	let readError = $state('');
	let deleteBusy = $state(false);
	let deleteError = $state('');
	let archiveBusy = $state(false);
	let archiveError = $state('');
	let canArchive = $state(false);
	let hideBusy = $state(false);
	let hideError = $state('');
	const detailsReady = $derived(details !== null && !detailsLoading && !detailsError);
	const unavailable = $derived(book?.unavailable === true);
	const readable = $derived((book?.files.some((file) => readerFormat(file.format) !== null) ?? false) && !unavailable);

	$effect(() => {
		bookId;
		readError = '';
		deleteError = '';
		archiveError = '';
		hideError = '';
	});

	onMount(() => {
		let active = true;
		void getSessionViewer().then(
			(viewer) => { if (active) canArchive = isAdministrator(viewer); },
			() => { if (active) canArchive = false; }
		);
		return () => { active = false; };
	});

	$effect(() => {
		const id = bookId;
		const isOffline = offline;
		detailsRevision;
		if (id === null) return;
		const controller = new AbortController();
		if (detailsBookId !== id) {
			details = null;
			detailsBookId = id;
		}
		detailsLoading = true;
		detailsError = '';
		let fresh = false;
		if (!isOffline) {
			void loadCachedDetailsState(id).then((cached) => {
				if (controller.signal.aborted || fresh || !cached) return;
				details = cached;
				detailsLoading = false;
			});
		}
		void loadDetailsState(id, controller.signal, isOffline).then(
			(state) => {
				if (controller.signal.aborted) return;
				fresh = true;
				details = state;
				detailsLoading = false;
			},
			(cause: unknown) => {
				if (controller.signal.aborted) return;
				console.error('Could not load book reading details', cause);
				detailsError = m['bv6.state_error']();
				detailsLoading = false;
			}
		);
		return () => controller.abort();
	});

	$effect(() => {
		const id = bookId;
		const isOffline = offline;
		relatedRevision;
		const current = untrack(() => context.book);
		related = null;
		relatedError = '';
		if (id === null || isOffline || !current || current.id !== id) return;
		const controller = new AbortController();
		void loadRelated(current, controller.signal).then(
			(value) => {
				if (!controller.signal.aborted) related = value;
			},
			(cause: unknown) => {
				if (controller.signal.aborted) return;
				console.error('Could not load related books', cause);
				relatedError = m['bv6.related_error']();
			}
		);
		return () => controller.abort();
	});

	$effect(() => {
		const id = bookId;
		const changed = (event: Event) => {
			const detail = (event as CustomEvent<BookStateChangedDetail | null>).detail;
			if (id !== null && detail?.bookId === id) detailsRevision += 1;
		};
		window.addEventListener(BOOK_STATE_CHANGED_EVENT, changed);
		return () => window.removeEventListener(BOOK_STATE_CHANGED_EVENT, changed);
	});

	async function read() {
		if (!book || !readable || readBusy) return;
		const current = $state.snapshot(book);
		readBusy = true;
		readError = '';
		try {
			const target = await readTarget(current, currentAccount());
			if (!target) throw new Error('No readable book file is available.');
			if (bookId !== current.id) return;
			await goto(`/read/${target.bookId}/${target.fileId}`);
		} catch (cause) {
			console.error('Could not open the book for reading', cause);
			if (bookId === current.id) readError = m['bv3.read_failed']();
		} finally {
			readBusy = false;
		}
	}

	async function removeBook() {
		if (!book || offline || book.can_delete !== true || deleteBusy) return;
		const current = $state.snapshot(book);
		if (!await confirmAction(m['bv6.delete_book_confirm']({ title: current.title }))) return;
		deleteBusy = true;
		deleteError = '';
		try {
			await deleteBook(current.id);
			notifyBooksChanged();
			await goto(readBookOrigin()?.href ?? '/');
		} catch (cause) {
			console.error('Could not delete the book', cause);
			if (bookId === current.id) deleteError = m['bv6.delete_book_failure']();
		} finally {
			deleteBusy = false;
		}
	}

	async function archiveCurrent() {
		if (!book || offline || book.visibility !== 'public' || book.can_delete !== true || !canArchive || archiveBusy) return;
		const current = $state.snapshot(book);
		if (!await confirmAction(m['bv6.archive_book_confirm']({ title: current.title }))) return;
		archiveBusy = true;
		archiveError = '';
		try {
			await archiveBook(current.id);
			notifyBooksChanged();
			await goto(readBookOrigin()?.href ?? '/');
		} catch (cause) {
			console.error('Could not archive the book', cause);
			if (bookId === current.id) archiveError = m['bv6.archive_book_failure']();
		} finally {
			archiveBusy = false;
		}
	}

	async function toggleHidden() {
		if (!book || offline || book.can_hide !== true || hideBusy) return;
		const current = $state.snapshot(book);
		const next = current.hidden !== true;
		hideBusy = true;
		hideError = '';
		try {
			if (next) await hideBook(current.id);
			else await unhideBook(current.id);
			if (bookId === current.id) context.book = { ...current, hidden: next };
			pushToast({
				kind: 'success',
				message: next ? m['bv6.hide_success']() : m['bv6.unhide_success']()
			});
			notifyBooksChanged();
			// A hidden book has no visible detail route, so keep the reader on the shelf.
			if (next) await goto(`/library/${current.library_id}`);
		} catch (cause) {
			console.error('Could not change the book hidden state', cause);
			if (bookId === current.id) hideError = m['bv6.hide_failure']();
		} finally {
			hideBusy = false;
		}
	}
</script>

{#if book}
	<article class="min-w-0 space-y-8">
		{#if offline}<p class="text-sm text-slate-500">{m['bv6.offline_read_only']()}</p>{/if}
		{#if detailsError}
			<AppMessage kind="error" inline message={detailsError}
				action={{ label: m['catalog.retry'](), onclick: () => (detailsRevision += 1) }} />
		{/if}

		<div class="grid min-w-0 gap-6 md:grid-cols-[minmax(12rem,18rem)_minmax(0,1fr)] xl:grid-cols-[18rem_minmax(0,1fr)_20rem]">
			<aside class="min-w-0 space-y-3">
				<BookCover id={book.id} title={book.title} subtitle={book.subtitle} series={book.series?.name} authors={book.authors.map((author) => author.name)} coverUrl={context.coverSource} files={book.files} size="lg" badge loading="eager" />
				{#if context.coverError}<AppMessage kind="warning" inline message={context.coverError} />{/if}
				<div class="flex items-center gap-2">
					<button type="button" class="inline-flex w-full min-w-0 items-center justify-center gap-2 rounded-lg bg-emerald-700 px-4 py-2.5 text-sm font-semibold text-white hover:bg-emerald-800 disabled:opacity-60" disabled={!readable || readBusy || unavailable} aria-busy={readBusy} onclick={read}>
						<Icon name="book-open" class="size-4" />
						{details?.progress && details.progress.percentage > 0 ? m['bv6.resume']() : m['bv6.read']()}
					</button>
				</div>
				{#if unavailable}
					<AppMessage kind="warning" inline title={m['catalog.book.unavailable']()} message={m['catalog.book.unavailable_hint']()} />
				{/if}
				{#if readError}<AppMessage kind="error" message={readError} />{/if}
				<div class="flex flex-wrap items-start gap-2">
					{#if !offline}
						{#key book.id}
							<FavoriteButton bookId={book.id} {shelves} />
						{/key}
						<ShelfPopover bookId={book.id} variant="plain-icon" placement="down" memberIds={shelves.memberIds} />
					{/if}
					{#key book.id}
						<MoveBookButton
							{book}
							{offline}
							onMoved={(updated) => {
								context.book = updated;
								if (page.url.searchParams.has('include_hidden')) {
									void goto(`/books/${updated.id}`, { replaceState: true });
								} else {
									void context.reload();
								}
							}}
						/>
					{/key}
					{#if book.can_hide === true && !offline}
						<button
							type="button"
							class="shell-icon-button size-10"
							aria-label={book.hidden ? m['bv6.unhide_book']() : m['bv6.hide_book']()}
							title={book.hidden ? m['bv6.unhide_book']() : m['bv6.hide_book']()}
							disabled={hideBusy}
							aria-busy={hideBusy}
							onclick={() => void toggleHidden()}
							data-testid="hide-book"
						>
							<Icon name={book.hidden ? 'eye' : 'eye-off'} class="size-5 shrink-0" />
						</button>
					{/if}
					{#if canArchive && book.visibility === 'public' && book.can_delete === true && !offline}
						<button
							type="button"
							class="shell-icon-button size-10"
							aria-label={archiveBusy ? m['bv6.archiving_book']() : m['bv6.archive_book']()}
							title={archiveBusy ? m['bv6.archiving_book']() : m['bv6.archive_book']()}
							disabled={archiveBusy}
							aria-busy={archiveBusy}
							onclick={() => void archiveCurrent()}
							data-testid="archive-book"
						>
							<Icon name={archiveBusy ? 'refresh' : 'archive'} class={archiveBusy ? 'size-5 shrink-0 animate-spin motion-reduce:animate-none' : 'size-5 shrink-0'} />
						</button>
					{/if}
					{#if book.can_delete === true && !offline}
						<button
							type="button"
							class="shell-icon-button size-10 text-red-700 disabled:opacity-60"
							aria-label={deleteBusy ? m['bv6.deleting_book']() : m['bv6.delete_book']()}
							title={deleteBusy ? m['bv6.deleting_book']() : m['bv6.delete_book']()}
							disabled={deleteBusy}
							aria-busy={deleteBusy}
							onclick={() => void removeBook()}
						>
							<Icon name={deleteBusy ? 'refresh' : 'trash'} class={deleteBusy ? 'size-5 shrink-0 animate-spin motion-reduce:animate-none' : 'size-5 shrink-0'} />
						</button>
					{/if}
				</div>
				{#if hideError}<AppMessage kind="error" message={hideError} />{/if}
				{#if archiveError}<AppMessage kind="error" message={archiveError} />{/if}
				{#if deleteError}<AppMessage kind="error" message={deleteError} />{/if}
			</aside>

			<div class="min-w-0 space-y-6">
				<DetailsHero {book} details={detailsReady ? details : null} {offline} />
				<OverviewCard description={book.description} />
				{#if !unavailable}
					<ReviewsCard bookId={book.id} {offline} isAdmin={book.can_edit === true} />
				{/if}
			</div>

			<aside class="grid min-w-0 content-start gap-6 md:col-span-2 md:grid-cols-2 xl:col-span-1 xl:grid-cols-1">
				<DetailsPanel {book} {offline} />
				<EditionsCard {book} progress={details?.progress ?? null} />
				{#if visibleIdentifiers.length}
					<section class="min-w-0 space-y-2 card p-5" aria-labelledby="book-identifiers-heading">
						<h2 id="book-identifiers-heading" class="text-xs font-semibold tracking-wider text-slate-500 uppercase">{m['catalog.book.identifiers']()}</h2>
						<ul class="space-y-1 text-sm text-slate-700 [overflow-wrap:anywhere]">
							{#each visibleIdentifiers as identifier (`${identifier.scheme}:${identifier.value}`)}
								<li><span class="font-medium">{identifier.scheme}:</span> {identifier.value}</li>
							{/each}
						</ul>
					</section>
				{/if}
			</aside>
		</div>

		{#if related}<RelatedBooks {related} />{/if}
		{#if relatedError}
			<AppMessage kind="error" inline message={relatedError}
				action={{ label: m['catalog.retry'](), onclick: () => (relatedRevision += 1) }} />
		{/if}
	</article>
{/if}
