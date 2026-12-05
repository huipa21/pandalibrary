import { beforeEach, describe, expect, it, vi } from 'vitest';
import { libraryChoiceRequired, libraryChoiceRequiredCode, normalizeTrashFilters, trashApi, type TrashItem } from './api.js';
import { ApiError } from '#lib/api/client.js';

const { request } = vi.hoisted(() => ({ request: vi.fn() }));
vi.mock('#lib/api/client.js', async (importOriginal) => ({
	...await importOriginal() as Record<string, unknown>,
	api: { request }
}));

beforeEach(() => request.mockReset());

describe('Trash API', () => {
	it('loads all details or repeats the filter query per canonical type', async () => {
		request.mockResolvedValue({ items: [] });
		await expect(trashApi.list()).resolves.toEqual([]);
		expect(request).toHaveBeenLastCalledWith('/trash', { signal: undefined, cache: 'no-store' });
		const controller = new AbortController();
		await trashApi.list('  a & b  ', ['format', 'book', 'book'], controller.signal);
		expect(request).toHaveBeenLastCalledWith('/trash?filter=book&filter=format&search=a+%26+b', {
			signal: controller.signal, cache: 'no-store'
		});
	});

	it('passes a note comment body through the list response unchanged', async () => {
		const note: TrashItem = {
			id: 'note:1', type: 'note', title: 'Deleted annotation', body: 'A **useful** comment',
			deletedAt: '2026-10-01T09:00:00Z'
		};
		const highlight: TrashItem = {
			id: 'highlight:3', type: 'highlight', title: 'Deleted highlight', deletedAt: '2026-10-01T09:00:00Z'
		};
		request.mockResolvedValue({ items: [note, highlight] });
		const items = await trashApi.list();
		expect(items[0].body).toBe('A **useful** comment');
		expect(items[1]).not.toHaveProperty('body');
	});

	it('keeps repeated filters unique and in canonical order', () => {
		expect(normalizeTrashFilters(['review', 'book', 'review', 'word']))
			.toEqual(['book', 'word', 'review']);
		expect(normalizeTrashFilters([])).toEqual([]);
	});

	it('lists libraries after the book families in canonical order', () => {
		expect(normalizeTrashFilters(['note', 'library', 'book'])).toEqual(['book', 'library', 'note']);
	});

	it('sends a library decision with a restore and never with a purge', async () => {
		request.mockResolvedValue(undefined);
		const book: TrashItem = {
			id: '8', type: 'book', title: 'Book', deletedAt: '2026-11-15T00:00:00Z', libraryId: 3, libraryTrashed: true
		};
		await trashApi.act('restore', [book], { library: { action: 'restore' } });
		expect(request).toHaveBeenLastCalledWith('/trash/restore', {
			method: 'POST', body: { items: [{ id: '8', type: 'book' }], library: { action: 'restore' } }, signal: undefined
		});
		await trashApi.act('restore', [book], { library: { action: 'keep', id: 4 }, signal: undefined });
		expect(request).toHaveBeenLastCalledWith('/trash/restore', {
			method: 'POST', body: { items: [{ id: '8', type: 'book' }], library: { action: 'keep', id: 4 } }, signal: undefined
		});
		await trashApi.act('delete', [book], { library: { action: 'restore' } });
		expect(request).toHaveBeenLastCalledWith('/trash', {
			method: 'DELETE', body: { items: [{ id: '8', type: 'book' }] }, signal: undefined
		});
	});

	it('recognizes only the 409 library-choice problem as a required decision', () => {
		const choiceRequired = new ApiError(409, 'Conflict', '{}', {
			status: 409, detail: 'Choose a library.', code: libraryChoiceRequiredCode,
			items: [{ id: '8', type: 'book' }]
		});
		expect(libraryChoiceRequired(choiceRequired)).toBe(true);
		expect(libraryChoiceRequired(new ApiError(409, 'Conflict', '{}', { status: 409, code: 'other' }))).toBe(false);
		expect(libraryChoiceRequired(new ApiError(409, 'Conflict', '{}'))).toBe(false);
		expect(libraryChoiceRequired(new ApiError(500, 'Error', '{}', { status: 500, code: libraryChoiceRequiredCode }))).toBe(false);
		expect(libraryChoiceRequired(new Error('Conflict'))).toBe(false);
	});

	it('sends opaque, typed IDs without display fields for individual and group actions', async () => {
		request.mockResolvedValue(undefined);
		const book: TrashItem = { id: '8', type: 'book', title: 'Book', deletedAt: '2026-11-15T00:00:00Z' };
		const entry: TrashItem = { ...book, type: 'word', id: 'entry:a/b' };
		const note: TrashItem = { ...book, type: 'note', id: 'highlight:a/b', body: 'A **useful** comment' };
		await trashApi.act('restore', [book]);
		expect(request).toHaveBeenLastCalledWith('/trash/restore', {
			method: 'POST', body: { items: [{ id: '8', type: 'book' }] }, signal: undefined
		});
		await trashApi.act('delete', [book, entry, note]);
		expect(request).toHaveBeenLastCalledWith('/trash', {
			method: 'DELETE', body: { items: [
				{ id: '8', type: 'book' }, { id: 'entry:a/b', type: 'word' }, { id: 'highlight:a/b', type: 'note' }
			] },
			signal: undefined
		});
	});
});
