import { describe, expect, it, vi } from 'vitest';
import type { Highlight } from '#lib/reader/types.js';
import { annotationRowIds } from './delete.js';

function row(id: string, options: { group?: string; deleted?: boolean; book?: number } = {}): Highlight {
	return {
		id,
		book_id: options.book ?? 1,
		book_file_id: 7,
		locator: options.group
			? { type: 'pdf', page: 1, group: options.group }
			: { type: 'cfi', value: `epubcfi(/${id})` },
		position: 0.1,
		text: id,
		body_md: '',
		asset_sha256: null,
		color: 'yellow',
		style: 'highlight',
		chapter: null,
		created_at: '2026-01-01T00:00:00Z',
		updated_at: '2026-01-01T00:00:00Z',
		deleted_at: options.deleted ? '2026-01-02T00:00:00Z' : null,
		rev: 1
	};
}

describe('annotationRowIds', () => {
	it('expands a shared PDF group and leaves unrelated rows alone', async () => {
		const load = vi.fn(async () => [row('a', { group: 'g' }), row('b', { group: 'g' }), row('c')]);
		await expect(annotationRowIds([{ id: 'a', book_id: 1, kind: 'comment' }], load))
			.resolves.toEqual(['a', 'b']);
		expect(load).toHaveBeenCalledTimes(1);
	});

	it('merges selections that point at the same group and skips tombstoned rows', async () => {
		const load = vi.fn(async () => [
			row('a', { group: 'g' }),
			row('b', { group: 'g' }),
			row('c', { group: 'g', deleted: true })
		]);
		const ids = await annotationRowIds([
			{ id: 'a', book_id: 1, kind: 'comment' },
			{ id: 'b', book_id: 1, kind: 'highlight' }
		], load);
		expect(ids).toEqual(['a', 'b']);
	});

	it('loads each book once and drops rows that already disappeared', async () => {
		const load = vi.fn(async (bookId: number) => bookId === 1 ? [row('a')] : [row('z', { book: 2 })]);
		const ids = await annotationRowIds([
			{ id: 'a', book_id: 1, kind: 'highlight' },
			{ id: 'gone', book_id: 1, kind: 'highlight' },
			{ id: 'z', book_id: 2, kind: 'strikeout' }
		], load);
		expect(ids).toEqual(['a', 'z']);
		expect(load.mock.calls).toEqual([[1], [2]]);
	});

	it('keeps the selected ids when a book cannot be read', async () => {
		const error = vi.spyOn(console, 'error').mockImplementation(() => {});
		const load = vi.fn(async () => { throw new TypeError('offline'); });
		const ids = await annotationRowIds([
			{ id: 'x', book_id: 1, kind: 'comment' },
			{ id: 'y', book_id: 1, kind: 'comment' }
		], load);
		expect(ids).toEqual(['x', 'y']);
		error.mockRestore();
	});

	it('never deletes a review through the highlight rows', async () => {
		const load = vi.fn(async () => [row('a')]);
		await expect(annotationRowIds([{ id: '9', book_id: 1, kind: 'review' }], load)).resolves.toEqual([]);
		expect(load).not.toHaveBeenCalled();
	});
});
