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
import { annotationForReader, chapterTitle, deleteAnnotation, highlightColor, isMarkColor, isNoteRow, makeHighlight, markGroup, noteColor, sameReflowRange, type MarkColor, type NoteColor } from '#lib/reader/annotations.js';
import { bookmarkForPosition, deleteBookmark, makeBookmark, updateBookmarkLabel } from '#lib/reader/bookmarks.js';
import { fraction, progressMutation, restorePosition } from '#lib/reader/progress.js';
import { ReadingSessions, SessionWriter } from '#lib/reader/sessions.js';
import { clearBookReaderCache } from '#lib/reader/range-cache.js';
import { DEFAULT_SETTINGS, isReaderSettings, loadReaderSettings, mergeBookSettings } from '#lib/reader/settings.js';
import { isLocatorForFormat, isPdfLocator, type AnnotationFragment, type Bookmark, type Highlight, type HighlightStyle, type Reader, type ReaderEvents, type ReaderFormat, type ReaderLocator, type ReaderSelection, type ReaderSettings, type Relocation } from '#lib/reader/types.js';
import { HttpRangeSource, isBlob, isReaderSourceError, type ReaderSource } from '#lib/reader/source.js';
import {
	currentAccount, DurableProgressWriter, offlineAvailable, offlineStatus, readerOpened, saveMutation, syncNow
} from '#lib/sync/client.js';
import { downloadedFile, OfflineStorageError, removeBook } from '#lib/sync/db.js';
import { loadBook as loadOfflineBook, loadFile, loadReaderState } from '#lib/sync/library.js';
import { flushReaderWrites } from './flush.js';
import { PeriodicProgressWriter } from './progress-gate.js';
import { pdfSettingsForScope, initialPdfSettings } from './pdf-settings.js';
import { wordbooks, type EntryKind, type Wordbook } from '#lib/wordbooks/api.js';
import { wordbookEntry } from '../wordbook-selection.js';
import { sourceContext } from '../source-context.js';
import { makeLocalSource } from '../local-source.js';
import { localFileFor } from '#lib/local-books/session.js';
import { LocalProgressWriter } from '#lib/local-books/queue.js';

export interface NoteDraft {
	/** Annotation id: the highlight row that owns the comment body. */
	id: string;
	highlightId: string;
	body: string;
	original: string;
	editing: boolean;
	/** Image attachment hash, or null for a text-only note. */
	assetSha256?: string | null;
	/** Image hash when the card opened, so a close flushes only real changes. */
	originalAsset?: string | null;
	/** Sticky-note tint preset, which is the annotation's only colour. */
	color?: string;
}

export interface BookmarkDraft {
	id: string;
	label: string;
	original: string;
	editing: boolean;
}

export type ActiveAnnotationKind = 'mark';

/** The annotation the current page follows while the annotations sidebar is open. */
export interface ActiveAnnotation {
	readonly id: string;
	readonly kind: ActiveAnnotationKind;
}

/** One annotation write: the live row plus the rollback information for a cancelled comment. */
export type HighlightWriteResult = Highlight & {
	/** Snapshot of the row this write updated in place; null when a new row was created. */
	absorbed: Highlight | null;
	/** Every live row before the write, restored when an empty comment is cancelled. */
	before: Highlight[];
};

