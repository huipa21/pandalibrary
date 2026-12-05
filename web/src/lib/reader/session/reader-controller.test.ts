import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { writable } from 'svelte/store';
import { confirmAction } from '#lib/shell/confirmation.js';
import { goto } from '$app/navigation';
import { getBook } from '#lib/catalog/api.js';
import { downloadBookFile, getBookState, getSettings } from '../api.js';
import { createReader } from '../index.js';
import { currentAccount, offlineAvailable, offlineStatus, saveMutation } from '#lib/sync/client.js';
import { downloadedFile } from '#lib/sync/db.js';
import { loadBook as loadSavedBook, loadFile, loadReaderState } from '#lib/sync/library.js';
import { readerState } from '#lib/sync/state.js';
import type { Book } from '#lib/catalog/types.js';
import type { BookState, Highlight, PageAnnotationInput, ReaderEvents, Setting } from '../types.js';
import * as m from '#lib/paraglide/messages.js';
import { createReaderController } from './reader-controller.svelte.js';
import { wordbooks } from '#lib/wordbooks/api.js';
import type { WordbookEntry } from '#lib/wordbooks/api.js';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('#lib/shell/confirmation.js', async (original) => ({
	...(await original() as typeof import('#lib/shell/confirmation.js')),
	confirmAction: vi.fn(async () => true)
}));
vi.mock('#lib/catalog/api.js', () => ({ getBook: vi.fn() }));
vi.mock('../api.js', async (original) => ({
	...(await original() as typeof import('../api.js')),
	deviceId: () => 'test-device',
	downloadBookFile: vi.fn(),
	getBookState: vi.fn(),
	getSettings: vi.fn()
}));
vi.mock('../index.js', async () => ({
	createReader: vi.fn(),
	readerFormat: (await import('../types.js')).readerFormat
}));
vi.mock('#lib/sync/db.js', async (original) => ({
	...(await original() as typeof import('#lib/sync/db.js')),
	downloadedFile: vi.fn()
}));
vi.mock('#lib/sync/library.js', async (original) => ({
	...(await original() as typeof import('#lib/sync/library.js')),
	loadBook: vi.fn(),
	loadFile: vi.fn(),
	loadReaderState: vi.fn()
}));
vi.mock('#lib/sync/client.js', () => ({
	currentAccount: vi.fn(() => 1),
	offlineAvailable: vi.fn(() => false),
	offlineStatus: writable({ online: true, error: false, pending: 0, syncing: false }),
	readerOpened: () => () => {},
	saveMutation: vi.fn(),
	syncNow: vi.fn(),
	DurableProgressWriter: class {
		schedule() {}
		async flush() {}
	}
}));
vi.mock('#lib/sync/state.js', () => ({ readerState: vi.fn() }));
vi.mock('#lib/wordbooks/api.js', () => ({ wordbooks: { add: vi.fn(), list: vi.fn() } }));

const book: Book = {
	owner_id: null, visibility: 'library', can_manage_visibility: false,
	id: 21, library_id: 1, title: 'PDF', sort_title: 'PDF', subtitle: null, description: null,
	language: 'en', publisher: null, published_date: null, page_count: null, cover_url: null,
	cover_source: null, authors: [], series: null, tags: [], identifiers: [], genres: [], moods: [], age_rating: null, content_rating: null, ratings: [], field_sources: [],
	files: [{ id: 31, format: 'pdf', size_bytes: 0, download_url: `/api/v1/books/21/files/31?v=${'a'.repeat(64)}`, original_filename: 'book.pdf', created_at: '' }],
	created_at: '', updated_at: ''
};
const input: PageAnnotationInput = {
	kind: 'text', locator: { type: 'pdf', page: 1, rect: { x: 0.1, y: 0.1, width: 0.2, height: 0.1 } },
	position: 0, data: { text: 'Note', color: '#112233', size: 0.02 }
};
const empty: BookState = { user_book: null, progress: null, highlights: [], bookmarks: [], page_annotations: [] };
const params = () => ({ bookId: '21', fileId: '31', bookmarkId: null, highlightId: null });

beforeEach(() => {
	vi.clearAllMocks();
	vi.mocked(confirmAction).mockResolvedValue(true);
	vi.mocked(getBook).mockResolvedValue(book);
	vi.mocked(getBookState).mockResolvedValue(empty);
	vi.mocked(getSettings).mockResolvedValue([]);
	vi.mocked(downloadBookFile).mockResolvedValue(new Blob());
	vi.mocked(saveMutation).mockResolvedValue('applied');
	vi.mocked(offlineAvailable).mockReturnValue(false);
	vi.mocked(currentAccount).mockReturnValue(1);
	offlineStatus.set({ account: 1, available: true, online: true, pending: 0, issues: 0, syncing: false, error: false });
});

afterEach(() => vi.unstubAllGlobals());

