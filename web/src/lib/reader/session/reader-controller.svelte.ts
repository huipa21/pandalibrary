import { untrack } from 'svelte';
import { confirmAction, checkDraftGuards, type DraftGuard } from '#lib/shell/confirmation.js';
import { goto } from '$app/navigation';
import { v7 as uuidv7 } from 'uuid';
import * as m from '#lib/paraglide/messages.js';
import { ApiError, type JsonValue } from '#lib/api/client.js';
import { getBook } from '#lib/catalog/api.js';
import type { Book, BookFile } from '#lib/catalog/types.js';
import { createReader, readerFormat } from '#lib/reader/index.js';
import { deviceId, getBookState, getSettings, SyncError, validatedBookFileUrl, type Mutation } from '#lib/reader/api.js';
import { annotationForReader, canonicalColor, chapterTitle, deleteAnnotation, highlightColor, isMarkColor, isNoteColor, makeHighlight, makeNote, markGroup, noteColor, sameReflowRange, type MarkColor, type NoteColor } from '#lib/reader/annotations.js';
import { bookmarkForPosition, deleteBookmark, makeBookmark, updateBookmarkLabel } from '#lib/reader/bookmarks.js';
import { fraction, progressMutation, restorePosition } from '#lib/reader/progress.js';
import { ReadingSessions, SessionWriter } from '#lib/reader/sessions.js';
import { clearBookReaderCache } from '#lib/reader/range-cache.js';
import { DEFAULT_SETTINGS, isReaderSettings, loadReaderSettings, mergeBookSettings } from '#lib/reader/settings.js';
import { isPdfLocator, type Bookmark, type Highlight, type Note, type Reader, type ReaderEvents, type ReaderFormat, type ReaderSelection, type ReaderSettings, type Relocation } from '#lib/reader/types.js';
import { HttpRangeSource, isBlob, isReaderSourceError, type ReaderSource } from '#lib/reader/source.js';
import {
	currentAccount, DurableProgressWriter, offlineAvailable, offlineStatus, readerOpened, saveMutation, syncNow
} from '#lib/sync/client.js';
import { downloadedFile, OfflineStorageError, removeBook } from '#lib/sync/db.js';
import { loadBook as loadOfflineBook, loadFile, loadReaderState } from '#lib/sync/library.js';
import { readerState as cachedReaderState } from '#lib/sync/state.js';
import { flushReaderWrites } from './flush.js';
import { PeriodicProgressWriter } from './progress-gate.js';
import { deletePageAnnotation, makePageAnnotation, validatePageAnnotationInput } from '#lib/reader/page-annotations.js';
import type { HighlightStyle, PageAnnotation, PageAnnotationInput } from '#lib/reader/types.js';
import { pdfSettingsForScope, initialPdfSettings } from './pdf-settings.js';
import { wordbooks, type EntryKind, type Wordbook } from '#lib/wordbooks/api.js';
import { wordbookEntry } from '../wordbook-selection.js';
import { sourceContext } from '../source-context.js';
import { makeLocalSource } from '../local-source.js';
import { localFileFor } from '#lib/local-books/session.js';
import { LocalProgressWriter } from '#lib/local-books/queue.js';

export interface NoteDraft {
	id: string;
	highlightId: string;
	body: string;
	original: string;
	editing: boolean;
	/** Sticky-note tint preset; defaults to the existing note colour or yellow. */
	color?: string;
}

export interface BookmarkDraft {
	id: string;
	label: string;
	original: string;
	editing: boolean;
}

/**
 * True when a mark paints a different palette hue than the note colour. Only a mark whose stored
 * colour resolves to a palette name — directly or through `canonicalColor` — is recoloured, so a
 * mark stored as `cyan` and the same hue stored as its saturated hex (`#22d3ee`) are one colour. A
 * custom hex the reader picked keeps its ink and its comment uses the note's own tint instead.
 */
function shouldRecolour(markColor: string, color: NoteColor): boolean {
	const canonical = canonicalColor(markColor);
	return isNoteColor(canonical) && canonical !== color;
}