/** One URL-driven annotation jump, numbered so a sidebar can reveal each request exactly once. */
export interface RevealRequest extends ActiveAnnotation {
	readonly seq: number;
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
	let location = $state<Relocation | null>(null);
	let selection = $state<ReaderSelection | null>(null);
	let activeAnnotation = $state<ActiveAnnotation | null>(null);
	let revealRequest = $state<RevealRequest | null>(null);
	let revealSeq = 0;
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
			syncing = status.syncing;
		});
		const activity = () => { if (ready && !document.hidden) sessionClock?.activity(); };
		const visibility = () => {
			if (!ready) return;
			if (document.hidden) {
				sessionClock?.pause();
				if (!closing) void saveView().catch(reportPendingError);
				flushInBackground();
			} else {
				sessionClock?.resume();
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
		activeAnnotation = null;
		revealRequest = null;
		highlights = [];
		bookmarks = [];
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

	/**
	 * The live reflow row whose CFI string equals `locator`, or null. Exact-range lookups still use
	 * this predicate; overlap resolution goes through `Reader.subtractAnnotation` instead.
	 */
	function findMarkAt(locator: JsonValue): Highlight | null {
		const activeFileId = file?.id;
		if (activeFileId === undefined) return null;
		return highlights.find((row) => !row.deleted_at && row.book_file_id === activeFileId &&
			sameReflowRange(row.locator, locator)) ?? null;
	}

	/** The live rows of the open file that paint text ink: comments never take part in exclusivity. */
	function markRows(): Highlight[] {
		const activeFileId = file?.id;
		const activeFormat = format;
		if (activeFileId === undefined || !activeFormat) return [];
		return highlights.filter((row) => !row.deleted_at && row.book_file_id === activeFileId &&
			isLocatorForFormat(row.locator, activeFormat) && !isNoteRow(row) && !hasNote(row));
	}

	/** A row with a comment body or image. Notes are never split by a newer mark. */
	function hasNote(row: Highlight): boolean {
		return row.body_md.trim() !== '' || !!row.asset_sha256;
	}

	/** Creates a highlight and returns the live row plus the row it absorbed, or null when nothing was saved. */
	async function addHighlight(
		chosenSelection: ReaderSelection | null = selection,
		color: MarkColor = 'yellow',
		style: HighlightStyle = 'highlight'
	): Promise<HighlightWriteResult | null> {
		if (!book || !file || !format || !reader || busy) return null;
		const chosen = chosenSelection ?? (format === 'cbz' && location ? { ...location, text: '' } : null);
		if (!chosen) {
			actionError = m['reader.error.selection']();
			return null;
		}
		const activeBook = book;
		const activeFile = file;
		const activeFormat = format;
		const activeReader = reader;
		busy = true;
		actionError = '';
		const snapshot = highlights;
		const created: Highlight[] = [];
		try {
			// One mark per range: every other live row is split around the new range, so a second effect
			// on the same text replaces the first instead of stacking on it.
			const covered: Highlight[] = [];
			const trimmed: { row: Highlight; rest: AnnotationFragment[] }[] = [];
			for (const row of markRows()) {
				const rest = await activeReader.subtractAnnotation(row.locator as ReaderLocator, chosen.locator);
				if (rest === null) continue;
				if (rest.length === 0) covered.push(row);
				else trimmed.push({ row, rest });
			}
			const primary: Highlight | null = covered[0] ?? null;
			const nextColor = highlightColor(color);
			let result: Highlight;
			if (primary) {
				const chapter = chapterTitle(chosen.chapter || primary.chapter);
				await saveMutation(highlightWrite(primary, {
					locator: chosen.locator, text: chosen.text, position: chosen.fraction, color: nextColor, style, chapter
				}));
				const updated: Highlight = {
					...primary, locator: chosen.locator, text: chosen.text, position: chosen.fraction,
					color: nextColor, style, chapter
				};
				highlights = highlights.map((row) => row.id === updated.id ? updated : row);
				await repaintAnnotation(updated, primary);
				result = updated;
			} else {
				const mutation = makeHighlight(activeBook.id, activeFile.id, chosen, color, undefined, style);
				if (!('id' in mutation)) throw new Error('Highlight ID is missing.');
				await saveMutation(mutation);
				const now = new Date(mutation.updated_at).toISOString();
				const highlight: Highlight = {
					id: mutation.id, book_id: activeBook.id, book_file_id: activeFile.id, locator: chosen.locator,
					position: chosen.fraction, text: chosen.text, body_md: '', asset_sha256: null, color: nextColor, style,
					chapter: chapterTitle(chosen.chapter), created_at: now, updated_at: now, deleted_at: null, rev: 0
				};
				highlights = [...highlights, highlight];
				created.push(highlight);
				const annotation = annotationForReader(highlight, activeFile.id, activeFormat);
				if (annotation) await activeReader.addAnnotation(annotation);
				result = highlight;
			}
			// Rows fully covered by the new range are absorbed.
			for (const row of covered) {
				if (row.id === primary?.id) continue;
				await removeRow(row);
			}
			for (const item of trimmed) {
				if (item.row.id === primary?.id) continue;
				await applyRemainder(item.row, item.rest, created);
			}
			return { ...result, absorbed: primary, before: snapshot };
		} catch (error) {
			await rollback(snapshot, created);
			if (error instanceof Error && error.message === 'Highlight exceeds the server limits.') {
				actionError = m['reader.error.limit']();
			} else reportActionError(error);
			return null;
		} finally {
			busy = false;
		}
	}

	/**
	 * Creates one standalone comment row anchored on `chosenSelection`. It never joins the exclusive
	 * text marks: the range keeps whatever highlight, underline or strikeout already paints it.
	 */
	async function addNote(
		chosenSelection: ReaderSelection | null = selection,
		color: MarkColor = 'yellow'
	): Promise<Highlight | null> {
		if (!book || !file || !format || !reader || busy) return null;
		if (!chosenSelection) {
			actionError = m['reader.error.selection']();
			return null;
		}
		const activeBook = book;
		const activeFile = file;
		const activeFormat = format;
		const activeReader = reader;
		const anchored: ReaderSelection = {
			...chosenSelection,
			locator: { ...chosenSelection.locator, note: true } as ReaderLocator
		};
		busy = true;
		actionError = '';
		const snapshot = highlights;
		const created: Highlight[] = [];
		try {
			const mutation = makeHighlight(activeBook.id, activeFile.id, anchored, color, undefined, 'highlight');
			if (!('id' in mutation)) throw new Error('Highlight ID is missing.');
			await saveMutation(mutation);
			const now = new Date(mutation.updated_at).toISOString();
			const highlight: Highlight = {
				id: mutation.id, book_id: activeBook.id, book_file_id: activeFile.id, locator: anchored.locator,
				position: anchored.fraction, text: anchored.text, body_md: '', asset_sha256: null, color: highlightColor(color),
				style: 'highlight', chapter: chapterTitle(anchored.chapter), created_at: now, updated_at: now, deleted_at: null, rev: 0
			};
			highlights = [...highlights, highlight];
			created.push(highlight);
			const annotation = annotationForReader(highlight, activeFile.id, activeFormat);
			if (annotation) await activeReader.addAnnotation(annotation);
			return highlight;
		} catch (error) {
			await rollback(snapshot, created);
			if (error instanceof Error && error.message === 'Highlight exceeds the server limits.') {
				actionError = m['reader.error.limit']();
			} else reportActionError(error);
			return null;
		} finally {
			busy = false;
		}
	}

	/** Removes one row from local state, the reader and the outbox. */
	async function removeRow(row: Highlight): Promise<void> {
		highlights = highlights.filter((item) => item.id !== row.id);
		await forgetAnnotation(row);
		await saveMutation(deleteAnnotation(row.id));
	}

	/**
	 * Applies one set-difference remainder: a single piece shrinks the row in place, two pieces keep
	 * the row id on the left and create a second plain row for the right.
	 */
	async function applyRemainder(row: Highlight, rest: AnnotationFragment[], created: Highlight[] = []): Promise<void> {
		if (!book || !file || !format || !reader) return;
		const [first, ...extras] = rest;
		if (!first) {
			await removeRow(row);
			return;
		}
		const text = first.text ?? row.text;
		const updated: Highlight = { ...row, locator: first.locator, text };
		await saveMutation(highlightWrite(row, { locator: first.locator, text }));
		highlights = highlights.map((item) => item.id === row.id ? updated : item);
		await repaintAnnotation(updated, row);
		for (const fragment of extras) {
			const selection: ReaderSelection = {
				text: fragment.text ?? row.text, fraction: row.position, locator: fragment.locator,
				...(row.chapter ? { chapter: row.chapter } : {})
			};
			const mutation = makeHighlight(book.id, file.id, selection, row.color, undefined, row.style ?? 'highlight', '', null);
			if (!('id' in mutation)) throw new Error('Highlight ID is missing.');
			await saveMutation(mutation);
			const now = new Date(mutation.updated_at).toISOString();
			const extra: Highlight = {
				...row, id: mutation.id, locator: fragment.locator, text: selection.text,
				body_md: '', asset_sha256: null, created_at: now, updated_at: now, rev: 0
			};
			highlights = [...highlights, extra];
			created.push(extra);
			const annotation = annotationForReader(extra, file.id, format);
			if (annotation) await reader.addAnnotation(annotation);
		}
	}

	/** Converts the changed row into the only mark of its new effect on the text it covers. */
	async function normalizeStyleChange(changed: Highlight): Promise<void> {
		if (!reader || !file || !format) return;
		const others = markRows().filter((row) => row.id !== changed.id);
		for (const row of others) {
			const rest = await reader.subtractAnnotation(row.locator as ReaderLocator, changed.locator as ReaderLocator);
			if (rest === null) continue;
			await applyRemainder(row, rest);
		}
	}

	/** Best-effort restore of a snapshot after a failed multi-row write. */
	async function rollback(snapshot: Highlight[], created: Highlight[]): Promise<void> {
		highlights = snapshot;
		if (!file || !format || !reader) return;
		for (const row of created) await forgetAnnotation(row).catch(() => {});
		for (const row of snapshot) {
			const annotation = annotationForReader(row, file.id, format);
			if (annotation) await reader.addAnnotation(annotation).catch(() => {});
		}
	}

	/** Rewrites local rows, reader paint and the outbox so they match `snapshot`. */
	async function applySnapshot(snapshot: Highlight[]): Promise<void> {
		if (!reader || !file || !format) return;
		const wanted = new Map(snapshot.map((row) => [row.id, row]));
		for (const row of [...highlights]) {
			if (wanted.has(row.id)) continue;
			highlights = highlights.filter((item) => item.id !== row.id);
			await forgetAnnotation(row);
			await saveMutation(deleteAnnotation(row.id));
		}
		for (const row of snapshot) {
			const live = highlights.find((item) => item.id === row.id);
			if (!live) {
				highlights = [...highlights, row];
				await saveMutation(highlightWrite(row));
				const annotation = annotationForReader(row, file.id, format);
				if (annotation) await reader.addAnnotation(annotation);
				continue;
			}
			if (sameRow(live, row)) continue;
			await saveMutation(highlightWrite(live, {
				locator: row.locator as ReaderLocator, text: row.text, position: row.position,
				color: row.color, style: row.style, chapter: row.chapter,
				body: row.body_md, assetSha256: row.asset_sha256 ?? null
			}));
			const restored: Highlight = {
				...live, locator: row.locator, text: row.text, position: row.position,
				color: row.color, style: row.style, chapter: row.chapter,
				body_md: row.body_md, asset_sha256: row.asset_sha256 ?? null
			};
			highlights = highlights.map((item) => item.id === restored.id ? restored : item);
			await repaintAnnotation(restored, live);
		}
	}

	function sameRow(a: Highlight, b: Highlight): boolean {
		return a.text === b.text && a.position === b.position && a.color === b.color &&
			a.style === b.style && a.chapter === b.chapter && a.body_md === b.body_md &&
			(a.asset_sha256 ?? null) === (b.asset_sha256 ?? null) &&
			JSON.stringify(a.locator) === JSON.stringify(b.locator);
	}

	/** Restores every annotation to the snapshot taken before an empty comment was created. */
	async function restoreHighlights(snapshot: Highlight[]): Promise<boolean> {
		if (!reader || !file || !format || busy) return false;
		busy = true;
		actionError = '';
		try {
			await queueWrite(() => applySnapshot(snapshot));
			return true;
		} catch (error) {
			reportActionError(error);
			return false;
		} finally {
			busy = false;
		}
	}

	/** Pushes the new colour/style, then repaints from the old row to the new one. */
	async function changeHighlightNow(highlight: Highlight, patch: { color?: string; style?: HighlightStyle }) {
		if (patch.color !== undefined && !isMarkColor(patch.color)) throw new Error('Invalid highlight color.');
		// The live row, not the caller's snapshot: a comment body saved after it was captured must survive.
		const current = highlights.find((item) => item.id === highlight.id) ?? highlight;
		const nextColor = patch.color === undefined ? current.color : highlightColor(patch.color);
		const style = patch.style ?? current.style ?? 'highlight';
		const styleChanged = style !== (current.style ?? 'highlight');
		await saveMutation(highlightWrite(current, { color: nextColor, style }));
		const updated = { ...current, color: nextColor, style };
		highlights = highlights.map((item) => item.id === updated.id ? updated : item);
		await repaintAnnotation(updated, current);
		// Converting an effect must not leave a second mark of the new effect on the same text.
		if (styleChanged) await normalizeStyleChange(updated);
		return true;
	}

	/**
	 * Puts one mark back to an appearance it held before, used when a cancelled comment recoloured
	 * a pre-existing row in place. Queued like a colour change, so it never interleaves with a
	 * flush rollback, and it reads the live row so a body saved meanwhile survives.
	 */
	async function updateMarkAppearance(markId: string, color: string, style: HighlightStyle): Promise<boolean> {
		if (!reader || !file || !format || busy) return false;
		busy = true;
		actionError = '';
		try {
			if (!isMarkColor(color)) throw new Error('Invalid highlight color.');
			return await queueWrite(async () => {
				const current = highlights.find((row) => row.id === markId && !row.deleted_at);
				if (!current) return false;
				const nextColor = highlightColor(color);
				if (current.color === nextColor && (current.style ?? 'highlight') === style) return true;
				await saveMutation(highlightWrite(current, { color: nextColor, style }));
				const restored: Highlight = { ...current, color: nextColor, style };
				highlights = highlights.map((row) => row.id === restored.id ? restored : row);
				await repaintAnnotation(restored, current);
				return true;
			});
		} catch (error) {
			reportActionError(error);
			return false;
		} finally {
			busy = false;
		}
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

	/** Upsert mutation for an existing highlight row, optionally with a new range, appearance or body. */
	function highlightWrite(highlight: Highlight, patch: {
		color?: string; style?: HighlightStyle; body?: string;
		locator?: ReaderLocator; text?: string; position?: number; chapter?: string | null;
		assetSha256?: string | null;
	} = {}): Mutation {
		const body = patch.body ?? highlight.body_md;
		if (new TextEncoder().encode(body).length > 64 * 1024) throw new Error('Highlight exceeds the server limits.');
		return {
			entity: 'highlights', id: highlight.id, op: 'upsert', updated_at: Date.now(),
			data: {
				book_id: highlight.book_id, book_file_id: highlight.book_file_id,
				locator: patch.locator ?? highlight.locator,
				position: patch.position ?? highlight.position,
				text: patch.text ?? highlight.text,
				body_md: body,
				asset_sha256: patch.assetSha256 !== undefined ? (patch.assetSha256 ?? '') : (highlight.asset_sha256 ?? ''),
				color: patch.color ?? highlight.color, style: patch.style ?? highlight.style ?? 'highlight',
				chapter: patch.chapter !== undefined ? patch.chapter : highlight.chapter
			}
		};
	}

	/** Repaints one highlight row in the reader, ignoring the annotation built from `previous`. */
	async function repaintAnnotation(highlight: Highlight, previous?: Highlight): Promise<void> {
		if (!reader || !file || !format) return;
		const before = annotationForReader(previous ?? highlight, file.id, format);
		if (before) await reader.removeAnnotation(before);
		const next = annotationForReader(highlight, file.id, format);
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
	 * Deletes one annotation as a unit: every highlight row of its group, so a multi-page PDF
	 * comment never leaves an orphan part behind. The comment body lives on the group owner row,
	 * so it goes with that row. Local state and the reader annotations drop before the outbox
	 * push; a rejected push restores them.
	 */
	async function deleteHighlightNow(highlight: Highlight): Promise<boolean> {
		const rows = groupRows(highlight);
		const ids = new Set(rows.map((row) => row.id));
		const previousHighlights = highlights;
		highlights = highlights.filter((row) => !ids.has(row.id));
		for (const row of rows) await forgetAnnotation(row);
		try {
			for (const row of rows) await saveMutation(deleteAnnotation(row.id));
			return true;
		} catch (error) {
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

	/** Confirmed deletion shared by plain marks and comments. */
	async function removeHighlight(highlight: Highlight, options: { confirm?: boolean } = {}) {
		if (!reader || !file || !format || busy) return;
		const commented = groupRows(highlight).some((row) => row.body_md.trim() || row.asset_sha256);
		const confirmText = commented
			? m['reader.annotations.delete_comment_confirm']()
			: m['reader.annotations.delete_highlight_confirm']();
		if (options.confirm !== false && !await confirmAction(confirmText)) return;
		const previousActive = activeAnnotation;
		busy = true;
		actionError = '';
		try {
			const removed = await deleteHighlight(highlight);
			if (!removed) activeAnnotation = previousActive;
			else if (previousActive?.id === highlight.id) activeAnnotation = null;
			return removed;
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
	 * Jumps to a stored lookup source inside the open book. A source from another file (or a locator
	 * of the other format) is refused so the caller can open the full context page instead.
	 */
	async function goToSource(source: { book_file_id: number | null; locator: JsonValue; fraction: number }): Promise<boolean> {
		if (!reader || !file || !format) return false;
		if (source.book_file_id !== file.id || !isLocatorForFormat(source.locator, format)) return false;
		try {
			await reader.goTo(source.locator);
			return true;
		} catch (error) {
			console.error('Could not navigate to the lookup source', error);
			actionError = m['reader.error.render']();
			return false;
		}
	}

	/**
	 * Writes one comment body onto the highlight row that owns it, in a single upsert that also
	 * carries the colour. Every other part of a grouped PDF comment moves to that colour, so one
	 * annotation never paints two hues. A rejected push restores the snapshot and repaints the rows.
	 */
	async function writeNoteDraftNow(draft: NoteDraft): Promise<boolean> {
		if (!book || !file || !format) return false;
		const highlight = highlights.find((row) => row.id === draft.highlightId);
		if (!highlight) return false;
		// A blank body writes nothing: a saved comment keeps the stored body, and a brand-new one
		// leaves the mark to the view that created it. An image alone still counts as content.
		if (!draft.body.trim() && !draft.assetSha256) return true;
		const color = noteColor(draft.color);
		const now = new Date().toISOString();
		const owner: Highlight = { ...highlight, body_md: draft.body, asset_sha256: draft.assetSha256 ?? null, color, updated_at: now };
		const previousHighlights = highlights;
		const rows = groupRows(highlight);
		const recoloured = rows
			.filter((row) => row.id !== owner.id && row.color !== color)
			.map((row) => ({ ...row, color, updated_at: now }));
		const painted = new Map([[owner.id, owner], ...recoloured.map((row) => [row.id, row] as const)]);
		const repainted = rows.filter((row) => painted.has(row.id));
		highlights = highlights.map((row) => painted.get(row.id) ?? row);
		try {
			for (const row of repainted) await repaintAnnotation(painted.get(row.id)!, row);
			for (const row of [owner, ...recoloured]) await saveMutation(highlightWrite(row));
			return true;
		} catch (error) {
			highlights = previousHighlights;
			for (const row of repainted) await repaintAnnotation(row, painted.get(row.id)!);
			// An oversized body reaches saveNote so its limit message wins over the generic one.
			if (error instanceof Error && error.message === 'Highlight exceeds the server limits.') throw error;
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
			if (error instanceof Error && error.message === 'Highlight exceeds the server limits.') {
				actionError = m['reader.error.limit']();
			} else reportActionError(error);
			return false;
		} finally {
			busy = false;
		}
	}

	/** One annotation, one delete: a comment deletes its whole highlight group after one confirm. */
	async function deleteNote(highlight: Highlight, options: { confirm?: boolean } = {}): Promise<boolean> {
		return await removeHighlight(highlight, options) === true;
	}

	/**
	 * Moves the annotation and every part of its group to one colour. State is read inside the
	 * queue so a preceding flush has already restored its own snapshot. A rejected push restores
	 * the snapshot and repaints the rows.
	 */
	async function changeNoteColorNow(highlight: Highlight, color: NoteColor): Promise<boolean> {
		const owner = highlights.find((row) => row.id === highlight.id);
		if (!owner) return false;
		const rows = groupRows(owner);
		const stale = rows.filter((row) => row.color !== color);
		if (owner.color === color && stale.length === 0) return true;
		const now = new Date().toISOString();
		const previousHighlights = highlights;
		const next: Highlight = { ...owner, color, updated_at: now };
		const recoloured = stale.filter((row) => row.id !== owner.id).map((row) => ({ ...row, color, updated_at: now }));
		const painted = new Map([[next.id, next], ...recoloured.map((row) => [row.id, row] as const)]);
		const repainted = rows.filter((row) => painted.has(row.id));
		highlights = highlights.map((row) => painted.get(row.id) ?? row);
		try {
			for (const row of repainted) await repaintAnnotation(painted.get(row.id)!, row);
			for (const row of [next, ...recoloured]) await saveMutation(highlightWrite(row));
			return true;
		} catch (error) {
			highlights = previousHighlights;
			for (const row of repainted) await repaintAnnotation(row, painted.get(row.id)!);
			reportActionError(error);
			return false;
		}
	}

	/** Queued, so a failing flush rollback can never revert an already pushed colour. */
	async function changeNoteColor(highlight: Highlight, color: string): Promise<boolean> {
		if (busy || !isMarkColor(color)) return false;
		busy = true;
		actionError = '';
		try {
			return await queueWrite(() => changeNoteColorNow(highlight, noteColor(color)));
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
		entry: { kind: 'mark'; row: Highlight; rows?: Highlight[] } |
			{ kind: 'bookmark'; row: Bookmark }
	) {
		if (!book || !file || !format || !reader || busy) return false;
		if (entry.row.book_id !== book.id || entry.row.book_file_id !== file.id) {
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
							text: row.text, body_md: row.body_md, asset_sha256: row.asset_sha256 ?? '', color: row.color, style: row.style ?? 'highlight', chapter: row.chapter }
					});
					highlights = [...highlights.filter((item) => item.id !== row.id), { ...row, deleted_at: null }];
				}
				for (const row of rows) await repaintAnnotation(row);
			} else if (entry.kind === 'bookmark') {
				await saveMutation(updateBookmarkLabel(entry.row, entry.row.label));
				bookmarks = [...bookmarks.filter((item) => item.id !== row.id), { ...entry.row, deleted_at: null }];
			}
			return true;
		} catch (error) {
			reportActionError(error);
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
				const annotation = annotationForReader(highlight, fileId, selectedFormat);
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
				if (!annotation || !requested) {
					actionError = m['ux6.unavailable']();
				} else {
					try {
						await currentReader.goTo(annotation.locator);
						activeAnnotation = { id: requested.id, kind: 'mark' };
						revealRequest = { id: requested.id, kind: 'mark', seq: ++revealSeq };
					} catch (error) {
						console.error('Could not open the highlight', error);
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
		get bookmarks() { return bookmarks; },
		get location() { return location; },
		get selection() { return selection; },
		get activeAnnotation() { return activeAnnotation; },
		setActiveAnnotation(value: ActiveAnnotation | null) { activeAnnotation = value; },
		get revealRequest() { return revealRequest; },
		get orderedHighlights() { return orderedHighlights; },
		get availableBookmarks() { return availableBookmarks; },
		mount, dispose, beforeNavigate, setDraftGuard, registerDraftGuard, setViewSave, attach, turnPage, goToFraction, goToHighlight, goToSource, removeHighlight, removeBookmark, jumpToBookmark, retryWrites, applySettings, saveSettings, addHighlight, addNote, findMarkAt, updateMarkAppearance, restoreHighlights, saveNote,
		restoreDeletedAnnotation,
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