describe('reader controller PDF extensions', () => {
	it('opens online from a saved file instead of the HTTP range source', async () => {
		const saved = new Blob(['saved'], { type: 'application/pdf' });
		vi.mocked(offlineAvailable).mockReturnValue(true);
		vi.mocked(downloadedFile).mockResolvedValue(saved);
		vi.mocked(loadSavedBook).mockResolvedValue({ book, offline: false });
		vi.mocked(loadReaderState).mockResolvedValue({ state: empty, settings: [] });
		let events!: ReaderEvents;
		const reader = {
			open: vi.fn(async () => events.relocate({ fraction: 0, locator: { type: 'pdf', page: 1 } })),
			applySettings: vi.fn(), addAnnotation: vi.fn(), removeAnnotation: vi.fn(),
			destroy: vi.fn(async () => {}), goTo: vi.fn(), previous: vi.fn(), next: vi.fn()
		};
		vi.mocked(createReader).mockImplementation(async (_format, _surface, next) => {
			events = next;
			return reader;
		});
		const controller = createReaderController(params);
		await controller.retry();
		vi.stubGlobal('document', { hidden: true });
		await controller.attach({} as HTMLElement);
		expect(downloadedFile).toHaveBeenCalledWith(1, 21, book.files[0]);
		expect(reader.open).toHaveBeenCalledWith(saved);
		expect(loadFile).not.toHaveBeenCalled();
		controller.dispose();
	});

	async function wordbookController(contextLocator?: string, contextFraction?: string) {
		let events: ReaderEvents;
		const reader = {
			open: vi.fn(), applySettings: vi.fn(), addAnnotation: vi.fn(), removeAnnotation: vi.fn(), destroy: vi.fn(async () => {}),
			goTo: vi.fn(async () => events.relocate({ fraction: 0, locator: { type: 'pdf', page: 1 } })),
			previous: vi.fn(), next: vi.fn()
		};
		vi.mocked(createReader).mockImplementation(async (_format, _surface, next) => { events = next; return reader; });
		const controller = createReaderController(() => ({ ...params(), contextLocator, contextFraction }));
		await controller.retry();
		vi.stubGlobal('document', { hidden: true });
		await controller.attach({} as HTMLElement);
		return { controller, reader };
	}

	it('persists one captured default collection, guards double clicks and reports enrichment warnings only after saving', async () => {
		const { controller } = await wordbookController();
		let release!: (entry: WordbookEntry) => void;
		vi.mocked(wordbooks.add).mockImplementation(() => new Promise((resolve) => { release = resolve; }));
		const chosen = { text: 'two words', fraction: 0.25, locator: { type: 'pdf' as const, page: 2 } };
		const saving = controller.addToWordbook(chosen);
		expect(controller.wordbookBusy).toBe(true);
		expect(controller.wordbookMessage).toBe('');
		expect(await controller.addToWordbook(chosen)).toBe(false);
		chosen.text = 'changed';
		expect(wordbooks.add).toHaveBeenCalledTimes(1);
		expect(wordbooks.add).toHaveBeenCalledWith({
			kind: 'phrase', text: 'two words', source: {
				book_id: 21, book_file_id: 31, book_title: 'PDF', locator: { type: 'pdf', page: 2 }, fraction: 0.25
			}
		});
		release({ dictionary_warning: 'lookup unavailable' } as WordbookEntry);
		expect(await saving).toBe(true);
		expect(controller.wordbookMessage).toBe(m['wordbooks.added']());
		expect(controller.wordbookError).toBe(m['wordbooks.dictionary_warning']());
		expect(controller.wordbookBusy).toBe(false);
		controller.dispose();
	});

	it('lets default collection work after list failure and reports save failures without discarding captured text', async () => {
		const { controller } = await wordbookController();
		vi.mocked(wordbooks.list).mockRejectedValue(new Error('list unavailable'));
		await controller.loadWordbookDestinations();
		expect(controller.wordbookError).toBeTruthy();
		vi.mocked(wordbooks.add).mockRejectedValueOnce(new Error('save unavailable'));
		const chosen = { text: '中文短语', fraction: 0.4, locator: { type: 'pdf' as const, page: 3 } };
		expect(await controller.addToWordbook(chosen, 'phrase', 9)).toBe(false);
		expect(controller.wordbookMessage).toBe('');
		expect(controller.wordbookError).toBe(m['reader.error.save']());
		expect(chosen.text).toBe('中文短语');
		vi.mocked(wordbooks.add).mockResolvedValue({} as WordbookEntry);
		expect(await controller.addToWordbook(chosen)).toBe(true);
		expect(vi.mocked(wordbooks.add).mock.calls[0][0]).toMatchObject({ kind: 'phrase', wordbook_id: 9 });
		expect(vi.mocked(wordbooks.add).mock.calls[1][0]).not.toHaveProperty('wordbook_id');
		controller.dispose();
	});

	it('excludes archived destinations and opens exact source context after normal restoration', async () => {
		const { controller, reader } = await wordbookController('{"type":"pdf","page":4}', '0.7');
		expect(reader.goTo).toHaveBeenLastCalledWith({ type: 'pdf', page: 4 });
		vi.mocked(wordbooks.list).mockResolvedValue([
			{ id: 1, is_default: true, archived: false },
			{ id: 2, is_default: false, archived: false },
			{ id: 3, is_default: false, archived: true }
		] as Awaited<ReturnType<typeof wordbooks.list>>);
		await controller.loadWordbookDestinations();
		expect(controller.wordbookDestinations.map((item) => item.id)).toEqual([1, 2]);
		controller.dispose();
	});

	it('automatically saves rapid non-PDF appearance edits and restores only the current user/book preferences', async () => {
		const stored = new Map<number, Setting[]>([[1, [
			{ key: 'reader.epub', value: { spacing: 1.7 }, updated_at: '', rev: 1 },
			{ key: 'reader.book.21', value: { futureOption: true }, updated_at: '', rev: 1 }
		]]]);
		vi.mocked(getSettings).mockImplementation(async () => stored.get(currentAccount()) ?? []);
		vi.mocked(getBook).mockImplementation(async (id) => ({
			...book, id, files: [{ ...book.files[0], format: 'epub', download_url: `/api/v1/books/${id}/files/31?v=${'a'.repeat(64)}` }]
		}));
		let release!: (outcome: 'applied') => void;
		const first = new Promise<'applied'>((resolve) => { release = resolve; });
		vi.mocked(saveMutation).mockImplementation(async (mutation) => {
			const account = currentAccount();
			if (vi.mocked(saveMutation).mock.calls.length === 1) await first;
			const key = 'key' in mutation ? mutation.key : mutation.id;
			stored.set(account, [
				...(stored.get(account) ?? []).filter((row) => row.key !== key),
				{ key, value: mutation.data.value, updated_at: new Date(mutation.updated_at).toISOString(), rev: 2 }
			]);
			return 'applied';
		});
		let bookId = '21';
		const controller = createReaderController(() => ({ ...params(), bookId }));
		await controller.retry();
		const changing = [
			controller.applySettings({ font: 'system' }),
			controller.applySettings({ size: 130 }),
			controller.applySettings({ spacing: 1.8 }),
			controller.applySettings({ background: 'wood' })
		];
		await Promise.resolve();
		expect(controller.busy).toBe(false);
		expect(saveMutation).toHaveBeenCalledTimes(1);
		release('applied');
		await Promise.all(changing);
		expect(saveMutation).toHaveBeenCalledTimes(4);
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({
			key: 'reader.book.21', data: { value: expect.objectContaining({
				font: 'system', size: 130, spacing: 1.8, background: 'wood', futureOption: true
			}) }
		}));
		const times = vi.mocked(saveMutation).mock.calls.map(([mutation]) => mutation.updated_at);
		expect(times.every((time, index) => !index || time > times[index - 1])).toBe(true);
		expect(stored.get(1)?.find((row) => row.key === 'reader.epub')?.value).toEqual({ spacing: 1.7 });
		await controller.retry();
		expect(controller.settings).toMatchObject({ font: 'system', size: 130, spacing: 1.8, background: 'wood' });
		bookId = '22';
		await controller.retry();
		expect(controller.settings).toMatchObject({ font: 'serif', size: 100, spacing: 1.7 });
		expect(controller.settings.background).toBeUndefined();
		await controller.applySettings({ font: 'sans-serif' });
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({ key: 'reader.book.22' }));
		bookId = '21';
		vi.mocked(currentAccount).mockReturnValue(2);
		await controller.retry();
		expect(controller.settings).toMatchObject({ font: 'serif', size: 100, spacing: 1.5 });
		expect(controller.settings.background).toBeUndefined();
		await controller.applySettings({ background: 'green' });
		expect(stored.get(1)?.find((row) => row.key === 'reader.book.21')?.value).toMatchObject({ background: 'wood' });
		vi.mocked(currentAccount).mockReturnValue(1);
		await controller.retry();
		expect(controller.settings).toMatchObject({ font: 'system', background: 'wood' });
		controller.dispose();
	});

	it('persists manual non-PDF zoom and named modes without changing font size', async () => {
		vi.mocked(getBook).mockResolvedValue({ ...book, files: [{ ...book.files[0], format: 'epub' }] });
		const controller = createReaderController(params);
		await controller.retry();
		for (const reflowZoom of [1.4, 'page-actual', 'page-fit', 'page-width', 'auto'] as const) {
			await controller.applySettings({ reflowZoom });
			expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({
				key: 'reader.book.21', data: { value: expect.objectContaining({ reflowZoom, size: 100 }) }
			}));
		}
		controller.dispose();
	});

	it('retries failed automatic settings saves and does not send queued edits to a different account', async () => {
		vi.mocked(getBook).mockResolvedValue({ ...book, files: [{ ...book.files[0], format: 'epub' }] });
		const controller = createReaderController(params);
		await controller.retry();
		const log = vi.spyOn(console, 'error').mockImplementation(() => {});
		vi.mocked(saveMutation).mockRejectedValueOnce(new Error('Storage unavailable'));
		await controller.applySettings({ size: 120 });
		expect(controller.settingsWarning).not.toBe('');
		expect(controller.pendingError).not.toBe('');
		await controller.retryWrites();
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({
			key: 'reader.book.21', data: { value: expect.objectContaining({ size: 120 }) }
		}));
		expect(controller.settingsWarning).toBe('');
		expect(controller.pendingError).toBe('');
		vi.mocked(saveMutation).mockClear();
		const pending = controller.applySettings({ background: 'green' });
		vi.mocked(currentAccount).mockReturnValue(2);
		await pending;
		expect(saveMutation).not.toHaveBeenCalled();
		expect(controller.pendingError).not.toBe('');
		log.mockRestore();
		controller.dispose();
	});

	it('leaves PDF automatic persistence to the PDF view', async () => {
		const controller = createReaderController(params);
		await controller.retry();
		await controller.applySettings({ background: 'night' });
		expect(saveMutation).not.toHaveBeenCalled();
		controller.dispose();
	});

	it('does not overwrite malformed book settings or block leaving after an unsavable appearance edit', async () => {
		vi.mocked(getBook).mockResolvedValue({ ...book, files: [{ ...book.files[0], format: 'epub' }] });
		vi.mocked(getSettings).mockResolvedValue([
			{ key: 'reader.book.21', value: 'future-format', updated_at: '', rev: 1 }
		]);
		const controller = createReaderController(params);
		await controller.retry();
		await controller.applySettings({ size: 140 });
		expect(saveMutation).not.toHaveBeenCalled();
		expect(controller.settings.size).toBe(140);
		expect(controller.settingsWarning).toBe(m['reader.error.settings_locked']());
		await controller.close();
		expect(controller.pendingError).toBe('');
		controller.dispose();
	});
	it.each(['epub', 'mobi', 'azw3', 'fb2', 'fbz', 'cbz'])('persists CFI inserts for %s and rolls back failed offline writes', async (format) => {
		vi.mocked(getBook).mockResolvedValue({
			...book, files: [{ ...book.files[0], format }]
		});
		const controller = createReaderController(params);
		await controller.retry();
		const cfi: PageAnnotationInput = { ...input, locator: {
			type: 'cfi', value: 'epubcfi(/6/2!/4/2:5)', rect: input.locator.rect
		} };
		vi.mocked(saveMutation).mockResolvedValue('queued');
		expect(await controller.addPageAnnotation(cfi)).toBe(true);
		expect(controller.pageAnnotations).toMatchObject([{ ...cfi, book_file_id: 31 }]);
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({
			entity: 'page_annotations', data: expect.objectContaining({ locator: cfi.locator })
		}));
		const saved = controller.pageAnnotations[0];
		vi.mocked(saveMutation).mockRejectedValueOnce(new Error('Offline storage unavailable'));
		expect(await controller.updatePageAnnotation(saved, { data: { ...input.data, text: 'Changed' } })).toBe(false);
		expect(controller.pageAnnotations).toEqual([saved]);
		expect(controller.actionError).not.toBe('');
		expect(await controller.addPageAnnotation(input)).toBe(false);
		expect(controller.pageAnnotations).toEqual([saved]);
		controller.dispose();
	});

	it.each(['text', 'ink', 'image'] as const)('opens a linked %s annotation at its rectangle instead of saved progress', async (kind) => {
		const row = {
			...input, id: 'target', book_id: 21, book_file_id: 31,
			created_at: '', updated_at: '', deleted_at: null, rev: 1
		};
		const locator = { ...input.locator, page: 5 };
		const annotation = kind === 'text' ? { ...row, locator }
			: kind === 'ink' ? { ...row, kind, locator, data: { color: '#000000', width: 0.01, strokes: [[0.1, 0.2, 0.3, 0.4]] } }
			: { ...row, kind, locator, data: { asset: 'a'.repeat(64), media_type: 'image/png' as const, width: 100, height: 100 } };
		vi.mocked(getBookState).mockResolvedValue({ ...empty, page_annotations: [annotation] });
		let events: ReaderEvents;
		const goTo = vi.fn(async () => events.relocate({ fraction: 0.8, locator: { type: 'pdf', page: 5 } }));
		vi.mocked(createReader).mockImplementation(async (_format, _surface, next) => {
			events = next;
			return { open: vi.fn(), applySettings: vi.fn(), addAnnotation: vi.fn(), removeAnnotation: vi.fn(),
				destroy: vi.fn(async () => {}), previous: vi.fn(), next: vi.fn(), goTo };
		});
		const controller = createReaderController(() => ({ ...params(), annotationId: 'target' }));
		await controller.retry();
		vi.stubGlobal('document', { hidden: true });
		await controller.attach({} as HTMLElement);
		expect(goTo).toHaveBeenLastCalledWith({ type: 'pdf', page: 5, rects: [locator.rect] });
		expect(controller.actionError).toBe('');
		controller.dispose();
	});

	it('reports a linked annotation from a different file as unavailable', async () => {
		vi.mocked(getBookState).mockResolvedValue({ ...empty, page_annotations: [{
			...input, id: 'target', book_id: 21, book_file_id: 32,
			created_at: '', updated_at: '', deleted_at: null, rev: 1
		}] });
		let events: ReaderEvents;
		vi.mocked(createReader).mockImplementation(async (_format, _surface, next) => {
			events = next;
			return { open: vi.fn(), applySettings: vi.fn(), addAnnotation: vi.fn(), removeAnnotation: vi.fn(),
				destroy: vi.fn(async () => {}), previous: vi.fn(), next: vi.fn(),
				goTo: vi.fn(async () => events.relocate({ fraction: 0, locator: { type: 'pdf', page: 1 } })) };
		});
		const controller = createReaderController(() => ({ ...params(), annotationId: 'target' }));
		await controller.retry();
		vi.stubGlobal('document', { hidden: true });
		await controller.attach({} as HTMLElement);
		expect(controller.actionError).not.toBe('');
		controller.dispose();
	});

	it('awaits an in-app draft confirmation before resuming navigation', async () => {
		const controller = createReaderController(params);
		const cancel = vi.fn();
		let respond!: (accepted: boolean) => void;
		controller.setDraftGuard(() => new Promise<boolean>((resolve) => { respond = resolve; }));
		const to = { url: new URL('http://localhost/books/21') };
		controller.beforeNavigate({ cancel, type: 'link', to });
		expect(cancel).toHaveBeenCalledOnce();
		expect(goto).not.toHaveBeenCalled();
		respond(false);
		await Promise.resolve();
		expect(goto).not.toHaveBeenCalled();
		controller.beforeNavigate({ cancel, type: 'link', to });
		respond(true);
		await vi.waitFor(() => expect(goto).toHaveBeenCalledWith(to.url));
		controller.dispose();
	});

	it('composes the panel draft guard with the active tool guard', async () => {
		const controller = createReaderController(params);
		const cancel = vi.fn();
		controller.setDraftGuard(() => false);
		const guard = vi.fn(() => true);
		const unregister = controller.registerDraftGuard(guard);
		controller.beforeNavigate({ cancel });
		expect(cancel).toHaveBeenCalledTimes(1);
		expect(guard).not.toHaveBeenCalled();
		controller.setDraftGuard(() => true);
		guard.mockReturnValue(false);
		controller.beforeNavigate({ cancel });
		expect(cancel).toHaveBeenCalledTimes(2);
		unregister();
		controller.beforeNavigate({ cancel });
		expect(cancel).toHaveBeenCalledTimes(2);
		controller.dispose();
	});

	it('restores deleted marks with comments, bookmarks and inserts through the outbox writer', async () => {
		let events: ReaderEvents;
		vi.mocked(createReader).mockImplementation(async (_format, _surface, next) => {
			events = next;
			return {
				open: vi.fn(), applySettings: vi.fn(), addAnnotation: vi.fn(), removeAnnotation: vi.fn(),
				destroy: vi.fn(async () => {}), previous: vi.fn(), next: vi.fn(),
				goTo: vi.fn(async () => events.relocate({ fraction: 0, locator: { type: 'pdf', page: 1 } }))
			};
		});
		const controller = createReaderController(params);
		await controller.retry();
		vi.stubGlobal('document', { hidden: true });
		const confirm = vi.mocked(confirmAction);
		await controller.attach({} as HTMLElement);
		await controller.addHighlight({ text: 'Mark', fraction: 0, locator: { type: 'pdf', page: 1 } }, 'green', 'strikeout');
		const mark = controller.highlights[0];
		await controller.saveNote({ id: mark.id, highlightId: mark.id, body: 'Comment', original: '', editing: false, color: 'green' });
		const commented = { ...controller.highlights[0] };
		expect(await controller.removeHighlight(mark)).toBe(true);
		expect(controller.highlights).toEqual([]);
		expect(await controller.restoreDeletedAnnotation({ kind: 'mark', row: commented, rows: [commented] })).toBe(true);
		expect(controller.highlights[0]).toMatchObject({ id: mark.id, style: 'strikeout', color: 'green', body_md: 'Comment' });
		await controller.addBookmark({ label: 'Bookmark' });
		const bookmark = controller.bookmarks[0];
		expect(await controller.jumpToBookmark(bookmark)).toBe(true);
		await controller.removeBookmark(bookmark);
		expect(await controller.restoreDeletedAnnotation({ kind: 'bookmark', row: bookmark })).toBe(true);
		expect(controller.bookmarks).toEqual([bookmark]);
		confirm.mockClear();
		confirm.mockResolvedValue(false);
		expect(await controller.removeBookmark(bookmark)).toBeUndefined();
		expect(controller.bookmarks).toEqual([bookmark]);
		expect(confirm).toHaveBeenCalledTimes(1);
		confirm.mockClear();
		expect(await controller.removeBookmark(bookmark, { confirm: false })).toBe(true);
		expect(confirm).not.toHaveBeenCalled();
		expect(controller.bookmarks).toEqual([]);
		expect(await controller.restoreDeletedAnnotation({ kind: 'bookmark', row: bookmark })).toBe(true);
		confirm.mockResolvedValue(true);
		await controller.deleteNote(controller.highlights[0]);
		expect(controller.highlights).toEqual([]);
		expect(await controller.restoreDeletedAnnotation({ kind: 'mark', row: commented, rows: [commented] })).toBe(true);
		expect(controller.highlights[0]).toMatchObject({ id: mark.id, body_md: 'Comment' });
		await controller.addPageAnnotation(input);
		const insert = controller.pageAnnotations[0];
		await controller.removePageAnnotation(insert);
		const log = vi.spyOn(console, 'error').mockImplementation(() => {});
		vi.mocked(saveMutation).mockRejectedValueOnce(new Error('Restore failed'));
		expect(await controller.restoreDeletedAnnotation({ kind: 'insert', row: insert })).toBe(false);
		expect(controller.pageAnnotations).toEqual([]);
		expect(controller.actionError).not.toBe('');
		expect(await controller.restoreDeletedAnnotation({ kind: 'insert', row: insert })).toBe(true);
		expect(controller.pageAnnotations).toEqual([insert]);
		expect(await controller.restoreDeletedAnnotation({ kind: 'insert', row: { ...insert, book_file_id: 32 } })).toBe(false);
		log.mockRestore();
		controller.dispose();
	});
	it('optimistically adds page annotations and rolls back failed writes', async () => {
		const controller = createReaderController(params);
		await controller.retry();
		let reject!: (error: Error) => void;
		vi.mocked(saveMutation).mockReturnValueOnce(new Promise((_, fail) => { reject = fail; }));
		const pending = controller.addPageAnnotation(input);
		expect(controller.pageAnnotations).toHaveLength(1);
		expect(controller.pageAnnotations[0]).toMatchObject({ ...input, book_id: 21, book_file_id: 31 });
		const log = vi.spyOn(console, 'error').mockImplementation(() => {});
		reject(new Error('Rejected write'));
		expect(await pending).toBe(false);
		expect(controller.pageAnnotations).toEqual([]);
		expect(controller.actionError).not.toBe('');
		log.mockRestore();
		controller.dispose();
	});

	it('updates and deletes annotations with rollback, and rejects kind changes', async () => {
		const controller = createReaderController(params);
		await controller.retry();
		expect(await controller.addPageAnnotation(input)).toBe(true);
		const row = controller.pageAnnotations[0];
		expect(await controller.updatePageAnnotation(row, { data: { ...input.data, text: 'Edited' } })).toBe(true);
		const edited = controller.pageAnnotations[0];
		expect(edited.data).toMatchObject({ text: 'Edited' });
		const log = vi.spyOn(console, 'error').mockImplementation(() => {});
		vi.mocked(saveMutation).mockRejectedValueOnce(new Error('Rejected update'));
		expect(await controller.updatePageAnnotation(edited, { position: 0.5 })).toBe(false);
		expect(controller.pageAnnotations).toEqual([edited]);
		vi.mocked(saveMutation).mockRejectedValueOnce(new Error('Rejected delete'));
		expect(await controller.removePageAnnotation(edited)).toBe(false);
		expect(controller.pageAnnotations).toEqual([edited]);
		expect(await controller.updatePageAnnotation(edited, { kind: 'ink' })).toBe(false);
		expect(controller.pageAnnotations).toEqual([edited]);
		log.mockRestore();
		expect(await controller.removePageAnnotation(edited)).toBe(true);
		expect(controller.pageAnnotations).toEqual([]);
		expect(await controller.restorePageAnnotation(edited)).toBe(true);
		expect(controller.pageAnnotations[0]).toMatchObject({ id: edited.id, created_at: edited.created_at, deleted_at: null });
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({ id: edited.id, op: 'upsert', entity: 'page_annotations' }));
		controller.dispose();
	});

	it('reports a settings failure without discarding the view or unknown fields', async () => {
		const controller = createReaderController(params);
		await controller.retry();
		const log = vi.spyOn(console, 'error').mockImplementation(() => {});
		vi.mocked(saveMutation).mockRejectedValueOnce(new Error('Settings rejected'));
		expect(await controller.saveSettings({ pdfLayout: 'split' }, { scope: 'both' })).toBe(false);
		expect(controller.settings.pdfLayout).toBe('split');
		expect(controller.settingsWarning).not.toBe('');
		expect(controller.actionError).not.toBe('');
		expect(await controller.saveSettings({}, { scope: 'both' })).toBe(true);
		expect(controller.settingsWarning).toBe('');
		log.mockRestore();
		controller.dispose();
	});

	it('separates live current-file and other-file page annotations when opening files', async () => {
		const row = { ...input, id: '019a501b-2c3d-7e4f-8a5b-6c7d8e9f0011', book_id: 21, book_file_id: 31, created_at: '', updated_at: '', deleted_at: null, rev: 1 };
		const other = { ...row, id: 'other', book_file_id: 32 };
		vi.mocked(getBook).mockResolvedValue({ ...book, files: [...book.files, { ...book.files[0], id: 32, download_url: `/api/v1/books/21/files/32?v=${'a'.repeat(64)}` }] });
		vi.mocked(getBookState).mockResolvedValue({ ...empty, page_annotations: [row, other, { ...row, id: 'deleted', deleted_at: 'today' }] });
		let fileId = '31';
		const controller = createReaderController(() => ({ ...params(), fileId }));
		await controller.retry();
		expect(controller.pageAnnotations).toEqual([row]);
		expect(controller.otherPageAnnotations).toEqual([other]);
		fileId = '32';
		await controller.retry();
		expect(controller.pageAnnotations).toEqual([other]);
		expect(controller.otherPageAnnotations).toEqual([row]);
		controller.dispose();
	});

	it('refreshes both files after sync without replacing an in-flight local edit', async () => {
		const controller = createReaderController(params);
		await controller.retry();
		vi.stubGlobal('window', { addEventListener: vi.fn(), removeEventListener: vi.fn() });
		vi.stubGlobal('document', { hidden: true, addEventListener: vi.fn(), removeEventListener: vi.fn() });
		vi.mocked(offlineAvailable).mockReturnValue(true);
		const release = controller.mount();
		let resolve!: (outcome: 'applied') => void;
		vi.mocked(saveMutation).mockReturnValueOnce(new Promise((done) => { resolve = done; }));
		const saving = controller.addPageAnnotation(input);
		const row = controller.pageAnnotations[0];
		const other = { ...row, id: 'other', book_file_id: 32 };
		vi.mocked(readerState).mockResolvedValue({
			state: { ...empty, page_annotations: [row, other, { ...other, id: 'deleted', deleted_at: 'today' }] }, settings: []
		});
		offlineStatus.update((status) => ({ ...status, syncing: true }));
		offlineStatus.update((status) => ({ ...status, syncing: false }));
		expect(readerState).not.toHaveBeenCalled();
		expect(controller.pageAnnotations).toEqual([row]);
		resolve('applied');
		await saving;
		await expect.poll(() => vi.mocked(readerState).mock.calls.length).toBe(1);
		expect(controller.pageAnnotations).toEqual([row]);
		await expect.poll(() => controller.otherPageAnnotations).toEqual([other]);
		release();
		controller.dispose();
	});

	it('shows durable sync failures accurately and clears queued bookmark status once the outbox drains', async () => {
		const bookmark = {
			id: 'bookmark', book_id: 21, book_file_id: 31, locator: { type: 'pdf', page: 1 },
			position: 0, label: '', chapter: null, created_at: '', updated_at: '', deleted_at: null, rev: 1
		};
		vi.mocked(getBookState).mockResolvedValue({ ...empty, bookmarks: [bookmark] });
		const controller = createReaderController(params);
		await controller.retry();
		vi.stubGlobal('window', { addEventListener: vi.fn(), removeEventListener: vi.fn() });
		vi.stubGlobal('document', { hidden: true, addEventListener: vi.fn(), removeEventListener: vi.fn() });
		const release = controller.mount();
		vi.mocked(saveMutation).mockResolvedValueOnce('queued');
		await controller.removeBookmark(bookmark, { confirm: false });
		expect(controller.savedMessage).toBe(m['ux6.queued']());
		offlineStatus.update((status) => ({ ...status, error: true, errorDetail: 'HTTP 503', pending: 1 }));
		expect(controller.pendingError).toBe(`${m['offline.status.failed']()} HTTP 503`);
		offlineStatus.update((status) => ({ ...status, syncing: true, error: false }));
		expect(controller.pendingError).not.toBe('');
		expect(controller.savedMessage).toBe(m['ux6.queued']());
		offlineStatus.update((status) => ({ ...status, syncing: false, pending: 0, issues: 1 }));
		expect(controller.savedMessage).toBe(m['ux6.queued']());
		expect(controller.pendingError).not.toBe('');
		offlineStatus.update((status) => ({ ...status, issues: 0 }));
		expect(controller.pendingError).toBe('');
		expect(controller.savedMessage).toBe(m['ux6.saved']());
		release();
		controller.dispose();
	});

	it('does not replace or clear an independent close failure when sync recovers', async () => {
		const controller = createReaderController(params);
		await controller.retry();
		vi.stubGlobal('window', { addEventListener: vi.fn(), removeEventListener: vi.fn() });
		vi.stubGlobal('document', { hidden: true, addEventListener: vi.fn(), removeEventListener: vi.fn() });
		const release = controller.mount();
		const log = vi.spyOn(console, 'error').mockImplementation(() => {});
		controller.setViewSave(async () => { throw new Error('View save failed'); });
		await controller.close();
		const closeError = controller.pendingError;
		expect(closeError).not.toBe('');
		offlineStatus.update((status) => ({ ...status, error: true, pending: 1 }));
		expect(controller.pendingError).toBe(closeError);
		offlineStatus.update((status) => ({ ...status, error: false, pending: 0 }));
		expect(controller.pendingError).toBe(closeError);
		log.mockRestore();
		release();
		controller.dispose();
	});

	it('persists book and format settings without losing unknown JSON', async () => {
		vi.mocked(getSettings).mockResolvedValue([
			{ key: 'reader.book.21', value: { futureBook: { keep: true } }, updated_at: '', rev: 1 },
			{ key: 'reader.pdf', value: { futureFormat: true, pdfZoom: 'page-fit' }, updated_at: '', rev: 1 }
		]);
		const controller = createReaderController(params);
		await controller.retry();
		await controller.saveSettings({ pdfZoom: 1.5, pdfRotation: 90, pdfLayout: 'split' }, { scope: 'both' });
		expect(saveMutation).toHaveBeenNthCalledWith(1, expect.objectContaining({
			key: 'reader.book.21', data: { value: expect.objectContaining({ futureBook: { keep: true }, pdfZoom: 1.5, pdfRotation: 90, pdfLayout: 'split' }) }
		}));
		const format = vi.mocked(saveMutation).mock.calls[1][0];
		expect(format).toMatchObject({ key: 'reader.pdf', data: { value: expect.objectContaining({ futureFormat: true, pdfZoom: 'page-fit', pdfLayout: 'split' }) } });
		expect(format.data.value).not.toHaveProperty('pdfRotation');
		controller.dispose();
	});

	it('refreshes reflow comment markers on save, edit, deletion and restore', async () => {
		const locator = { type: 'cfi' as const, value: 'epubcfi(/6/2!/4/2)' };
		vi.mocked(getBook).mockResolvedValue({
			...book, files: [{ ...book.files[0], format: 'epub' }]
		});
		let events: ReaderEvents;
		const reader = {
			open: vi.fn(), applySettings: vi.fn(), addAnnotation: vi.fn(), removeAnnotation: vi.fn(),
			destroy: vi.fn(async () => {}), previous: vi.fn(), next: vi.fn(),
			goTo: vi.fn(async () => events.relocate({ fraction: 0, locator }))
		};
		vi.mocked(createReader).mockImplementation(async (_format, _surface, next) => { events = next; return reader; });
		const controller = createReaderController(params);
		await controller.retry();
		vi.stubGlobal('document', { hidden: true });
		vi.mocked(confirmAction).mockResolvedValue(true);
		await controller.attach({} as HTMLElement);
		const mark = await controller.addHighlight({ text: 'Passage', fraction: 0, locator }, 'yellow');
		expect(mark).toBeTruthy();
		expect(reader.addAnnotation).toHaveBeenLastCalledWith(expect.objectContaining({ hasNote: false }));
		expect(await controller.saveNote({ id: mark!.id, highlightId: mark!.id, body: 'Plain **text**', original: '', editing: false, color: 'blue' })).toBe(true);
		expect(reader.addAnnotation).toHaveBeenLastCalledWith(expect.objectContaining({ hasNote: true }));
		// One annotation, one upsert: the body and the colour travel on the highlight row.
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({
			entity: 'highlights', id: mark!.id, op: 'upsert',
			data: expect.objectContaining({ color: 'blue', body_md: 'Plain **text**' })
		}));
		expect(controller.highlights[0]).toMatchObject({ color: 'blue', body_md: 'Plain **text**' });
		expect(await controller.updateNoteColor(controller.highlights[0], 'green')).toBe(true);
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({
			entity: 'highlights', id: mark!.id, data: expect.objectContaining({ color: 'green', body_md: 'Plain **text**' })
		}));
		expect(controller.highlights[0]).toMatchObject({ color: 'green' });
		await controller.updateHighlight(mark!, { color: 'blue' });
		expect(reader.addAnnotation).toHaveBeenLastCalledWith(expect.objectContaining({ hasNote: true, color: 'blue' }));
		const commented = { ...controller.highlights[0] };
		await controller.deleteNote(commented);
		expect(confirmAction).toHaveBeenLastCalledWith(m['reader.annotations.delete_comment_confirm']());
		expect(reader.removeAnnotation).toHaveBeenLastCalledWith(expect.objectContaining({ id: mark!.id }));
		expect(controller.highlights).toEqual([]);
		await controller.restoreDeletedAnnotation({ kind: 'mark', row: commented, rows: [commented] });
		expect(reader.addAnnotation).toHaveBeenLastCalledWith(expect.objectContaining({ hasNote: true }));
		vi.mocked(getBookState).mockResolvedValue({ ...empty, highlights: [...controller.highlights] });
		await controller.retry();
		await controller.attach({} as HTMLElement);
		expect(reader.addAnnotation).toHaveBeenLastCalledWith(expect.objectContaining({ hasNote: true }));
		controller.dispose();
	});

	async function pdfController() {
		let events: ReaderEvents;
		const reader = {
			open: vi.fn(), applySettings: vi.fn(), addAnnotation: vi.fn(), removeAnnotation: vi.fn(),
			destroy: vi.fn(async () => {}), previous: vi.fn(), next: vi.fn(),
			goTo: vi.fn(async () => events.relocate({ fraction: 0, locator: { type: 'pdf', page: 1 } }))
		};
		vi.mocked(createReader).mockImplementation(async (_format, _surface, next) => { events = next; return reader; });
		const controller = createReaderController(params);
		await controller.retry();
		vi.stubGlobal('document', { hidden: true });
		await controller.attach({} as HTMLElement);
		return { controller, reader };
	}

	it('reports comment save and delete outcomes as booleans', async () => {
		const { controller } = await pdfController();
		const mark = await controller.addHighlight({ text: 'Mark', fraction: 0, locator: { type: 'pdf', page: 1 } });
		// A blank body writes nothing, so a plain mark stays a plain mark.
		expect(await controller.saveNote({ id: mark!.id, highlightId: mark!.id, body: '   ', original: '', editing: false })).toBe(true);
		expect(controller.highlights).toHaveLength(1);
		expect(controller.highlights[0]).toMatchObject({ body_md: '' });
		expect(await controller.saveNote({ id: mark!.id, highlightId: mark!.id, body: 'Comment', original: '', editing: false })).toBe(true);
		expect(controller.highlights[0]).toMatchObject({ body_md: 'Comment' });
		const log = vi.spyOn(console, 'error').mockImplementation(() => {});
		vi.mocked(confirmAction).mockResolvedValue(false);
		expect(await controller.deleteNote(controller.highlights[0])).toBe(false);
		expect(confirmAction).toHaveBeenLastCalledWith(m['reader.annotations.delete_comment_confirm']());
		expect(controller.highlights).toHaveLength(1);
		vi.mocked(confirmAction).mockResolvedValue(true);
		vi.mocked(saveMutation).mockRejectedValueOnce(new Error('Delete failed'));
		expect(await controller.deleteNote(controller.highlights[0])).toBe(false);
		expect(controller.highlights).toHaveLength(1);
		expect(controller.highlights[0]).toMatchObject({ body_md: 'Comment' });
		expect(await controller.deleteNote(controller.highlights[0])).toBe(true);
		expect(controller.highlights).toEqual([]);
		log.mockRestore();
		controller.dispose();
	});

	it('rejects a comment body above the server limit with the limit message', async () => {
		const { controller } = await pdfController();
		const mark = await controller.addHighlight({ text: 'Mark', fraction: 0, locator: { type: 'pdf', page: 1 } });
		expect(await controller.saveNote({ id: mark!.id, highlightId: mark!.id, body: 'x'.repeat(64 * 1024 + 1), original: '', editing: false })).toBe(false);
		expect(controller.actionError).toBe(m['reader.error.limit']());
		expect(controller.highlights[0]).toMatchObject({ body_md: '' });
		controller.dispose();
	});

	it('auto-saves a closed comment card without waiting for an idle controller', async () => {
		const { controller, reader } = await pdfController();
		const mark = await controller.addHighlight({ text: 'Mark', fraction: 0, locator: { type: 'pdf', page: 2 } }, 'yellow');
		let release!: (outcome: 'applied') => void;
		vi.mocked(saveMutation).mockReturnValueOnce(new Promise((resolve) => { release = resolve; }));
		const pending = controller.saveNote({ id: mark!.id, highlightId: mark!.id, body: 'First', original: '', editing: false });
		expect(controller.busy).toBe(true);

		controller.flushNoteDraft({ id: mark!.id, highlightId: mark!.id, body: 'Second', original: '', editing: false, color: 'teal' });

		// The flush is queued behind the in-flight save instead of interleaving with it.
		release('applied');
		await pending;
		await vi.waitFor(() => expect(controller.highlights[0]).toMatchObject({ body_md: 'Second', color: 'teal' }));
		await vi.waitFor(() => expect(reader.addAnnotation).toHaveBeenLastCalledWith(expect.objectContaining({ hasNote: true, color: 'teal' })));
		await vi.waitFor(() => expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({
			entity: 'highlights', data: expect.objectContaining({ body_md: 'Second', color: 'teal' })
		})));
		controller.dispose();
	});

	it('keeps the saved comment when a closed comment card is blanked', async () => {
		const { controller, reader } = await pdfController();
		const mark = await controller.addHighlight({ text: 'Mark', fraction: 0, locator: { type: 'pdf', page: 3 } });
		await controller.saveNote({ id: mark!.id, highlightId: mark!.id, body: 'Body', original: '', editing: false });
		const saved = { ...controller.highlights[0] };
		vi.mocked(reader.removeAnnotation).mockClear();
		const pushes = vi.mocked(saveMutation).mock.calls.length;

		controller.flushNoteDraft({ id: mark!.id, highlightId: mark!.id, body: ' \n ', original: 'Body', editing: true });
		await new Promise((resolve) => setTimeout(resolve, 0));

		// A blank close is a no-op: nothing is written and the annotation keeps its body and mark.
		expect(vi.mocked(saveMutation).mock.calls).toHaveLength(pushes);
		expect(controller.highlights).toHaveLength(1);
		expect(controller.highlights[0]).toEqual(saved);
		expect(reader.removeAnnotation).not.toHaveBeenCalled();
		controller.dispose();
	});

	it('commits nothing when a brand-new comment card is closed blank', async () => {
		const { controller, reader } = await pdfController();
		const mark = await controller.addHighlight({ text: 'Mark', fraction: 0, locator: { type: 'pdf', page: 3 } });
		vi.mocked(reader.removeAnnotation).mockClear();
		const pushes = vi.mocked(saveMutation).mock.calls.length;

		// Nothing was ever saved for this draft, so the view that created the mark removes it.
		controller.flushNoteDraft({ id: mark!.id, highlightId: mark!.id, body: '  ', original: '', editing: false });
		await new Promise((resolve) => setTimeout(resolve, 0));

		expect(vi.mocked(saveMutation).mock.calls).toHaveLength(pushes);
		expect(controller.highlights).toHaveLength(1);
		expect(controller.highlights[0]).toMatchObject({ body_md: '' });
		expect(reader.removeAnnotation).not.toHaveBeenCalled();
		controller.dispose();
	});

	it('restores the previous body and colour when the save is rejected', async () => {
		const { controller, reader } = await pdfController();
		const mark = await controller.addHighlight({ text: 'Mark', fraction: 0, locator: { type: 'pdf', page: 4 } }, 'yellow');
		await controller.saveNote({ id: mark!.id, highlightId: mark!.id, body: 'First', original: '', editing: false, color: 'yellow' });
		vi.mocked(reader.addAnnotation).mockClear();
		const log = vi.spyOn(console, 'error').mockImplementation(() => {});
		vi.mocked(saveMutation).mockRejectedValueOnce(new Error('Save failed'));

		expect(await controller.saveNote({ id: mark!.id, highlightId: mark!.id, body: 'Second', original: 'First', editing: true, color: 'teal' })).toBe(false);

		expect(controller.highlights).toHaveLength(1);
		expect(controller.highlights[0]).toMatchObject({ id: mark!.id, body_md: 'First', color: 'yellow' });
		expect(reader.removeAnnotation).toHaveBeenLastCalledWith(expect.objectContaining({ id: mark!.id, color: 'teal' }));
		expect(reader.addAnnotation).toHaveBeenLastCalledWith(expect.objectContaining({ id: mark!.id, color: 'yellow', hasNote: true }));
		expect(controller.actionError).not.toBe('');
		log.mockRestore();
		controller.dispose();
	});

	it('recolours every part of a grouped comment with one upsert and one repaint per row', async () => {
		const { controller, reader } = await pdfController();
		const part = (page: number) => ({ text: `Page ${page}`, fraction: 0, locator: { type: 'pdf' as const, page, group: 'comment-13' } });
		await controller.addHighlight(part(1), 'blue');
		await controller.addHighlight(part(2), 'blue');
		const rows = [...controller.highlights];
		vi.mocked(saveMutation).mockClear();
		vi.mocked(reader.addAnnotation).mockClear();
		vi.mocked(reader.removeAnnotation).mockClear();

		expect(await controller.saveNote({
			id: rows[0].id, highlightId: rows[0].id, body: 'Spans two pages', original: '', editing: false, color: 'teal'
		})).toBe(true);

		expect(controller.highlights.map((row) => row.color)).toEqual(['teal', 'teal']);
		const written = vi.mocked(saveMutation).mock.calls.map(([mutation]) => mutation);
		expect(written.every((mutation) => mutation.entity === 'highlights' && mutation.op === 'upsert')).toBe(true);
		expect(written.map((mutation) => 'id' in mutation ? mutation.id : '').sort()).toEqual(rows.map((row) => row.id).sort());
		expect(written.every((mutation) => mutation.data.color === 'teal')).toBe(true);
		// Only the group owner carries the body; the other parts keep an empty one.
		expect(written.filter((mutation) => mutation.data.body_md === 'Spans two pages')).toHaveLength(1);
		for (const row of rows) {
			expect(vi.mocked(reader.removeAnnotation).mock.calls.filter(([annotation]) => annotation.id === row.id)).toHaveLength(1);
			expect(vi.mocked(reader.addAnnotation).mock.calls.filter(([annotation]) => annotation.id === row.id)).toHaveLength(1);
		}
		expect(reader.addAnnotation).toHaveBeenCalledWith(expect.objectContaining({ id: rows[0].id, color: 'teal', hasNote: true }));
		expect(reader.addAnnotation).toHaveBeenCalledWith(expect.objectContaining({ id: rows[1].id, color: 'teal', hasNote: false }));
		controller.dispose();
	});

	it('moves a custom-hex mark to the comment colour with one body-carrying upsert', async () => {
		const { controller, reader } = await pdfController();
		const mark = await controller.addHighlight({ text: 'Mark', fraction: 0, locator: { type: 'pdf', page: 5 } }, '#22d3ee');
		vi.mocked(saveMutation).mockClear();
		vi.mocked(reader.addAnnotation).mockClear();
		vi.mocked(reader.removeAnnotation).mockClear();

		expect(await controller.saveNote({
			id: mark!.id, highlightId: mark!.id, body: 'Cyan comment', original: '', editing: false, color: 'cyan'
		})).toBe(true);

		// The annotation has one colour, so the comment colour replaces the hand-picked ink.
		expect(controller.highlights[0]).toMatchObject({ id: mark!.id, color: 'cyan', body_md: 'Cyan comment' });
		expect(saveMutation).toHaveBeenCalledTimes(1);
		expect(saveMutation).toHaveBeenCalledWith(expect.objectContaining({
			entity: 'highlights', id: mark!.id, data: expect.objectContaining({ color: 'cyan', body_md: 'Cyan comment' })
		}));
		expect(reader.removeAnnotation).toHaveBeenCalledTimes(1);
		expect(reader.addAnnotation).toHaveBeenCalledWith(expect.objectContaining({ id: mark!.id, color: 'cyan', hasNote: true }));
		controller.dispose();
	});

	it('recolours the owner and every part once when the comment colour changes', async () => {
		const { controller, reader } = await pdfController();
		const part = (page: number) => ({ text: `Page ${page}`, fraction: 0, locator: { type: 'pdf' as const, page, group: 'comment-47' } });
		await controller.addHighlight(part(1), 'red');
		await controller.addHighlight(part(2), 'red');
		const rows = [...controller.highlights];
		await controller.saveNote({ id: rows[0].id, highlightId: rows[0].id, body: 'Red comment', original: '', editing: false, color: 'red' });
		vi.mocked(saveMutation).mockClear();
		vi.mocked(reader.addAnnotation).mockClear();

		expect(await controller.updateNoteColor(controller.highlights[0], 'teal')).toBe(true);

		expect(controller.highlights.map((row) => row.color)).toEqual(['teal', 'teal']);
		const written = vi.mocked(saveMutation).mock.calls.map(([mutation]) => mutation);
		expect(written.map((mutation) => 'id' in mutation ? mutation.id : '').sort()).toEqual(rows.map((row) => row.id).sort());
		expect(written.every((mutation) => mutation.op === 'upsert' && mutation.data.color === 'teal')).toBe(true);
		expect(reader.addAnnotation).toHaveBeenCalledTimes(2);
		expect(reader.addAnnotation).toHaveBeenCalledWith(expect.objectContaining({ id: rows[0].id, color: 'teal', hasNote: true }));
		expect(reader.addAnnotation).toHaveBeenCalledWith(expect.objectContaining({ id: rows[1].id, color: 'teal', hasNote: false }));
		controller.dispose();
	});

	it('keeps a flush that arrives during a delete without resurrecting deleted rows', async () => {
		const { controller } = await pdfController();
		const part = (page: number, group: string) => ({ text: `Page ${page}`, fraction: 0, locator: { type: 'pdf' as const, page, group } });
		const doomed = await controller.addHighlight(part(1, 'comment-21'), 'yellow');
		const kept = await controller.addHighlight(part(2, 'comment-22'), 'teal');
		await controller.saveNote({ id: doomed!.id, highlightId: doomed!.id, body: 'Doomed', original: '', editing: false });
		let release!: (outcome: 'applied') => void;
		vi.mocked(saveMutation).mockReturnValueOnce(new Promise((resolve) => { release = resolve; }));

		const deleting = controller.removeHighlight(doomed!, { confirm: false });
		controller.flushNoteDraft({ id: kept!.id, highlightId: kept!.id, body: 'Kept text', original: '', editing: false, color: 'teal' });
		expect(controller.highlights.map((row) => row.id)).toEqual([kept!.id]);
		const queuedAt = vi.mocked(saveMutation).mock.calls.length;

		release('applied');
		expect(await deleting).toBe(true);
		await vi.waitFor(() => expect(controller.highlights).toEqual([
			expect.objectContaining({ id: kept!.id, body_md: 'Kept text' })
		]));
		expect(vi.mocked(saveMutation).mock.calls.slice(queuedAt)
			.filter(([mutation]) => mutation.entity === 'highlights' && mutation.op === 'upsert'))
			.toEqual([]);
		controller.dispose();
	});

	it('deletes every part highlight of a multi-page comment', async () => {
		const { controller, reader } = await pdfController();
		const part = (page: number) => ({ text: `Page ${page}`, fraction: 0, locator: { type: 'pdf' as const, page, group: 'comment-9' } });
		await controller.addHighlight(part(1), 'blue');
		await controller.addHighlight(part(2), 'blue');
		const rows = [...controller.highlights];
		await controller.saveNote({ id: rows[0].id, highlightId: rows[0].id, body: 'Spans two pages', original: '', editing: false });

		expect(await controller.removeHighlight(rows[0])).toBe(true);

		expect(confirmAction).toHaveBeenLastCalledWith(m['reader.annotations.delete_comment_confirm']());
		expect(controller.highlights).toEqual([]);
		for (const row of rows) {
			expect(saveMutation).toHaveBeenCalledWith(expect.objectContaining({ entity: 'highlights', op: 'delete', id: row.id }));
			expect(reader.removeAnnotation).toHaveBeenCalledWith(expect.objectContaining({ id: row.id }));
		}
		controller.dispose();
	});

	it('restores every part highlight of a deleted multi-page comment with its body', async () => {
		const { controller, reader } = await pdfController();
		const part = (page: number) => ({ text: `Page ${page}`, fraction: 0, locator: { type: 'pdf' as const, page, group: 'comment-11' } });
		await controller.addHighlight(part(1), 'blue');
		await controller.addHighlight(part(2), 'blue');
		const rows = [...controller.highlights];
		await controller.saveNote({ id: rows[0].id, highlightId: rows[0].id, body: 'Spans two pages', original: '', editing: false, color: 'blue' });
		const commented = [...controller.highlights];
		expect(await controller.removeHighlight(rows[0])).toBe(true);
		expect(controller.highlights).toEqual([]);
		vi.mocked(saveMutation).mockClear();
		vi.mocked(reader.addAnnotation).mockClear();

		const log = vi.spyOn(console, 'error').mockImplementation(() => {});
		expect(await controller.restoreDeletedAnnotation({
			kind: 'mark', row: commented[0], rows: [commented[0], { ...commented[1], book_file_id: 32 }]
		})).toBe(false);
		expect(controller.highlights).toEqual([]);
		expect(saveMutation).not.toHaveBeenCalled();
		log.mockRestore();

		expect(await controller.restoreDeletedAnnotation({ kind: 'mark', row: commented[0], rows: commented })).toBe(true);

		expect(controller.highlights.map((row) => row.id).sort()).toEqual(rows.map((row) => row.id).sort());
		expect(controller.highlights.every((row) => row.deleted_at === null)).toBe(true);
		expect(controller.highlights.find((row) => row.id === rows[0].id)).toMatchObject({ body_md: 'Spans two pages' });
		for (const row of rows) {
			expect(saveMutation).toHaveBeenCalledWith(expect.objectContaining({
				entity: 'highlights', id: row.id, op: 'upsert',
				data: expect.objectContaining({ locator: row.locator, position: row.position, text: row.text, color: row.color, chapter: row.chapter })
			}));
		}
		expect(reader.addAnnotation).toHaveBeenCalledWith(expect.objectContaining({ id: rows[0].id, hasNote: true }));
		expect(reader.addAnnotation).toHaveBeenCalledWith(expect.objectContaining({ id: rows[1].id, hasNote: false }));
		controller.dispose();
	});

	it('keeps a queued colour change that lands during a failing flush', async () => {
		const { controller, reader } = await pdfController();
		const mark = await controller.addHighlight({ text: 'Mark', fraction: 0, locator: { type: 'pdf', page: 5 } }, 'yellow');
		await controller.saveNote({ id: mark!.id, highlightId: mark!.id, body: 'First', original: '', editing: false, color: 'yellow' });
		const log = vi.spyOn(console, 'error').mockImplementation(() => {});
		let reject!: (error: Error) => void;
		vi.mocked(saveMutation).mockReturnValueOnce(new Promise((_, fail) => { reject = fail; }));

		controller.flushNoteDraft({ id: mark!.id, highlightId: mark!.id, body: 'Second', original: 'First', editing: true, color: 'yellow' });
		await vi.waitFor(() => expect(controller.highlights[0]).toMatchObject({ body_md: 'Second' }));
		const recolour = controller.updateHighlight(controller.highlights[0], { color: 'teal' });

		// The colour edit waits behind the flush instead of landing inside its rollback window.
		expect(controller.highlights[0]).toMatchObject({ color: 'yellow' });
		reject(new Error('Save failed'));
		await vi.waitFor(() => expect(controller.highlights[0]).toMatchObject({ body_md: 'First' }));

		expect(await recolour).toBe(true);
		expect(controller.highlights[0]).toMatchObject({ id: mark!.id, color: 'teal' });
		await vi.waitFor(() => expect(reader.addAnnotation).toHaveBeenLastCalledWith(expect.objectContaining({ id: mark!.id, color: 'teal', hasNote: true })));
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({
			entity: 'highlights', id: mark!.id, data: expect.objectContaining({ color: 'teal' })
		}));
		log.mockRestore();
		controller.dispose();
	});

	it('restores the body and every part highlight when a comment recolour is rejected', async () => {
		const { controller, reader } = await pdfController();
		const part = (page: number) => ({ text: `Page ${page}`, fraction: 0, locator: { type: 'pdf' as const, page, group: 'comment-31' } });
		await controller.addHighlight(part(1), 'blue');
		await controller.addHighlight(part(2), 'blue');
		const rows = [...controller.highlights];
		await controller.saveNote({ id: rows[0].id, highlightId: rows[0].id, body: 'Spans two pages', original: '', editing: false, color: 'blue' });
		vi.mocked(reader.addAnnotation).mockClear();
		vi.mocked(reader.removeAnnotation).mockClear();
		const log = vi.spyOn(console, 'error').mockImplementation(() => {});
		vi.mocked(saveMutation).mockRejectedValueOnce(new Error('Save failed'));

		expect(await controller.updateNoteColor(controller.highlights[0], 'teal')).toBe(false);

		expect(controller.highlights.map((row) => row.id)).toEqual(rows.map((row) => row.id));
		expect(controller.highlights.map((row) => row.color)).toEqual(['blue', 'blue']);
		expect(controller.highlights.find((row) => row.id === rows[0].id)).toMatchObject({ body_md: 'Spans two pages' });
		for (const row of rows) {
			// One repaint for the optimistic recolour and one for the rollback.
			expect(vi.mocked(reader.removeAnnotation).mock.calls.filter(([annotation]) => annotation.id === row.id)).toHaveLength(2);
			expect(vi.mocked(reader.addAnnotation).mock.calls.filter(([annotation]) => annotation.id === row.id)).toHaveLength(2);
		}
		expect(reader.removeAnnotation).toHaveBeenLastCalledWith(expect.objectContaining({ id: rows[1].id, color: 'teal' }));
		expect(reader.addAnnotation).toHaveBeenCalledWith(expect.objectContaining({ id: rows[0].id, color: 'blue', hasNote: true }));
		expect(reader.addAnnotation).toHaveBeenCalledWith(expect.objectContaining({ id: rows[1].id, color: 'blue', hasNote: false }));
		expect(controller.actionError).not.toBe('');
		log.mockRestore();
		controller.dispose();
	});

	it('deletes a comment queued behind a failing flush without resurrecting it', async () => {
		const { controller } = await pdfController();
		const marked = await controller.addHighlight({ text: 'Mark', fraction: 0, locator: { type: 'pdf', page: 6 } }, 'blue');
		const doomed = await controller.addHighlight({ text: 'Doomed', fraction: 0, locator: { type: 'pdf', page: 7 } }, 'blue');
		await controller.saveNote({ id: marked!.id, highlightId: marked!.id, body: 'Kept', original: '', editing: false, color: 'blue' });
		await controller.saveNote({ id: doomed!.id, highlightId: doomed!.id, body: 'Doomed body', original: '', editing: false, color: 'blue' });
		const log = vi.spyOn(console, 'error').mockImplementation(() => {});
		let reject!: (error: Error) => void;
		vi.mocked(saveMutation).mockReturnValueOnce(new Promise((_, fail) => { reject = fail; }));

		controller.flushNoteDraft({ id: marked!.id, highlightId: marked!.id, body: 'Kept again', original: 'Kept', editing: true, color: 'blue' });
		await vi.waitFor(() => expect(controller.highlights.find((row) => row.id === marked!.id)).toMatchObject({ body_md: 'Kept again' }));
		const deleting = controller.deleteNote(controller.highlights.find((row) => row.id === doomed!.id)!, { confirm: false });
		const pushed = () => vi.mocked(saveMutation).mock.calls.map(([mutation]) => mutation)
			.some((mutation) => mutation.entity === 'highlights' && mutation.op === 'delete' && 'id' in mutation && mutation.id === doomed!.id);
		// The delete waits behind the flush instead of landing inside its rollback window.
		expect(pushed()).toBe(false);

		reject(new Error('Save failed'));
		await vi.waitFor(() => expect(controller.highlights.find((row) => row.id === marked!.id)).toMatchObject({ body_md: 'Kept' }));

		expect(await deleting).toBe(true);
		expect(controller.highlights.map((row) => row.id)).toEqual([marked!.id]);
		expect(pushed()).toBe(true);
		log.mockRestore();
		controller.dispose();
	});

	it('restores a grouped comment body when undone from another part', async () => {
		const { controller, reader } = await pdfController();
		const part = (page: number) => ({ text: `Page ${page}`, fraction: 0, locator: { type: 'pdf' as const, page, group: 'comment-14' } });
		await controller.addHighlight(part(1), 'blue');
		await controller.addHighlight(part(2), 'blue');
		const rows = [...controller.highlights];
		await controller.saveNote({ id: rows[0].id, highlightId: rows[0].id, body: 'Spans two pages', original: '', editing: false });
		const commented = [...controller.highlights];
		expect(commented[0]).toMatchObject({ body_md: 'Spans two pages' });
		expect(await controller.removeHighlight(rows[1], { confirm: false })).toBe(true);
		vi.mocked(saveMutation).mockClear();
		vi.mocked(reader.addAnnotation).mockClear();

		// The owner row went with the group, so the undo writes the body back onto it.
		expect(await controller.restoreDeletedAnnotation({ kind: 'mark', row: commented[0], rows: commented })).toBe(true);

		expect(saveMutation).toHaveBeenCalledWith(expect.objectContaining({
			entity: 'highlights', id: rows[0].id, data: expect.objectContaining({ body_md: 'Spans two pages' })
		}));
		expect(controller.highlights.find((row) => row.id === rows[0].id)).toMatchObject({ body_md: 'Spans two pages' });
		expect(reader.addAnnotation).toHaveBeenCalledWith(expect.objectContaining({ id: rows[0].id, hasNote: true }));
		expect(reader.addAnnotation).toHaveBeenCalledWith(expect.objectContaining({ id: rows[1].id, hasNote: false }));
		controller.dispose();
	});
	it('passes highlight styles through creation and updates', async () => {
		let events: ReaderEvents;
		const reader = {
			open: vi.fn(), applySettings: vi.fn(), addAnnotation: vi.fn(), removeAnnotation: vi.fn(), destroy: vi.fn(async () => {}),
			goTo: vi.fn(async () => events.relocate({ fraction: 0, locator: { type: 'pdf', page: 1 } })),
			previous: vi.fn(), next: vi.fn()
		};
		vi.mocked(createReader).mockImplementation(async (_format, _surface, next) => { events = next; return reader; });
		const controller = createReaderController(params);
		await controller.retry();
		// attach only passes the surface through to the mocked engine.
		vi.stubGlobal('document', { hidden: true });
		await controller.attach({} as HTMLElement);
		await controller.addHighlight({ text: 'Text', fraction: 0, locator: { type: 'pdf', page: 1 } }, 'green', 'underline');
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({ data: expect.objectContaining({ style: 'underline' }) }));
		expect(controller.highlights[0].style).toBe('underline');
		await controller.updateHighlight(controller.highlights[0], { style: 'strikeout' });
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({ data: expect.objectContaining({ color: 'green', style: 'strikeout' }) }));
		expect(controller.highlights[0].style).toBe('strikeout');
		await controller.updateHighlight(controller.highlights[0], { color: '#A1B2C3' });
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({ data: expect.objectContaining({ color: '#a1b2c3', style: 'strikeout' }) }));
		expect(controller.highlights[0].color).toBe('#a1b2c3');
		await controller.updateHighlight(controller.highlights[0], { style: 'highlight' });
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({ data: expect.objectContaining({ color: '#a1b2c3', style: 'highlight' }) }));
		const calls = vi.mocked(saveMutation).mock.calls.length;
		const log = vi.spyOn(console, 'error').mockImplementation(() => {});
		expect(await controller.updateHighlight(controller.highlights[0], { color: 'invalid' })).toBe(false);
		expect(vi.mocked(saveMutation)).toHaveBeenCalledTimes(calls);
		expect(controller.actionError).not.toBe('');
		log.mockRestore();
		// The live row is authoritative, so a caller's stale snapshot cannot clobber its colour or body.
		const stale = { ...controller.highlights[0], color: 'yellow', body_md: 'Unsaved body' };
		expect(await controller.updateHighlight(stale, { style: 'underline' })).toBe(true);
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({
			data: expect.objectContaining({ color: '#a1b2c3', body_md: '', style: 'underline' })
		}));
		const added = await controller.addHighlight(
			{ text: 'Hex', fraction: 0, locator: { type: 'pdf', page: 1 } }, '#ABCDEF'
		);
		expect(added?.color).toBe('#abcdef');
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({
			data: expect.objectContaining({ color: '#abcdef' })
		}));
		controller.dispose();
	});

	it('recolours a re-marked reflow range instead of adding a duplicate row', async () => {
		const locator = { type: 'cfi' as const, value: 'epubcfi(/6/2!/4/4,/1:0,/1:29)' };
		vi.mocked(getBook).mockResolvedValue({ ...book, files: [{ ...book.files[0], format: 'epub' }] });
		let events: ReaderEvents;
		const reader = {
			open: vi.fn(), applySettings: vi.fn(), addAnnotation: vi.fn(), removeAnnotation: vi.fn(), destroy: vi.fn(async () => {}),
			goTo: vi.fn(async () => events.relocate({ fraction: 0, locator })),
			previous: vi.fn(), next: vi.fn()
		};
		vi.mocked(createReader).mockImplementation(async (_format, _surface, next) => { events = next; return reader; });
		const controller = createReaderController(params);
		await controller.retry();
		vi.stubGlobal('document', { hidden: true });
		await controller.attach({} as HTMLElement);
		const selection = { text: 'A passage', fraction: 0, locator };
		const first = await controller.addHighlight(selection, 'yellow');
		vi.mocked(reader.addAnnotation).mockClear();
		vi.mocked(reader.removeAnnotation).mockClear();

		// Picking another colour for the same range, for example after selecting it again, is an update.
		const recoloured = await controller.addHighlight(selection, 'blue');
		expect(controller.highlights).toHaveLength(1);
		expect(recoloured).toMatchObject({ id: first!.id, color: 'blue' });
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({
			entity: 'highlights', id: first!.id, op: 'upsert', data: expect.objectContaining({ color: 'blue', locator })
		}));
		expect(reader.removeAnnotation).toHaveBeenCalledWith(expect.objectContaining({ id: first!.id, color: 'yellow' }));
		expect(reader.addAnnotation).toHaveBeenLastCalledWith(expect.objectContaining({ id: first!.id, color: 'blue' }));

		// A different range in the same file still becomes its own row.
		const other = await controller.addHighlight({ ...selection, locator: { type: 'cfi', value: 'epubcfi(/6/2!/4/6,/1:0,/1:9)' } }, 'green');
		expect(controller.highlights).toHaveLength(2);
		expect(other!.id).not.toBe(first!.id);
		controller.dispose();
	});

	async function reflowController(seed: Highlight[] = []) {
		const locator = { type: 'cfi' as const, value: 'epubcfi(/6/2!/4/4,/1:0,/1:29)' };
		vi.mocked(getBook).mockResolvedValue({ ...book, files: [{ ...book.files[0], format: 'epub' }] });
		vi.mocked(getBookState).mockResolvedValue({ ...empty, highlights: seed });
		let events!: ReaderEvents;
		const reader = {
			open: vi.fn(), applySettings: vi.fn(), addAnnotation: vi.fn(), removeAnnotation: vi.fn(), destroy: vi.fn(async () => {}),
			goTo: vi.fn(async () => events.relocate({ fraction: 0, locator })),
			previous: vi.fn(), next: vi.fn()
		};
		vi.mocked(createReader).mockImplementation(async (_format, _surface, next) => { events = next; return reader; });
		const controller = createReaderController(params);
		await controller.retry();
		vi.stubGlobal('document', { hidden: true });
		await controller.attach({} as HTMLElement);
		return { controller, reader, locator };
	}

	it('finds only the live mark on the open file that owns the reflow locator', async () => {
		const range = 'epubcfi(/6/2!/4/4,/1:0,/1:29)';
		const row = (patch: Partial<Highlight>): Highlight => ({
			id: 'mark', book_id: 21, book_file_id: 31, locator: { type: 'cfi', value: range },
			position: 0, text: 'A passage', body_md: '', color: 'red', style: 'highlight', chapter: null,
			created_at: '', updated_at: '', deleted_at: null, rev: 1, ...patch
		});
		const { controller, locator } = await reflowController([
			row({ id: 'same-range' }),
			row({ id: 'other-file', book_file_id: 32 }),
			row({ id: 'deleted', deleted_at: '2026-11-03T00:00:00Z' }),
			row({ id: 'other-range', locator: { type: 'cfi', value: 'epubcfi(/6/2!/4/6,/1:0,/1:9)' } })
		]);
		expect(controller.findMarkAt(locator)).toMatchObject({ id: 'same-range', color: 'red', style: 'highlight' });
		expect(controller.findMarkAt({ type: 'cfi', value: 'epubcfi(/6/2!/4/8,/1:0,/1:3)' })).toBeNull();
		// A per-page PDF locator never matches a reflow CFI, so the PDF mark toolbar stays out of this.
		expect(controller.findMarkAt({ type: 'pdf', page: 1 })).toBeNull();
		controller.dispose();
	});

	it('restores the appearance a cancelled comment recoloured in place', async () => {
		const { controller, reader, locator } = await reflowController();
		const selection = { text: 'A passage', fraction: 0, locator };
		const mark = await controller.addHighlight(selection, 'red');
		// The Comment action recolours the range it found in place, so the row keeps its id.
		const recoloured = await controller.addHighlight(selection, 'yellow');
		expect(recoloured).toMatchObject({ id: mark!.id, color: 'yellow' });
		expect(controller.findMarkAt(locator)).toMatchObject({ id: mark!.id, color: 'yellow' });
		vi.mocked(reader.addAnnotation).mockClear();
		vi.mocked(reader.removeAnnotation).mockClear();

		expect(await controller.updateMarkAppearance(mark!.id, 'red', 'highlight')).toBe(true);
		expect(controller.highlights).toHaveLength(1);
		expect(controller.highlights[0]).toMatchObject({ id: mark!.id, color: 'red', style: 'highlight' });
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({
			entity: 'highlights', id: mark!.id, op: 'upsert',
			data: expect.objectContaining({ color: 'red', style: 'highlight', locator })
		}));
		expect(reader.removeAnnotation).toHaveBeenCalledWith(expect.objectContaining({ id: mark!.id, color: 'yellow' }));
		expect(reader.addAnnotation).toHaveBeenLastCalledWith(expect.objectContaining({ id: mark!.id, color: 'red' }));

		// An unchanged appearance writes nothing, and an unknown row cannot be repainted.
		const writes = vi.mocked(saveMutation).mock.calls.length;
		expect(await controller.updateMarkAppearance(mark!.id, 'red', 'highlight')).toBe(true);
		expect(vi.mocked(saveMutation)).toHaveBeenCalledTimes(writes);
		expect(await controller.updateMarkAppearance('missing', 'red', 'highlight')).toBe(false);
		controller.dispose();
	});

	it('reveals a URL-driven annotation only after its goTo succeeds and numbers each request', async () => {
		const row = {
			...input, id: 'target', book_id: 21, book_file_id: 31,
			created_at: '', updated_at: '', deleted_at: null, rev: 1
		};
		vi.mocked(getBookState).mockResolvedValue({ ...empty, page_annotations: [row, { ...row, id: 'second' }] });
		let events!: ReaderEvents;
		const goTo = vi.fn(async () => events.relocate({ fraction: 0.8, locator: { type: 'pdf', page: 1 } }));
		vi.mocked(createReader).mockImplementation(async (_format, _surface, next) => {
			events = next;
			return { open: vi.fn(), applySettings: vi.fn(), addAnnotation: vi.fn(), removeAnnotation: vi.fn(),
				destroy: vi.fn(async () => {}), previous: vi.fn(), next: vi.fn(), goTo };
		});
		let current = { ...params(), annotationId: 'target' };
		const controller = createReaderController(() => current);
		await controller.retry();
		vi.stubGlobal('document', { hidden: true });
		await controller.attach({} as HTMLElement);
		expect(controller.activeAnnotation).toEqual({ id: 'target', kind: 'insert' });
		const first = controller.revealRequest;
		expect(first).toMatchObject({ id: 'target', kind: 'insert' });

		// Opening another link clears both fields, then the next successful jump numbers higher.
		current = { ...current, annotationId: 'second' };
		await controller.retry();
		expect(controller.activeAnnotation).toBeNull();
		expect(controller.revealRequest).toBeNull();
		await controller.attach({} as HTMLElement);
		expect(controller.activeAnnotation).toEqual({ id: 'second', kind: 'insert' });
		expect(controller.revealRequest?.seq).toBeGreaterThan(first!.seq);
		controller.dispose();
	});

	it('records no reveal when the URL-driven jump fails and marks a highlight reveal as a mark', async () => {
		const highlight: Highlight = {
			id: 'mark', book_id: 21, book_file_id: 31, locator: { type: 'pdf', page: 2, rects: [{ ...input.locator.rect }] },
			position: 0, text: 'Passage', body_md: '', color: 'green', style: 'highlight', chapter: null,
			created_at: '', updated_at: '', deleted_at: null, rev: 1
		};
		vi.mocked(getBookState).mockResolvedValue({ ...empty, highlights: [highlight] });
		function readerFor(failPage: number | null) {
			let events!: ReaderEvents;
			const goTo = vi.fn(async (target: number | { page?: number; type?: string }) => {
				if (typeof target !== 'number' && target.page === failPage) throw new Error('Render failed');
				return events.relocate({ fraction: 0, locator: { type: 'pdf', page: 1 } });
			});
			vi.mocked(createReader).mockImplementation(async (_format, _surface, next) => {
				events = next;
				return { open: vi.fn(), applySettings: vi.fn(), addAnnotation: vi.fn(), removeAnnotation: vi.fn(),
					destroy: vi.fn(async () => {}), previous: vi.fn(), next: vi.fn(), goTo };
			});
		}
		vi.stubGlobal('document', { hidden: true });
		readerFor(null);
		const controller = createReaderController(() => ({ ...params(), highlightId: 'mark' }));
		await controller.retry();
		await controller.attach({} as HTMLElement);
		expect(controller.activeAnnotation).toEqual({ id: 'mark', kind: 'mark' });
		expect(controller.revealRequest).toMatchObject({ kind: 'mark' });
		controller.dispose();

		readerFor(2);
		const failed = createReaderController(() => ({ ...params(), highlightId: 'mark' }));
		await failed.retry();
		const log = vi.spyOn(console, 'error').mockImplementation(() => {});
		await failed.attach({} as HTMLElement);
		expect(failed.activeAnnotation).toBeNull();
		expect(failed.revealRequest).toBeNull();
		expect(failed.actionError).not.toBe('');
		log.mockRestore();
		failed.dispose();
	});

	it('clears the active mark on a successful delete and restores it when the delete fails', async () => {
		let events!: ReaderEvents;
		const reader = {
			open: vi.fn(), applySettings: vi.fn(), addAnnotation: vi.fn(), removeAnnotation: vi.fn(async () => {}),
			destroy: vi.fn(async () => {}), previous: vi.fn(), next: vi.fn(),
			goTo: vi.fn(async () => events.relocate({ fraction: 0, locator: { type: 'pdf', page: 1 } }))
		};
		vi.mocked(createReader).mockImplementation(async (_format, _surface, next) => { events = next; return reader; });
		const controller = createReaderController(params);
		await controller.retry();
		vi.stubGlobal('document', { hidden: true });
		await controller.attach({} as HTMLElement);
		const mark = (await controller.addHighlight({ text: 'Mark', fraction: 0, locator: { type: 'pdf', page: 1 } }, 'green'))!;
		const active = { id: mark.id, kind: 'mark' as const };
		controller.setActiveAnnotation(active);
		expect(await controller.removeHighlight(mark, { confirm: false })).toBe(true);
		expect(controller.activeAnnotation).toBeNull();
		expect(await controller.restoreDeletedAnnotation({ kind: 'mark', row: mark, rows: [mark] })).toBe(true);
		controller.setActiveAnnotation(active);
		const log = vi.spyOn(console, 'error').mockImplementation(() => {});
		vi.mocked(saveMutation).mockRejectedValueOnce(new Error('Rejected delete'));
		expect(await controller.removeHighlight(mark, { confirm: false })).toBe(false);
		expect(controller.activeAnnotation).toEqual(active);
		log.mockRestore();
		controller.dispose();
	});

	it('clears the active insert on a successful delete and restores it when the delete fails', async () => {
		const controller = createReaderController(params);
		await controller.retry();
		expect(await controller.addPageAnnotation(input)).toBe(true);
		const row = controller.pageAnnotations[0];
		const active = { id: row.id, kind: 'insert' as const };
		controller.setActiveAnnotation(active);
		expect(await controller.removePageAnnotation(row)).toBe(true);
		expect(controller.activeAnnotation).toBeNull();
		expect(await controller.restorePageAnnotation(row)).toBe(true);
		controller.setActiveAnnotation(active);
		const log = vi.spyOn(console, 'error').mockImplementation(() => {});
		vi.mocked(saveMutation).mockRejectedValueOnce(new Error('Rejected delete'));
		expect(await controller.removePageAnnotation(row)).toBe(false);
		expect(controller.activeAnnotation).toEqual(active);
		log.mockRestore();
		controller.dispose();
	});

	it('keeps the chosen chapter on the optimistic highlight and bookmark rows', async () => {
		let events: ReaderEvents;
		const reader = {
			open: vi.fn(), applySettings: vi.fn(), addAnnotation: vi.fn(), removeAnnotation: vi.fn(), destroy: vi.fn(async () => {}),
			goTo: vi.fn(async () => events.relocate({ fraction: 0, locator: { type: 'pdf', page: 1 } })),
			previous: vi.fn(), next: vi.fn()
		};
		vi.mocked(createReader).mockImplementation(async (_format, _surface, next) => { events = next; return reader; });
		const controller = createReaderController(params);
		await controller.retry();
		vi.stubGlobal('document', { hidden: true });
		await controller.attach({} as HTMLElement);

		await controller.addHighlight({ text: 'Text', fraction: 0, locator: { type: 'pdf', page: 2 }, chapter: 'Part One' }, 'yellow');
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({ data: expect.objectContaining({ chapter: 'Part One' }) }));
		expect(controller.highlights[0]).toMatchObject({ chapter: 'Part One' });

		await controller.addBookmark({ label: 'Here', at: { fraction: 0, locator: { type: 'pdf', page: 2 }, chapter: 'Part One' } });
		expect(saveMutation).toHaveBeenLastCalledWith(expect.objectContaining({ entity: 'bookmarks', data: expect.objectContaining({ chapter: 'Part One' }) }));
		expect(controller.bookmarks[0]).toMatchObject({ label: 'Here', chapter: 'Part One' });
		controller.dispose();
	});
});