export function createReaderController(params: () => { bookId: string; fileId: string; bookmarkId: string | null; highlightId: string | null; annotationId?: string | null; contextLocator?: string | null; contextFraction?: string | null; localHash?: string | null }) {

	let book = $state<Book | null>(null);
	let file = $state<BookFile | null>(null);
	let format = $state<ReaderFormat | null>(null);
	let opening = $state(true);
	let loadError = $state('');
	let actionError = $state('');
	let pendingError = $state('');
	// True while pendingError only mirrors a failed outbox sync, which clears itself once the outbox drains.
	let statusAlert = false;
	let settingsWarning = $state('');
	let savedMessage = $state('');
	let wordbookBusy = $state(false);
	let wordbookMessage = $state('');
	let wordbookError = $state('');
	let wordbookDestinations = $state<Wordbook[]>([]);
	let destinationRequest: Promise<void> | null = null;
	let closing = $state(false);
	let busy = $state(false);
	let ready = $state(false);
	let settings = $state<ReaderSettings>({ ...DEFAULT_SETTINGS });
	let highlights = $state<Highlight[]>([]);
	let bookmarks = $state<Bookmark[]>([]);
	let notes = $state<Note[]>([]);
	let pageAnnotations = $state<PageAnnotation[]>([]);
	let otherPageAnnotations = $state<PageAnnotation[]>([]);
	let location = $state<Relocation | null>(null);
	let selection = $state<ReaderSelection | null>(null);
	let reader: Reader | null = null;
	let progressWriter: PeriodicProgressWriter | null = null;
	const retiredProgressWriters = new Set<PeriodicProgressWriter>();
	let sessionClock: ReadingSessions | null = null;
	let savedBookSettings: { [key: string]: JsonValue } = {};
	let savedFormatSettings: { [key: string]: JsonValue } = {};
	let canSaveFormatSettings = true;
	let canSaveSettings = $state(true);
	let browserDeviceId = '';
	let requestVersion = 0;
	let personalSettingsWrites = Promise.resolve();
	let personalSettingsDirty = false;
	let personalSettingsError = '';
	let personalSettingsRevision = 0;
	let settingsClock = 0;
	let annotationVersion = 0;
	let mounted = true;
	const sessionWriter = new SessionWriter(reportPendingError, async (mutation) => {
		await saveMutation(mutation);
	});
	const orderedHighlights = $derived(highlights.toSorted((a, b) => a.position - b.position || a.created_at.localeCompare(b.created_at)));
	const availableBookmarks = $derived(bookmarks.filter((bm) => bookmarkForPosition(bm, file?.id ?? -1, format ?? 'epub')));

	$effect(() => {
		const { bookId, fileId, bookmarkId, highlightId, annotationId, contextLocator, contextFraction, localHash } = params();
		untrack(() => { void openBook(bookId, fileId, bookmarkId, highlightId, annotationId, contextLocator, contextFraction, localHash); });
	});
	let draftGuard: DraftGuard = () => true;
	function setDraftGuard(guard: DraftGuard) { draftGuard = guard; }
	const additionalDraftGuards = new Set<DraftGuard>();
	function registerDraftGuard(guard: DraftGuard) {
		additionalDraftGuards.add(guard);
		return () => { additionalDraftGuards.delete(guard); };
	}
	function canLeaveDrafts() {
		return checkDraftGuards([draftGuard, ...additionalDraftGuards]);
	}
	let saveView = async () => {};
	function setViewSave(save: () => Promise<void>) { saveView = save; }

	function mount() {
		const releaseReader = readerOpened();
		let syncing = false;
		const unsubscribe = offlineStatus.subscribe((status) => {
			if (status.online && status.error && status.pending && (!pendingError || statusAlert)) {
				pendingError = [m['offline.status.failed'](), status.errorDetail].filter(Boolean).join(' ');
				statusAlert = true;
			} else if (statusAlert && !status.error && !status.pending && !status.issues) {
				pendingError = '';
				statusAlert = false;
			}
			if (savedMessage === m['ux6.queued']() && !status.pending && !status.issues && !status.error && !status.syncing) {
				savedMessage = m['ux6.saved']();
			}
			if (syncing && !status.syncing && !status.error && offlineAvailable()) void refreshPageAnnotations();
			syncing = status.syncing;
		});
		const activity = () => { if (ready && !document.hidden) sessionClock?.activity(); };
		const visibility = () => {
			if (!ready) return;
			if (document.hidden) {
				sessionClock?.stop();
				if (!closing) void saveView().catch(reportPendingError);
				flushInBackground();
			} else {
				sessionClock?.start();
			}
		};
		window.addEventListener('keydown', onKeydown);
		for (const name of ['pointerdown', 'keydown', 'wheel', 'touchstart'] as const) {
			window.addEventListener(name, activity, { passive: true });
		}
		document.addEventListener('visibilitychange', visibility);
		return () => {
			releaseReader();
			unsubscribe();
			window.removeEventListener('keydown', onKeydown);
			for (const name of ['pointerdown', 'keydown', 'wheel', 'touchstart'] as const) {
				window.removeEventListener(name, activity);
			}
			document.removeEventListener('visibilitychange', visibility);
		};
	}

	async function refreshPageAnnotations() {
		if (!book || !file || !format) return;
		const version = requestVersion;
		while (busy && mounted && version === requestVersion) await new Promise((resolve) => setTimeout(resolve, 25));
		if (!mounted || version !== requestVersion) return;
		const revision = annotationVersion;
		const fileId = file.id;
		try {
			const { state } = await cachedReaderState(currentAccount(), book.id);
			if (mounted && version === requestVersion && revision === annotationVersion && !busy) {
				pageAnnotations = (state.page_annotations ?? []).filter((row) => !row.deleted_at && row.book_file_id === fileId);
				otherPageAnnotations = (state.page_annotations ?? []).filter((row) => !row.deleted_at && row.book_file_id !== fileId);
			}
		} catch (error) {
			if (version === requestVersion) reportActionError(error);
		}
	}

	let leavingDrafts = false;
	function beforeNavigate(navigation: { cancel(): void; type?: string; to?: { url: URL } | null }) {
		if (!closing && !leavingDrafts && navigation.type !== 'leave') {
			const allowed = canLeaveDrafts();
			if (allowed instanceof Promise) {
				navigation.cancel();
				void allowed.then(async (accepted) => {
					if (!accepted || !navigation.to) return;
					leavingDrafts = true;
					try { await goto(navigation.to.url); }
					finally { leavingDrafts = false; }
				}).catch(reportActionError);
				return;
			}
			if (!allowed) {
				navigation.cancel();
				return;
			}
		}
		sessionClock?.stop();
		if (!closing) void saveView().catch(reportPendingError);
		flushInBackground();
	}

	function dispose() {
		mounted = false;
		requestVersion += 1;
		sessionClock?.stop();
		progressWriter?.stop();
		flushInBackground();
		const current = reader;
		reader = null;
		if (current) void current.destroy().catch((error) => console.error('Could not close the reader', error));
	}

	function reportPendingError(error: unknown) {
		console.error('Could not save reading progress or session', error);
		if (mounted) {
			statusAlert = false;
			pendingError = error instanceof SyncError && error.status === 'stale'
				? m['reader.error.conflict']()
				: m['reader.error.save']();
		}
	}

	function reportActionError(error: unknown) {
		console.error('Reader action failed', error);
		actionError = error instanceof SyncError && error.status === 'stale'
			? m['reader.error.conflict']()
			: m['reader.error.save']();
	}

	function flushInBackground() {
		const options = { keepalive: true, signal: AbortSignal.timeout(2500) };
		if (progressWriter) void progressWriter.flush(options).catch(reportPendingError);
		for (const writer of retiredProgressWriters) {
			void writer.flush(options).then(() => retiredProgressWriters.delete(writer)).catch(reportPendingError);
		}
		void sessionWriter.flush(options).catch(reportPendingError);
	}

	async function flushForClose() {
		await saveView();
		await personalSettingsWrites;
		if (personalSettingsDirty) throw new Error('Personal reader settings have not been saved.');
		await flushReaderWrites(progressWriter, retiredProgressWriters, sessionWriter);
	}

	async function openBook(rawBookId: string, rawFileId: string, bookmarkId: string | null, highlightId: string | null = null, annotationId: string | null = null, contextLocator?: string | null, contextFraction?: string | null, localHash?: string | null) {
		const version = ++requestVersion;
		personalSettingsDirty = false;
		personalSettingsError = '';
		loaded = null;
		ready = false;
		sessionClock?.stop();
		sessionClock = null;
		if (progressWriter) {
			progressWriter.stop();
			retiredProgressWriters.add(progressWriter);
		}
		progressWriter = null;
		flushInBackground();
		const previous = reader;
		reader = null;
		if (previous) {
			try {
				await previous.destroy();
			} catch (error) {
				console.error('Could not close the previous reader', error);
			}
		}
		await personalSettingsWrites;
		if (version !== requestVersion) return;
		book = null;
		file = null;
		format = null;
		location = null;
		selection = null;
		highlights = [];
		bookmarks = [];
		notes = [];
		pageAnnotations = [];
		otherPageAnnotations = [];
		opening = true;
		loadError = '';
		actionError = '';
		settingsWarning = '';
		savedMessage = '';
		wordbookMessage = '';
		wordbookError = '';
		const bookId = Number(rawBookId);
		const fileId = Number(rawFileId);
		if (!Number.isSafeInteger(bookId) || bookId < 1 || !Number.isSafeInteger(fileId) || fileId < 1) {
			loadError = m['reader.error.not_found']();
			opening = false;
			return;
		}

		try {
			let loadedBook: Book;
			let state: Awaited<ReturnType<typeof getBookState>>;
			let storedSettings: Awaited<ReturnType<typeof getSettings>>;
			let offline = false;
			if (offlineAvailable()) {
				const loaded = await loadOfflineBook(currentAccount(), bookId);
				loadedBook = loaded.book;
				offline = loaded.offline;
				const saved = await loadReaderState(currentAccount(), bookId, offline);
				state = saved.state;
				storedSettings = saved.settings;
			} else {
				[loadedBook, state, storedSettings] = await Promise.all([
					getBook(bookId), getBookState(bookId), getSettings()
				]);
			}
			if (version !== requestVersion) return;
			const selectedFile = loadedBook.files.find((item) => item.id === fileId);
			if (!selectedFile) {
				loadError = m['reader.error.file_missing']();
				return;
			}
			const selectedFormat = readerFormat(selectedFile.format);
			if (!selectedFormat) {
				loadError = m['reader.error.unsupported']();
				return;
			}
			// A picked local file always wins and is read without a network request for bytes.
			const picked = localFileFor(localHash);
			if (localHash && !picked) {
				loadError = m['reader.local.pick_again']();
				return;
			}
			let source: Blob | ReaderSource;
			if (picked) {
				source = makeLocalSource(picked, { bookId, fileId: selectedFile.id, bookTitle: loadedBook.title });
			} else {
				// Prefer an explicitly downloaded copy online as well as offline. The stored
				// URL contains the file content hash, so a stale copy cannot be selected.
				let saved: Blob | null = null;
				if (!offline && offlineAvailable()) {
					try {
						saved = await downloadedFile(currentAccount(), bookId, selectedFile);
					} catch (error) {
						if (!(error instanceof OfflineStorageError)) throw error;
					}
				}
				source = offline
					? await loadFile(currentAccount(), bookId, selectedFile, true)
					: saved ?? new HttpRangeSource(
						validatedBookFileUrl(bookId, selectedFile, globalThis.location?.origin ?? 'http://localhost'),
						selectedFile,
						fetch,
						currentAccount(),
						{ bookId, fileId: selectedFile.id, bookTitle: loadedBook.title }
					);
			}
			if (version !== requestVersion) return;
			browserDeviceId = deviceId();
			const loadedSettings = loadReaderSettings(storedSettings, selectedFormat, bookId);
			settings = selectedFormat === 'pdf'
				? initialPdfSettings(loadedSettings.settings, loadedSettings.bookValue, storedSettings.find((row) => row.key === 'reader.pdf')?.value)
				: loadedSettings.settings;
			savedBookSettings = loadedSettings.bookValue;
			const formatValue = storedSettings.find((setting) => setting.key === `reader.${selectedFormat}`)?.value;
			canSaveFormatSettings = formatValue === undefined || (typeof formatValue === 'object' && formatValue !== null && !Array.isArray(formatValue));
			savedFormatSettings = typeof formatValue === 'object' && formatValue !== null && !Array.isArray(formatValue) ? formatValue : {};
			canSaveSettings = loadedSettings.canSave;
			if (loadedSettings.invalid) settingsWarning = canSaveSettings
				? m['reader.error.settings']()
				: m['reader.error.settings_locked']();
			book = loadedBook;
			file = selectedFile;
			format = selectedFormat;
			highlights = state.highlights.filter((highlight) => !highlight.deleted_at);
			bookmarks = state.bookmarks.filter((bookmark) => !bookmark.deleted_at);
			notes = state.notes.filter((note) => !note.deleted_at);
			pageAnnotations = (state.page_annotations ?? []).filter((row) => !row.deleted_at && row.book_file_id === fileId);
			otherPageAnnotations = (state.page_annotations ?? []).filter((row) => !row.deleted_at && row.book_file_id !== fileId);
			progressWriter = new PeriodicProgressWriter(
				localHash ? new LocalProgressWriter(reportPendingError) : new DurableProgressWriter(reportPendingError),
				localHash ? 30_000 : 10_000
			);
			loaded = { version, offline, bookId, fileId, selectedFile, selectedFormat, source, state, bookmarkId, highlightId, annotationId, context: sourceContext(contextLocator, contextFraction, selectedFormat) };
		} catch (cause) {
			if (version !== requestVersion) return;
			console.error('Could not open book', cause);
			loadError = cause instanceof ApiError
				? (cause.status === 404 ? m['reader.error.not_found']() : m['reader.error.api']())
				: cause instanceof OfflineStorageError ? m['offline.missing']()
				: cause instanceof TypeError ? m['reader.error.connection']() : m['reader.error.open']();
		} finally {
			if (version === requestVersion) opening = false;
		}
	}

	function onKeydown(event: KeyboardEvent) {
		// PDF owns navigation, including continuous scrolling and menu guards.
		if (format === 'pdf') return;
		if (!ready || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
		const target = event.target as HTMLElement | null;
		if (target?.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT', 'BUTTON'].includes(target?.tagName ?? '')) return;
		if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
			event.preventDefault();
			void turnPage(event.key === 'ArrowLeft' ? 'previous' : 'next');
		}
	}

	async function turnPage(direction: 'previous' | 'next') {
		if (!reader || !ready) return;
		actionError = '';
		try {
			await reader[direction]();
		} catch (error) {
			console.error('Could not turn the page', error);
			actionError = m['reader.error.render']();
		}
	}

	async function goToFraction(value: number) {
		if (!reader || !ready) return;
		actionError = '';
		try {
			await reader.goTo(fraction(value));
		} catch (error) {
			console.error('Could not navigate to the reading position', error);
			actionError = m['reader.error.render']();
		}
	}

	async function closeReader() {
		if (!book || closing) return;
		if (!await canLeaveDrafts()) return;
		closing = true;
		sessionClock?.stop();
		try {
			await flushForClose();
			await goto(`/books/${book.id}`);
		} catch (error) {
			console.error('Could not save while closing the reader', error);
			statusAlert = false;
			pendingError = m['reader.error.leave']();
			closing = false;
		}
	}

	async function retryWrites() {
		try {
			if (personalSettingsDirty) await persistPersonalSettings(settings);
			await flushForClose();
			if (navigator.onLine && offlineAvailable()) {
				const result = await syncNow(true);
				if (result.issues) throw new SyncError('stale');
			}
			pendingError = '';
			statusAlert = false;
			savedMessage = navigator.onLine ? m['reader.saved']() : m['offline.queued']();
		} catch (error) {
			reportPendingError(error);
		}
	}

	async function applySettings(partial: Partial<ReaderSettings> = {}) {
		const next = { ...settings, ...partial };
		if (!isReaderSettings(next)) {
			console.error('Rejected invalid reader settings');
			actionError = m['reader.error.settings']();
			return;
		}
		settings = next;
		const saving = format && format !== 'pdf' ? persistPersonalSettings(next) : Promise.resolve();
		try {
			await reader?.applySettings(next);
		} catch (error) {
			console.error('Could not apply reader settings', error);
			actionError = m['reader.error.render']();
		}
		await saving;
	}

	function persistPersonalSettings(next: ReaderSettings): Promise<void> {
		if (!book || !format || format === 'pdf') return Promise.resolve();
		const version = requestVersion;
		const bookId = book.id;
		const account = currentAccount();
		let value: { [key: string]: JsonValue };
		try {
			if (!canSaveSettings) throw new Error('Reader settings are locked.');
			value = mergeBookSettings(savedBookSettings, next);
		} catch (error) {
			actionError = !canSaveSettings ? m['reader.error.settings_locked']() : m['reader.error.settings']();
			settingsWarning = actionError;
			return Promise.resolve();
		}
		personalSettingsDirty = true;
		const revision = ++personalSettingsRevision;
		// Serialize snapshots without sharing the annotation busy flag or dropping rapid edits.
		const updatedAt = settingsClock = Math.max(Date.now(), settingsClock + 1);
		personalSettingsWrites = personalSettingsWrites.then(async () => {
			if (currentAccount() !== account) throw new Error('The active reader account has changed.');
			await saveMutation({
				entity: 'user_settings', key: `reader.book.${bookId}`, op: 'upsert',
				data: { value }, updated_at: updatedAt
			});
			if (version === requestVersion) {
				savedBookSettings = value;
				if (revision === personalSettingsRevision) {
					personalSettingsDirty = false;
					settingsWarning = '';
					if (personalSettingsError && pendingError === personalSettingsError) pendingError = '';
					personalSettingsError = '';
				}
			}
		}).catch((error) => {
			if (version === requestVersion) {
				reportPendingError(error);
				personalSettingsError = pendingError;
				settingsWarning = pendingError;
			}
		});
		return personalSettingsWrites;
	}

	async function saveSettings(partial: Partial<ReaderSettings> = {}, options: 'book' | 'format' | { scope: 'book' | 'format' | 'both' } = 'book') {
		const scope = typeof options === 'string' ? options : options.scope;
		const next = { ...settings, ...partial };
		if (!isReaderSettings(next)) {
			console.error('Rejected invalid reader settings');
			actionError = m['reader.error.settings']();
			return false;
		}
		settings = next;
		if (!book || busy) return false;
		if ((scope !== 'format' && !canSaveSettings) || (scope !== 'book' && !canSaveFormatSettings)) {
			actionError = m['reader.error.settings_locked']();
			settingsWarning = actionError;
			return false;
		}
		const version = requestVersion;
		const bookId = book.id;
		const selectedFormat = format;
		busy = true;
		actionError = '';
		savedMessage = '';
		try {
			let outcome: Awaited<ReturnType<typeof saveMutation>> = 'applied';
			for (const target of scope === 'both' ? ['book', 'format'] as const : [scope]) {
				const original = target === 'book' ? savedBookSettings : savedFormatSettings;
				const value = selectedFormat === 'pdf'
					? pdfSettingsForScope(original, settings, target)
					: mergeBookSettings(original, settings);
				outcome = await saveMutation({
					entity: 'user_settings', key: target === 'book' ? `reader.book.${bookId}` : `reader.${selectedFormat}`,
					op: 'upsert', data: { value }, updated_at: Date.now()
				});
				if (version !== requestVersion) return false;
				if (target === 'book') savedBookSettings = value;
				else savedFormatSettings = value;
			}
			settingsWarning = '';
			savedMessage = outcome === 'applied' ? m['reader.saved']() : m['offline.queued']();
			return true;
		} catch (error) {
			if (version === requestVersion) {
				reportActionError(error);
				settingsWarning = actionError;
			}
			return false;
		} finally {
			busy = false;
		}
	}

	/** Creates a highlight and returns the new row, or null when nothing was saved. */
	async function addHighlight(
		chosenSelection: ReaderSelection | null = selection,
		color: MarkColor = 'yellow',
		style: HighlightStyle = 'highlight'
	): Promise<Highlight | null> {
		if (!book || !file || !format || !reader || busy) return null;
		const chosen = chosenSelection ?? (format === 'cbz' && location ? { ...location, text: '' } : null);
		if (!chosen) {
			actionError = m['reader.error.selection']();
			return null;
		}
		busy = true;
		actionError = '';
		try {
			// Re-marking a range that already holds a highlight (for example picking another colour
			// after selecting it again) recolours that row instead of adding a duplicate with the
			// same locator, which would leave one entry that can never own the painted mark.
			const activeFileId = file.id;
			const recolour = highlights.find((row) => !row.deleted_at && row.book_file_id === activeFileId &&
				sameReflowRange(row.locator, chosen.locator));
			if (recolour) {
				const nextColor = highlightColor(color);
				await saveMutation(highlightWrite(recolour, { color: nextColor, style }));
				const updated: Highlight = { ...recolour, color: nextColor, style };
				highlights = highlights.map((row) => row.id === recolour.id ? updated : row);
				await repaintAnnotation(updated, recolour);
				selection = null;
				return updated;
			}
			const mutation = makeHighlight(book.id, file.id, chosen, color, undefined, style);
			if (!('id' in mutation)) throw new Error('Highlight ID is missing.');
			await saveMutation(mutation);
			const now = new Date(mutation.updated_at).toISOString();
			const highlight: Highlight = {
				id: mutation.id, book_id: book.id, book_file_id: file.id, locator: chosen.locator,
				position: chosen.fraction, text: chosen.text, color: highlightColor(color), style, chapter: chapterTitle(chosen.chapter),
				created_at: now, updated_at: now, deleted_at: null, rev: 0
			};
			highlights = [...highlights, highlight];
			const annotation = annotationForReader(highlight, file.id, format, notes);
			if (annotation) await reader.addAnnotation(annotation);
			selection = null;
			return highlight;
		} catch (error) {
			if (error instanceof Error && error.message === 'Highlight exceeds the server limits.') {
				actionError = m['reader.error.limit']();
			} else reportActionError(error);
			return null;
		} finally {
			busy = false;
		}
	}

	/** Pushes the new colour/style, then repaints from the old row to the new one. */
	async function changeHighlightNow(highlight: Highlight, patch: { color?: string; style?: HighlightStyle }) {
		if (patch.color !== undefined && !isMarkColor(patch.color)) throw new Error('Invalid highlight color.');
		const nextColor = patch.color === undefined ? highlight.color : highlightColor(patch.color);
		const style = patch.style ?? highlight.style ?? 'highlight';
		await saveMutation(highlightWrite(highlight, { color: nextColor, style }));
		const updated = { ...highlight, color: nextColor, style };
		highlights = highlights.map((item) => item.id === highlight.id ? updated : item);
		await repaintAnnotation(updated, highlight);
		return true;
	}

	/** Queued, so a failing flush rollback can never revert an already pushed colour. */
	async function changeHighlight(highlight: Highlight, patch: { color?: string; style?: HighlightStyle }) {
		if (!reader || !file || !format || busy) return false;
		busy = true;
		actionError = '';
		try {
			return await queueWrite(() => changeHighlightNow(highlight, patch));
		} catch (error) {
			reportActionError(error);
			return false;
		} finally {
			busy = false;
		}
	}

	/** Upsert mutation for an existing highlight row, optionally with a new colour or style. */
	function highlightWrite(highlight: Highlight, patch: { color?: string; style?: HighlightStyle } = {}): Mutation {
		return {
			entity: 'highlights', id: highlight.id, op: 'upsert', updated_at: Date.now(),
			data: {
				book_id: highlight.book_id, book_file_id: highlight.book_file_id,
				locator: highlight.locator, position: highlight.position, text: highlight.text,
				color: patch.color ?? highlight.color, style: patch.style ?? highlight.style ?? 'highlight',
				chapter: highlight.chapter
			}
		};
	}

	/** Repaints one highlight row in the reader, ignoring the annotation built from `previous`. */
	async function repaintAnnotation(highlight: Highlight, previous?: Highlight): Promise<void> {
		if (!reader || !file || !format) return;
		const before = annotationForReader(previous ?? highlight, file.id, format, notes);
		if (before) await reader.removeAnnotation(before);
		const next = annotationForReader(highlight, file.id, format, notes);
		if (next) await reader.addAnnotation(next);
	}

	/** Drops one highlight row from the reader for both formats. */
	async function forgetAnnotation(highlight: Highlight): Promise<void> {
		if (!reader || !file || !format) return;
		const annotation = annotationForReader(highlight, file.id, format);
		if (annotation) await reader.removeAnnotation(annotation);
	}

	/** Every live highlight row of the comment that owns `highlight`, part pages included. */
	function groupRows(highlight: Highlight): Highlight[] {
		const key = markGroup(highlight);
		return highlights.filter((row) => !row.deleted_at && markGroup(row) === key);
	}

	// Serialises the optimistic-apply, push and rollback windows of controller writes. An idle
	// queue starts the write right away, so a closing note card still applies its text at once.
	let writeQueue: Promise<void> | null = null;
	function queueWrite<T>(work: () => Promise<T>): Promise<T> {
		const run = writeQueue ? writeQueue.then(work, work) : work();
		const release = () => { if (writeQueue === settled) writeQueue = null; };
		const settled: Promise<void> = run.then(release, release);
		writeQueue = settled;
		return run;
	}

	/**
	 * Deletes a highlight as one unit: the live notes of its group, then every highlight row
	 * of the group, so a multi-page PDF comment never leaves an orphan part behind. Local
	 * state and the reader annotations drop before the outbox push; a rejected push restores them.
	 */
	async function deleteHighlightNow(highlight: Highlight): Promise<boolean> {
		const rows = groupRows(highlight);
		const ids = new Set(rows.map((row) => row.id));
		const removed = notes.filter((note) => !note.deleted_at && note.highlight_id !== null && ids.has(note.highlight_id));
		const removedIds = new Set(removed.map((note) => note.id));
		const previousNotes = notes;
		const previousHighlights = highlights;
		notes = notes.filter((note) => !removedIds.has(note.id));
		highlights = highlights.filter((row) => !ids.has(row.id));
		for (const row of rows) await forgetAnnotation(row);
		try {
			for (const note of removed) await saveMutation(deleteAnnotation('notes', note.id));
			for (const row of rows) await saveMutation(deleteAnnotation('highlights', row.id));
			return true;
		} catch (error) {
			notes = previousNotes;
			highlights = previousHighlights;
			for (const row of rows) await repaintAnnotation(row);
			reportActionError(error);
			return false;
		}
	}

	/** Queued deletion, so a closing note card never lands inside its snapshot/restore window. */
	function deleteHighlight(highlight: Highlight): Promise<boolean> {
		return queueWrite(() => deleteHighlightNow(highlight));
	}

	/** Confirmed deletion shared by plain highlights and whole comments. */
	async function removeHighlight(highlight: Highlight, options: { confirm?: boolean } = {}) {
		if (!reader || !file || !format || busy) return;
		const rows = groupRows(highlight);
		const commented = rows.some((row) => notes.some((note) => !note.deleted_at && note.highlight_id === row.id));
		const confirmText = commented
			? m['reader.annotations.delete_comment_confirm']()
			: m['reader.annotations.delete_highlight_confirm']();
		if (options.confirm !== false && !await confirmAction(confirmText)) return;
		busy = true;
		actionError = '';
		try {
			return await deleteHighlight(highlight);
		} finally {
			busy = false;
		}
	}

	async function goToHighlight(highlight: Highlight) {
		if (!reader || !file || !format) return;
		const annotation = annotationForReader(highlight, file.id, format);
		if (!annotation) return;
		try {
			await reader.goTo(annotation.locator);
		} catch (error) {
			console.error('Could not navigate to highlight', error);
			actionError = m['reader.error.render']();
		}
	}

	/**
	 * Writes one note draft. A blank body writes nothing: a live note keeps its stored body and
	 * a brand-new comment leaves its highlight to the view that created it. A non-blank body
	 * also moves every part highlight stored with a palette colour to the note colour, so a
	 * grouped PDF comment never paints two palette hues; a mark holding a custom hex keeps that
	 * ink and the comment uses its own tint. A rejected push restores both snapshots and
	 * repaints the rows.
	 */
	async function writeNoteDraftNow(draft: NoteDraft): Promise<boolean> {
		if (!book || !file || !format) return false;
		const highlight = highlights.find((row) => row.id === draft.highlightId);
		if (!highlight) return false;
		if (!draft.body.trim()) return true;
		const existing = notes.find((note) => note.id === draft.id);
		const color = noteColor(draft.color);
		const mutation = makeNote(book.id, draft.body, draft.highlightId, draft.id, color);
		const now = new Date(mutation.updated_at).toISOString();
		const note: Note = {
			id: draft.id, book_id: book.id, highlight_id: draft.highlightId, body_md: draft.body, color,
			created_at: existing?.created_at ?? now, updated_at: now, deleted_at: null, rev: existing?.rev ?? 0
		};
		const previousNotes = notes;
		const previousHighlights = highlights;
		const rows = groupRows(highlight);
		const recoloured = rows
			.filter((row) => shouldRecolour(row.color, color))
			.map((row) => ({ ...row, color, updated_at: now }));
		const painted = new Map(recoloured.map((row) => [row.id, row]));
		const repainted = rows.filter((row) => painted.has(row.id) || row.id === highlight.id);
		notes = existing ? notes.map((item) => item.id === note.id ? note : item) : [...notes, note];
		if (recoloured.length) highlights = highlights.map((row) => painted.get(row.id) ?? row);
		try {
			for (const row of repainted) await repaintAnnotation(painted.get(row.id) ?? row, row);
			await saveMutation(mutation);
			for (const row of recoloured) await saveMutation(highlightWrite(row));
			return true;
		} catch (error) {
			notes = previousNotes;
			highlights = previousHighlights;
			for (const row of repainted) await repaintAnnotation(row, painted.get(row.id) ?? row);
			reportActionError(error);
			return false;
		}
	}

	/** Queued write, so a closing note card never interleaves with another rollback window. */
	function writeNoteDraft(draft: NoteDraft): Promise<boolean> {
		return queueWrite(() => writeNoteDraftNow(draft));
	}

	/**
	 * Auto-save entry for closing a note card. It never gates on `busy` and never waits for
	 * the outbox push, because the card is already gone when it runs.
	 */
	function flushNoteDraft(draft: NoteDraft): void {
		if (!book || !file || !format || !draft) return;
		void writeNoteDraft(draft).catch(reportActionError);
	}

	async function saveNote(draft: NoteDraft): Promise<boolean> {
		if (!book || !draft || busy) return false;
		busy = true;
		actionError = '';
		try {
			return await writeNoteDraft(draft);
		} catch (error) {
			if (error instanceof Error && error.message === 'Note exceeds the server limit.') {
				actionError = m['reader.error.limit']();
			} else reportActionError(error);
			return false;
		} finally {
			busy = false;
		}
	}

	/**
	 * Deletes one sibling note of a comment, resolved inside the queue so a preceding rollback
	 * has already restored its snapshots. The parent highlight keeps its other notes.
	 */
	async function deleteNoteNow(note: Note): Promise<boolean> {
		const highlight = highlights.find((row) => row.id === note.highlight_id);
		try {
			await saveMutation(deleteAnnotation('notes', note.id));
			notes = notes.filter((item) => item.id !== note.id);
			if (highlight) await repaintAnnotation(highlight);
			return true;
		} catch (error) {
			reportActionError(error);
			return false;
		}
	}

	/** Deletes one note; the last live note of a comment deletes the highlight as well. */
	async function deleteNote(note: Note, options: { confirm?: boolean } = {}): Promise<boolean> {
		if (busy) return false;
		const highlight = highlights.find((row) => row.id === note.highlight_id);
		const remaining = notes.filter((item) => !item.deleted_at && item.id !== note.id && item.highlight_id === note.highlight_id);
		if (highlight && remaining.length === 0) return await removeHighlight(highlight, options) === true;
		if (options.confirm !== false && !await confirmAction(m['reader.annotations.delete_note_confirm']())) return false;
		busy = true;
		actionError = '';
		try {
			return await queueWrite(() => deleteNoteNow(note));
		} finally {
			busy = false;
		}
	}

	/**
	 * Moves the note and every palette-coloured part highlight of its comment to one colour; a part
	 * holding a custom hex keeps its ink. State is read inside the queue so a preceding flush has
	 * already restored its own snapshots. A rejected push restores both snapshots and repaints the
	 * rows, so no group keeps two palette hues.
	 */
	async function changeNoteColorNow(note: Note, highlightId: string, color: string): Promise<boolean> {
		if (!book) return false;
		const current = notes.find((item) => item.id === note.id) ?? note;
		const next = noteColor(color);
		const owner = highlights.find((row) => row.id === highlightId);
		const rows = owner ? groupRows(owner) : [];
		const stale = rows.filter((row) => shouldRecolour(row.color, next));
		if (next === noteColor(current.color) && stale.length === 0) return true;
		const mutation = makeNote(book.id, current.body_md, highlightId, current.id, next);
		const now = new Date(mutation.updated_at).toISOString();
		const previousNotes = notes;
		const previousHighlights = highlights;
		const recoloured = stale.map((row) => ({ ...row, color: next, updated_at: now }));
		const painted = new Map(recoloured.map((row) => [row.id, row]));
		const repainted = rows.filter((row) => painted.has(row.id) || row.id === highlightId);
		notes = notes.map((item) => item.id === current.id ? { ...item, color: next, updated_at: now } : item);
		if (recoloured.length) highlights = highlights.map((row) => painted.get(row.id) ?? row);
		try {
			for (const row of repainted) await repaintAnnotation(painted.get(row.id) ?? row, row);
			await saveMutation(mutation);
			for (const row of recoloured) await saveMutation(highlightWrite(row));
			return true;
		} catch (error) {
			notes = previousNotes;
			highlights = previousHighlights;
			for (const row of repainted) await repaintAnnotation(row, painted.get(row.id) ?? row);
			reportActionError(error);
			return false;
		}
	}

	/** Queued, so a failing flush rollback can never revert an already pushed colour. */
	async function changeNoteColor(note: Note, color: string): Promise<boolean> {
		if (!book || busy || !isMarkColor(color)) return false;
		const highlightId = note.highlight_id;
		if (!highlightId) throw new Error('A comment must stay attached to a highlight.');
		busy = true;
		actionError = '';
		try {
			return await queueWrite(() => changeNoteColorNow(note, highlightId, color));
		} catch (error) {
			reportActionError(error);
			return false;
		} finally {
			busy = false;
		}
	}

	/** `at` bookmarks a specific position (for example a PDF selection) instead of the current location. */
	async function saveBookmark(bookmarkDraft: BookmarkDraft, at: Relocation | null = null) {
		if (!book || !file || !(at ?? location) || !bookmarkDraft || busy || !reader) return;
		busy = true;
		actionError = '';
		const { id, label, editing } = bookmarkDraft;
		const savedLocation = (at ?? location)!;
		try {
			const existing = bookmarks.find((bm) => bm.id === id);
			if (editing && !existing) throw new Error('The bookmark is no longer available.');
			const chapter = chapterTitle(savedLocation.chapter);
			const mutation = existing
				? updateBookmarkLabel(existing, label)
				: makeBookmark(book.id, file.id, savedLocation, label, id, chapter);
			const result = await saveMutation(mutation);
			const now = new Date(mutation.updated_at).toISOString();
			const bookmark: Bookmark = existing
				? { ...existing, label, updated_at: now }
				: {
					id, book_id: book.id, book_file_id: file.id, locator: savedLocation.locator,
					position: savedLocation.fraction, label, chapter,
					created_at: now, updated_at: now, deleted_at: null, rev: 0
				};
			bookmarks = existing ? bookmarks.map((item) => item.id === bookmark.id ? bookmark : item) : [...bookmarks, bookmark];
			savedMessage = result === 'queued' ? m['ux6.queued']() : m['ux6.saved']();
			return true;
		} catch (error) {
			if (error instanceof Error && error.message === 'Bookmark exceeds the server limits.') {
				actionError = m['ux6.limit']();
			} else reportActionError(error);
		} finally {
			busy = false;
		}
	}

	async function removeBookmark(bookmark: Bookmark, options: { confirm?: boolean } = {}) {
		if (busy || (options.confirm !== false && !await confirmAction(m['ux6.delete_confirm']()))) return;
		busy = true;
		actionError = '';
		try {
			const result = await saveMutation(deleteBookmark(bookmark.id));
			bookmarks = bookmarks.filter((item) => item.id !== bookmark.id);
			savedMessage = result === 'queued' ? m['ux6.queued']() : m['ux6.deleted']();
			return true;
		} catch (error) {
			reportActionError(error);
		} finally {
			busy = false;
		}
	}

	async function jumpToBookmark(bookmark: Bookmark) {
		if (!reader || !file || !format || !bookmarkForPosition(bookmark, file.id, format)) {
			actionError = m['ux6.unavailable']();
			return;
		}
		try {
			await reader.goTo(bookmark.locator);
			return true;
		} catch (error) {
			console.error('Could not jump to the saved bookmark', error);
			actionError = m['ux6.jump_failed']();
		}
	}

	async function restoreDeletedAnnotation(
		entry: { kind: 'mark'; row: Highlight; rows?: Highlight[]; notes: Note[] } |
			{ kind: 'bookmark'; row: Bookmark } |
			{ kind: 'note'; row: Note } |
			{ kind: 'insert'; row: PageAnnotation }
	) {
		if (!book || !file || !format || !reader || busy) return false;
		if (entry.row.book_id !== book.id || (entry.kind !== 'note' && entry.row.book_file_id !== file.id)) {
			reportActionError(new Error('Cannot restore an annotation from another file.'));
			return false;
		}
		busy = true;
		actionError = '';
		try {
			const { row } = entry;
			const updated_at = Date.now();
			if (entry.kind === 'mark') {
				const expected = { bookId: book.id, fileId: file.id };
				const rows = entry.rows?.length ? entry.rows : [entry.row];
				if (rows.some((row) => row.book_id !== expected.bookId || row.book_file_id !== expected.fileId)) {
					reportActionError(new Error('Cannot restore an annotation from another file.'));
					return false;
				}
				for (const row of rows) {
					await saveMutation({
						entity: 'highlights', id: row.id, op: 'upsert', updated_at,
						data: { book_id: row.book_id, book_file_id: row.book_file_id, locator: row.locator, position: row.position,
							text: row.text, color: row.color, style: row.style ?? 'highlight', chapter: row.chapter }
					});
					highlights = [...highlights.filter((item) => item.id !== row.id), { ...row, deleted_at: null }];
				}
				for (const note of entry.notes) {
					const highlightId = note.highlight_id ?? entry.row.id;
					await saveMutation(makeNote(book.id, note.body_md, highlightId, note.id, note.color));
					notes = [...notes.filter((item) => item.id !== note.id), { ...note, highlight_id: highlightId, deleted_at: null }];
					if (!rows.some((row) => row.id === highlightId)) {
						const owner = highlights.find((item) => item.id === highlightId);
						if (owner) await repaintAnnotation(owner);
					}
				}
				for (const row of rows) await repaintAnnotation(row);
			} else if (entry.kind === 'bookmark') {
				await saveMutation(updateBookmarkLabel(entry.row, entry.row.label));
				bookmarks = [...bookmarks.filter((item) => item.id !== row.id), { ...entry.row, deleted_at: null }];
			} else if (entry.kind === 'note') {
				if (!entry.row.highlight_id) throw new Error('Cannot restore a comment without a highlight.');
				await saveMutation(makeNote(book.id, entry.row.body_md, entry.row.highlight_id, row.id, entry.row.color));
				notes = [...notes.filter((item) => item.id !== row.id), { ...entry.row, deleted_at: null }];
				const owner = highlights.find((item) => item.id === entry.row.highlight_id);
				if (owner) await repaintAnnotation(owner);
			} else {
				await saveMutation(makePageAnnotation(book.id, file.id, entry.row, entry.row));
				annotationVersion += 1;
				pageAnnotations = [...pageAnnotations.filter((item) => item.id !== row.id), { ...entry.row, deleted_at: null }];
			}
			return true;
		} catch (error) {
			reportActionError(error);
			return false;
		} finally {
			busy = false;
		}
	}

	async function writePageAnnotation(input: PageAnnotationInput, existing?: PageAnnotation) {
		if (!book || !file || !format || busy) return false;
		if ((format === 'pdf') !== (input.locator.type === 'pdf')) {
			actionError = m['ux6.unavailable']();
			return false;
		}
		annotationVersion += 1;
		const version = requestVersion;
		const previous = pageAnnotations;
		busy = true;
		actionError = '';
		try {
			const mutation = makePageAnnotation(book.id, file.id, input, existing);
			if (!('id' in mutation)) throw new Error('Page annotation ID is missing.');
			const now = new Date(mutation.updated_at).toISOString();
			const row: PageAnnotation = {
				...input, id: mutation.id, book_id: book.id, book_file_id: file.id,
				created_at: existing?.created_at ?? now, updated_at: now, deleted_at: null, rev: existing?.rev ?? 0
			};
			pageAnnotations = existing && pageAnnotations.some((item) => item.id === existing.id)
				? pageAnnotations.map((item) => item.id === existing.id ? row : item) : [...pageAnnotations, row];
			await saveMutation(mutation);
			return true;
		} catch (error) {
			if (version === requestVersion) {
				pageAnnotations = previous;
				reportActionError(error);
			}
			return false;
		} finally {
			busy = false;
		}
	}

	async function removePageAnnotation(row: PageAnnotation) {
		if (busy) return false;
		if (row.book_file_id !== file?.id || !pageAnnotations.some((item) => item.id === row.id)) {
			console.error('Rejected unavailable page annotation deletion');
			actionError = m['reader.error.save']();
			return false;
		}
		annotationVersion += 1;
		const version = requestVersion;
		const previous = pageAnnotations;
		busy = true;
		actionError = '';
		pageAnnotations = pageAnnotations.filter((item) => item.id !== row.id);
		try {
			await saveMutation(deletePageAnnotation(row.id));
			return true;
		} catch (error) {
			if (version === requestVersion) {
				pageAnnotations = previous;
				reportActionError(error);
			}
			return false;
		} finally {
			busy = false;
		}
	}

	async function loadWordbookDestinations() {
		if (destinationRequest) return destinationRequest;
		destinationRequest = (async () => {
			try { wordbookDestinations = (await wordbooks.list()).filter((item) => !item.archived); }
			catch (error) {
				console.error('Could not list wordbook destinations', error);
				wordbookError = m['reader.error.save']();
				destinationRequest = null;
			}
		})();
		return destinationRequest;
	}

	async function addToWordbook(chosen: ReaderSelection | null, kind?: EntryKind, destination?: number): Promise<boolean> {
		if (wordbookBusy || !ready || !book || !file) return false;
		wordbookMessage = '';
		wordbookError = '';
		if (!chosen?.text.trim()) {
			wordbookError = m['wordbooks.select']();
			return false;
		}
		const version = requestVersion;
		const input = wordbookEntry(chosen, book, file.id, kind);
		if (destination !== undefined) input.wordbook_id = destination;
		wordbookBusy = true;
		try {
			const saved = await wordbooks.add(input);
			if (version !== requestVersion) return false;
			wordbookMessage = m['wordbooks.added']();
			if (saved.dictionary_warning) wordbookError = m['wordbooks.dictionary_warning']();
			return true;
		} catch (error) {
			console.error('Could not add the selected text to the wordbook', error);
			if (version === requestVersion) wordbookError = m['reader.error.save']();
			return false;
		} finally { wordbookBusy = false; }
	}

	let loaded: {
		version: number; offline: boolean; bookId: number; fileId: number; selectedFile: BookFile; selectedFormat: ReaderFormat;
		source: Blob | ReaderSource; state: Awaited<ReturnType<typeof getBookState>>;
		bookmarkId: string | null; highlightId: string | null; annotationId: string | null;
		context: ReturnType<typeof sourceContext>;
	} | null = null;
	async function attach(surface: HTMLElement): Promise<Reader> {
		if (!loaded) throw new Error('The reader has not loaded.');
		const { version, offline, bookId, fileId, selectedFile, selectedFormat, source, state, bookmarkId, highlightId, annotationId, context } = loaded;
		opening = true;
		try {
			const events: ReaderEvents = {
				relocate: (next) => { if (version === requestVersion) relocate(next); },
				selection: (next) => { if (version === requestVersion && (selectedFormat === 'pdf' || next)) selection = next; },
				activity: () => { if (ready && !document.hidden) sessionClock?.activity(); },
				keyboard: onKeydown,
				error: (error) => {
					console.error('Reader rendering failed', error);
					if (version === requestVersion) actionError = m['reader.error.render']();
				}
			};
			let currentReader = await createReader(selectedFormat, surface, events);
			if (version !== requestVersion) {
				await currentReader.destroy();
				throw new Error('Reader opening was superseded.');
			}
			reader = currentReader;
			const initialTarget = context?.locator ?? context?.fraction ?? (
				state.progress && state.progress.book_file_id === fileId
					? (isPdfLocator(state.progress.locator) ? state.progress.locator : fraction(state.progress.percentage ?? 0))
					: null
			);
			const configurable = currentReader as Reader & {
				configure?: (config: {
					account?: number | null;
					bookId?: number;
					fileId?: number;
					bookTitle?: string;
					initialSettings?: ReaderSettings | null;
					initialTarget?: unknown;
				}) => void;
			};
			configurable.configure?.({
				account: currentAccount(),
				bookId,
				fileId: selectedFile.id,
				bookTitle: book?.title ?? '',
				initialSettings: settings,
				initialTarget
			});
			try {
				await currentReader.open(source);
			} catch (error) {
				if (!isBlob(source) && isReaderSourceError(error) && (error.status === 403 || error.status === 404)) {
					// The server denied the file, so the downloaded copy must not keep working.
					await clearBookReaderCache(currentAccount(), bookId).catch(() => {});
					await removeBook(currentAccount(), bookId).catch((cause) => {
						console.warn('Could not drop the denied offline copy', cause);
					});
					throw error;
				}
				let fallback: Blob | ReaderSource | null = null;
				if (isBlob(source)) {
					if (!offline && offlineAvailable()) {
						fallback = new HttpRangeSource(
							validatedBookFileUrl(bookId, selectedFile, globalThis.location?.origin ?? 'http://localhost'),
							selectedFile,
							fetch,
							currentAccount(),
							{ bookId, fileId: selectedFile.id, bookTitle: book?.title ?? '' }
						);
					}
				} else if (isReaderSourceError(error) && offlineAvailable()) {
					fallback = await loadFile(currentAccount(), bookId, selectedFile, true).catch(() => null);
				}
				if (!fallback) throw error;
				await currentReader.destroy();
				currentReader = await createReader(selectedFormat, surface, events);
				reader = currentReader;
				loaded.source = fallback;
				(currentReader as typeof configurable).configure?.({
					account: currentAccount(),
					bookId,
					fileId: selectedFile.id,
					bookTitle: book?.title ?? '',
					initialSettings: settings,
					initialTarget
				});
				await currentReader.open(fallback);
			}
			if (version !== requestVersion) throw new Error('Reader opening was superseded.');
			await currentReader.applySettings(settings);
			for (const highlight of highlights) {
				const annotation = annotationForReader(highlight, fileId, selectedFormat, notes);
				if (annotation) {
					try {
						await currentReader.addAnnotation(annotation);
					} catch (error) {
						console.error('Could not restore a highlight', error);
						actionError = m['reader.error.render']();
					}
				}
			}
			const progress = state.progress;
			await restorePosition(currentReader, progress, fileId, selectedFormat);
			if (bookmarkId) {
				const requested = bookmarks.find((item) => item.id === bookmarkId);
				if (!requested || !bookmarkForPosition(requested, fileId, selectedFormat)) {
					actionError = m['ux6.unavailable']();
				} else {
					try {
						await currentReader.goTo(requested.locator);
					} catch (error) {
						console.error('Could not open the saved bookmark', error);
						actionError = m['ux6.jump_failed']();
					}
				}
			}
			if (highlightId) {
				const requested = highlights.find((item) => item.id === highlightId);
				const annotation = requested ? annotationForReader(requested, fileId, selectedFormat) : null;
				if (!annotation) {
					actionError = m['ux6.unavailable']();
				} else {
					try {
						await currentReader.goTo(annotation.locator);
					} catch (error) {
						console.error('Could not open the highlight', error);
						actionError = m['ux6.jump_failed']();
					}
				}
			}
			if (annotationId) {
				const requested = pageAnnotations.find((item) => item.id === annotationId);
				if (!requested || (selectedFormat === 'pdf') !== (requested.locator.type === 'pdf')) {
					actionError = m['ux6.unavailable']();
				} else {
					try {
						await currentReader.goTo(requested.locator.type === 'pdf'
							? { type: 'pdf', page: requested.locator.page, rects: [requested.locator.rect] }
							: { type: 'cfi', value: requested.locator.value });
					} catch (error) {
						console.error('Could not open the page annotation', error);
						actionError = m['ux6.jump_failed']();
					}
				}
			}
			if (context) {
				try {
					if (context.locator) {
						try { await currentReader.goTo(context.locator); }
						catch (error) {
							if (context.fraction === null) throw error;
							await currentReader.goTo(context.fraction);
						}
					} else if (context.fraction !== null) {
						await currentReader.goTo(context.fraction);
					} else actionError = m['ux6.unavailable']();
				} catch (error) {
					console.error('Could not open the wordbook source context', error);
					actionError = m['ux6.jump_failed']();
				}
			}
			if (version !== requestVersion) throw new Error('Reader opening was superseded.');
			if (!location) throw new Error('The reader did not report a position.');
			ready = true;
			progressWriter?.schedule(progressMutation(bookId, fileId, browserDeviceId, location));
			sessionClock = new ReadingSessions(bookId, () => location?.fraction ?? 0, (mutation) => sessionWriter.enqueue(mutation));
			if (!document.hidden) sessionClock.start();
			return currentReader;
		} catch (error) {
			if (version === requestVersion) {
				console.error('Could not attach the reader', error);
				loadError = m['reader.error.open']();
			}
			throw error;
		} finally {
			if (version === requestVersion) opening = false;
		}
	}

	function relocate(next: Relocation) {
		location = next;
		if (ready && book && file) {
			selection = null;
			progressWriter?.schedule(progressMutation(book.id, file.id, browserDeviceId, next));
		}
	}
	return {
		get book() { return book; },
		get file() { return file; },
		get format() { return format; },
		get opening() { return opening; },
		get ready() { return ready; },
		get loadError() { return loadError; },
		get actionError() { return actionError; },
		get pendingError() { return pendingError; },
		get savedMessage() { return savedMessage; },
		get wordbookBusy() { return wordbookBusy; },
		get wordbookMessage() { return wordbookMessage; },
		get wordbookError() { return wordbookError; },
		get wordbookDestinations() { return wordbookDestinations; },
		addToWordbook, loadWordbookDestinations,
		get closing() { return closing; },
		get busy() { return busy; },
		get settings() { return settings; },
		get canSaveSettings() { return canSaveSettings; },
		get settingsWarning() { return settingsWarning; },
		get highlights() { return highlights; },
		get notes() { return notes; },
		get pageAnnotations() { return pageAnnotations; },
		get otherPageAnnotations() { return otherPageAnnotations; },
		get bookmarks() { return bookmarks; },
		get location() { return location; },
		get selection() { return selection; },
		get orderedHighlights() { return orderedHighlights; },
		get availableBookmarks() { return availableBookmarks; },
		mount, dispose, beforeNavigate, setDraftGuard, registerDraftGuard, setViewSave, attach, turnPage, goToFraction, goToHighlight, removeHighlight, removeBookmark, jumpToBookmark, retryWrites, applySettings, saveSettings, addHighlight, saveNote,
		addPageAnnotation: (input: PageAnnotationInput) => writePageAnnotation(input),
		updatePageAnnotation: (row: PageAnnotation, patch: Partial<PageAnnotationInput>) => {
			const input = { ...row, ...patch };
			if (row.book_file_id !== file?.id || !pageAnnotations.some((item) => item.id === row.id) || !validatePageAnnotationInput(input)) {
				console.error('Rejected invalid page annotation update');
				actionError = m['reader.error.save']();
				return Promise.resolve(false);
			}
			return writePageAnnotation(input, row);
		},
		removePageAnnotation,
		restoreDeletedAnnotation,
		restorePageAnnotation: (row: PageAnnotation) => {
			if (row.book_id !== book?.id || row.book_file_id !== file?.id ||
				pageAnnotations.some((item) => item.id === row.id)) {
				console.error('Rejected unavailable page annotation restoration');
				actionError = m['reader.error.save']();
				return Promise.resolve(false);
			}
			return writePageAnnotation(row, row);
		},
		close: closeReader,
		retry: () => { const p = params(); return openBook(p.bookId, p.fileId, p.bookmarkId, p.highlightId, p.annotationId, p.contextLocator, p.contextFraction, p.localHash); },
		updateHighlight: changeHighlight,
		flushNoteDraft,
		deleteNote,
		updateNoteColor: changeNoteColor,
		addBookmark: (input: { label: string; id?: string; at?: Relocation }) => saveBookmark({ id: input.id ?? uuidv7(), label: input.label, original: '', editing: false }, input.at ?? null),
		updateBookmark: (bookmark: Bookmark, input: { label: string }) => saveBookmark({ id: bookmark.id, label: input.label, original: bookmark.label, editing: true }),
		relocate
	};
}

export type ReaderController = ReturnType<typeof createReaderController>;
