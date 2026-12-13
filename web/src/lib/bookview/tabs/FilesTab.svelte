<script lang="ts">
	import { goto } from '$app/navigation';
	import { confirmAction } from '#lib/shell/confirmation.js';
	import { ApiError } from '#lib/api/client.js';
	import { deleteBook, getLibrary } from '#lib/catalog/api.js';
	import { notifyBooksChanged } from '#lib/catalog/events.js';
	import * as m from '#lib/paraglide/messages.js';
	import { getBookState } from '#lib/reader/api.js';
	import type { Progress } from '#lib/reader/types.js';
	import { currentAccount, offlineStatus } from '#lib/sync/client.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import { downloadedBooks, OfflineStorageError, removeBook } from '#lib/sync/db.js';
	import { downloadForOffline } from '#lib/sync/library.js';
	import { readerState } from '#lib/sync/state.js';
	import { libraryDisplayName } from '#lib/libraries/display-name.js';
	import { getBookContext } from '../book-context.svelte.js';
	import { readBookOrigin } from '../book-origin.js';
	import { BOOK_STATE_CHANGED_EVENT, type BookStateChangedDetail } from '../events.js';
	import FileGroupList from '../files/FileGroupList.svelte';
	import FilePanel from '../files/FilePanel.svelte';
	import FilesSummary from '../files/FilesSummary.svelte';
	import { buildFilesModel, type FileItem } from '../files/files-model.js';
	import { setDefaultFile, deleteBookFile } from '../files/files-api.js';
	import AddFileButton from '../files/AddFileButton.svelte';
	import MoveBookButton from '../files/MoveBookButton.svelte';
	import BookShelfTags from '../details/BookShelfTags.svelte';
	import { createBookShelves } from '../details/book-shelves.svelte.js';
	import ShelfPopover from '../ShelfPopover.svelte';

	const context = getBookContext();
	const book = $derived(context.book);
	const online = $derived(!context.offline && $offlineStatus.online);
	const unavailable = $derived(book?.unavailable === true);
	const shelves = createBookShelves(() => book?.id ?? null);
	let progress = $state<Progress | null>(null);
	let progressError = $state('');
	let libraryName = $state('');
	let libraryError = $state('');
	let selectedFileId = $state<number | null>(null);
	let selectionChanged = $state(false);
	let busyFileId = $state<number | null>(null);
	let busyAction = $state<'save' | 'remove' | 'delete' | 'delete-book' | null>(null);
	let defaultBusy = $state(false);
	let actionError = $state('');
	let activeBookId: number | null = null;
	let progressVersion = 0;
	let libraryVersion = 0;
	let reconnectRequested = false;
	let wasSyncing = false;

	const model = $derived(book ? buildFilesModel(book, progress, context.savedFileIds) : null);
	const selected = $derived(model?.groups.flatMap((group) => group.files).find((file) => file.id === selectedFileId) ?? null);

	$effect(() => {
		const id = book?.id ?? null;
		if (id === activeBookId) return;
		activeBookId = id;
		progress = null;
		progressError = '';
		selectedFileId = null;
		selectionChanged = false;
		reconnectRequested = false;
		actionError = '';
	});

	$effect(() => {
		const current = model;
		if (!current) return;
		const exists = current.groups.some((group) => group.files.some((file) => file.id === selectedFileId));
		if (!exists) selectionChanged = false;
		if (!selectionChanged) selectedFileId = current.primaryFileId;
	});

	async function loadProgress(id: number, useOffline: boolean) {
		const request = ++progressVersion;
		try {
			const state = useOffline
				? (await readerState(currentAccount(), id)).state
				: await getBookState(id);
			if (request !== progressVersion || context.book?.id !== id) return;
			progress = state.progress;
			progressError = '';
		} catch (cause) {
			if (request !== progressVersion || context.book?.id !== id) return;
			console.error('Could not load reading progress for the files tab', cause);
			progress = null;
			progressError = m['bv7.progress_failure']();
		}
	}

	$effect(() => {
		const connected = $offlineStatus.online;
		const loadedOffline = context.offline;
		const id = book?.id;
		if (!connected) reconnectRequested = false;
		else if (id && loadedOffline && !reconnectRequested) {
			reconnectRequested = true;
			void context.reload();
		}
	});

	$effect(() => {
		const id = book?.id;
		const useOffline = !online;
		if (!id) return;
		void loadProgress(id, useOffline);
		const refresh = (event: Event) => {
			const detail = (event as CustomEvent<BookStateChangedDetail | null>).detail;
			if (detail?.bookId === id) void loadProgress(id, useOffline);
		};
		window.addEventListener(BOOK_STATE_CHANGED_EVENT, refresh);
		return () => {
			progressVersion += 1;
			window.removeEventListener(BOOK_STATE_CHANGED_EVENT, refresh);
		};
	});

	$effect(() => {
		const syncing = $offlineStatus.syncing;
		const connected = online;
		const id = book?.id;
		const completed = wasSyncing && !syncing;
		wasSyncing = syncing;
		if (completed && id && connected) void loadProgress(id, false);
	});

	$effect(() => {
		const id = book?.library_id;
		const connected = online;
		const request = ++libraryVersion;
		libraryError = '';
		libraryName = id ? m['bv7.library_fallback']({ id: String(id) }) : '';
		if (!id || !connected) return;
		void getLibrary(id).then(
			(library) => {
				if (request === libraryVersion) libraryName = libraryDisplayName(library);
			},
			(cause) => {
				if (request !== libraryVersion) return;
				console.error('Could not load the library name for the files tab', cause);
				libraryError = m['bv7.library_failure']();
			}
		);
		return () => { libraryVersion += 1; };
	});

	function chooseFile(id: number) {
		selectedFileId = id;
		selectionChanged = true;
	}

	async function saveOffline(file: FileItem) {
		if (!book || busyAction !== null) return;
		const currentBook = $state.snapshot(book);
		const id = currentBook.id;
		busyFileId = file.id;
		busyAction = 'save';
		actionError = '';
		try {
			const currentFile = currentBook.files.find((item) => item.id === file.id);
			if (!currentFile) throw new OfflineStorageError('The selected book file is missing.');
			await downloadForOffline(currentAccount(), currentBook, currentFile);
			const stored = (await downloadedBooks(currentAccount())).find((item) => item.book.id === id);
			if (context.book?.id !== id) return;
			context.savedFileIds = stored?.fileIds ?? [];
			pushToast({ kind: 'success', message: m['offline.download_success']() });
		} catch (cause) {
			console.error('Could not download the book for offline reading', cause);
			if (context.book?.id !== id) return;
			actionError = m['offline.download_failure']();
			if (cause instanceof ApiError && (cause.status === 403 || cause.status === 404)) {
				context.savedFileIds = [];
			}
		} finally {
			busyFileId = null;
			busyAction = null;
		}
	}

	async function removeOffline(file: FileItem) {
		if (!book || busyAction !== null || !await confirmAction(m['offline.storage.remove_confirm']())) return;
		const id = book.id;
		const loadedOffline = context.offline;
		busyFileId = file.id;
		busyAction = 'remove';
		actionError = '';
		try {
			await removeBook(currentAccount(), id);
			if (context.book?.id !== id) return;
			context.savedFileIds = [];
			pushToast({ kind: 'success', message: m['offline.storage.removed']() });
			if (loadedOffline) await context.reload();
		} catch (cause) {
			console.error('Could not remove the downloaded book', cause);
			if (context.book?.id === id) actionError = m['offline.storage.failure']();
		} finally {
			busyFileId = null;
			busyAction = null;
		}
	}

	async function toggleDefault(file: FileItem) {
		if (!book || defaultBusy || !online) return;
		const id = book.id;
		defaultBusy = true;
		actionError = '';
		try {
			const updated = await setDefaultFile(id, file.is_default ? null : file.id);
			if (context.book?.id !== id) return;
			context.book = updated;
		} catch (cause) {
			console.error('Could not change the default file', cause);
			if (context.book?.id === id) actionError = m['bv8.default_failure']();
		} finally {
			defaultBusy = false;
		}
	}

	async function copyName(file: FileItem) {
		actionError = '';
		try {
			if (!navigator.clipboard?.writeText) throw new Error('Clipboard access is unavailable.');
			await navigator.clipboard.writeText(file.original_filename);
			pushToast({ kind: 'success', message: m['bv7.copy_success']() });
		} catch (cause) {
			console.error('Could not copy the file name', cause);
			actionError = m['bv7.copy_failure']();
		}
	}

	async function deleteFile(file: FileItem) {
		if (!book || busyAction !== null || !online || !context.canEditMetadata) return;
		const id = book.id;
		const lastFile = book.files.length <= 1;
		const confirmation = lastFile
			? m['bv7.delete_last_file_confirm']({ name: file.original_filename, title: book.title })
			: m['bv7.delete_file_confirm']({ name: file.original_filename });
		if (!await confirmAction(confirmation)) return;
		busyFileId = file.id;
		busyAction = lastFile ? 'delete-book' : 'delete';
		actionError = '';
		try {
			if (lastFile) {
				await deleteBook(id);
				notifyBooksChanged();
				await goto(readBookOrigin()?.href ?? '/');
				return;
			}
			await deleteBookFile(id, file.id);
			if (context.book?.id !== id) return;
			await context.reload();
			if (context.book?.id !== id) return;
			notifyBooksChanged();
			pushToast({ kind: 'success', message: m['bv7.delete_file_success']() });
		} catch (cause) {
			console.error(lastFile ? 'Could not delete the book and its last file' : 'Could not delete the book file', cause);
			if (context.book?.id === id) actionError = lastFile ? m['bv6.delete_book_failure']() : m['bv7.delete_file_failure']();
		} finally {
			busyFileId = null;
			busyAction = null;
		}
	}
</script>

{#if book && model}
	<div class="min-w-0 space-y-4">
		<FilesSummary {book} coverSource={context.coverSource} {libraryName} {model} {online}>
			{#snippet collections()}
				{#if !unavailable && (online || shelves.status !== 'error')}
					<BookShelfTags {shelves} bookTitle={book.title} offline={!online} />
				{/if}
			{/snippet}
			{#snippet actions()}
				{#if context.canEditMetadata}
					{#key book.id}
						<MoveBookButton {book} offline={!online} onMoved={(updated) => { context.book = updated; }} />
					{/key}
				{/if}
				{#if online}<ShelfPopover bookId={book.id} variant="plain-icon" placement="down" memberIds={shelves.memberIds} />{/if}
				{#if context.canEditMetadata}
					{#key book.id}
						<AddFileButton {book} offline={!online} onAdded={() => context.reload()} />
					{/key}
				{/if}
			{/snippet}
		</FilesSummary>
		{#if libraryError}<AppMessage kind="warning" inline message={libraryError} />{/if}
		{#if progressError}
			<AppMessage kind="warning" inline message={progressError}
				action={{ label: m['catalog.retry'](), onclick: () => loadProgress(book.id, !online) }} />
		{/if}
		{#if actionError}<AppMessage kind="error" message={actionError} />{/if}
		{#if busyFileId !== null}
			<p role="status" class="text-sm text-slate-600">{busyAction === 'save' ? m['offline.downloading']() : busyAction === 'delete-book' ? m['bv6.deleting_book']() : busyAction === 'delete' ? m['bv7.deleting_file']() : m['bv7.removing_offline']()}</p>
		{/if}
		{#if unavailable}
			<AppMessage kind="warning" inline title={m['catalog.book.unavailable']()} message={m['catalog.book.unavailable_hint']()} />
		{/if}
		{#if model.groups.length}
			<div class="grid min-w-0 items-start gap-4 lg:grid-cols-[minmax(0,1fr)_24rem]">
				<FileGroupList
					bookId={book.id} groups={model.groups} sort="format" {selectedFileId} online={online && !unavailable}
					offlineAvailable={$offlineStatus.available && !unavailable} busy={busyAction !== null}
					onChoose={chooseFile} onSave={saveOffline} onRemove={removeOffline} onCopy={copyName}
					canDelete={context.canEditMetadata && online && !context.offline && !unavailable} onDelete={deleteFile}
				/>
				{#if selected}
					<FilePanel
						file={selected} primary={selected.id === model.primaryFileId}
						progressUpdatedAt={selected.progress !== null ? progress?.updated_at ?? null : null}
						{online} pageCount={book.page_count} onCopy={copyName}
						canSetDefault={context.canEditMetadata && !context.offline} {defaultBusy} onToggleDefault={toggleDefault}
					/>
				{/if}
			</div>
		{:else}
			<section class="card p-6 text-slate-600" aria-labelledby="files-empty-heading">
				<h2 id="files-empty-heading" class="font-semibold text-slate-900">{m['bv7.empty_title']()}</h2>
				<p class="mt-2">{m['bv7.empty_description']()}</p>
			</section>
		{/if}
	</div>
{/if}
