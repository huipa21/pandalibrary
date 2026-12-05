import { describe, expect, it } from 'vitest';
import type { BookState, Highlight, PageAnnotation } from '#lib/reader/types.js';
import { replayMutations } from './state.js';
import type { OutboxEntry } from './types.js';

const now = Date.parse('2026-11-08T00:00:00Z');
const iso = new Date(now).toISOString();
const empty: BookState = { user_book: null, progress: null, highlights: [], bookmarks: [], page_annotations: [] };
const page: PageAnnotation = {
	id: '018f0f7e-7b00-7000-8000-000000000001', book_id: 21, book_file_id: 3, kind: 'text',
	locator: { type: 'pdf', page: 1, rect: { x: 0, y: 0, width: 1, height: 1 } }, position: 0.2,
	data: { text: 'Saved', color: '#000000', size: 0.02 },
	created_at: iso, updated_at: iso, deleted_at: null, rev: 1
};
const change = (at: number, status: OutboxEntry['status'] = 'pending'): OutboxEntry => ({
	account: 1, sequence: 1, status,
	mutation: {
		entity: 'page_annotations', id: page.id, op: 'upsert', updated_at: at,
		data: {
			book_id: 21, book_file_id: 3, kind: 'text', locator: page.locator, position: 0.2,
			data: { text: 'Edited', color: '#000000', size: 0.02 }
		}
	}
});

describe('offline annotation replay', () => {
	it('replays CFI text and ink inserts after reopening without changing their anchors', () => {
		const locator = { type: 'cfi', value: 'epubcfi(/6/2!/4/2:5)', rect: page.locator.rect };
		const text = change(now);
		text.mutation.data.locator = locator;
		const ink: OutboxEntry = { ...change(now + 1), sequence: 2, mutation: {
			...change(now + 1).mutation, id: '018f0f7e-7b00-7000-8000-000000000002',
			data: { book_id: 21, book_file_id: 3, kind: 'ink', locator, position: 0.2,
				data: { color: '#000000', width: 0.003, strokes: [[0, 0, 1, 1]] } }
		} };
		const reopened = replayMutations(21, empty, [], [text, ink]).state.page_annotations;
		expect(reopened).toMatchObject([
			{ kind: 'text', locator, data: { text: 'Edited' } },
			{ kind: 'ink', locator, data: { strokes: [[0, 0, 1, 1]] } }
		]);
	});

	it('uses LWW for edits and deletes and ignores rejected or stale rows', () => {
		const base = { ...empty, page_annotations: [page] };
		expect(replayMutations(21, base, [], [change(now - 1)]).state.page_annotations).toEqual([page]);
		expect(replayMutations(21, base, [], [change(now + 1, 'stale')]).state.page_annotations).toEqual([page]);
		expect(replayMutations(21, base, [], [change(now + 1, 'rejected')]).state.page_annotations).toEqual([page]);
		expect(replayMutations(21, base, [], [change(now + 1)]).state.page_annotations)
			.toMatchObject([{ data: { text: 'Edited' }, created_at: iso }]);
		const deletion: OutboxEntry = {
			account: 1, sequence: 2, status: 'pending',
			mutation: { entity: 'page_annotations', id: page.id, op: 'delete', updated_at: now + 2, data: {} }
		};
		expect(replayMutations(21, base, [], [change(now + 1), deletion, change(now + 1)]).state.page_annotations)
			.toEqual([]);
		const tombstone = { ...page, updated_at: new Date(now + 2).toISOString(), deleted_at: new Date(now + 2).toISOString() };
		expect(replayMutations(21, empty, [], [change(now + 1)], [tombstone]).state.page_annotations).toEqual([]);
		expect(replayMutations(21, empty, [], [change(now + 3)], [tombstone]).state.page_annotations)
			.toMatchObject([{ created_at: iso, data: { text: 'Edited' } }]);
	});

	it('preserves the style when replaying an older highlight mutation', () => {
		const highlight = {
			id: 'highlight', book_id: 21, book_file_id: 3, locator: { type: 'pdf', page: 1 },
			position: 0.2, text: 'text', body_md: 'Saved', color: 'yellow', style: 'underline' as const, chapter: null,
			created_at: iso, updated_at: iso, deleted_at: null, rev: 1
		};
		const mutation: OutboxEntry = {
			account: 1, sequence: 1, status: 'pending',
			mutation: {
				entity: 'highlights', id: highlight.id, op: 'upsert', updated_at: now + 1,
				data: {
					book_id: 21, book_file_id: 3, locator: highlight.locator, position: 0.2,
					text: 'text', color: 'blue', chapter: null
				}
			}
		};
		expect(replayMutations(21, { ...empty, highlights: [highlight] }, [], [mutation]).state.highlights)
			.toMatchObject([{ color: 'blue', style: 'underline' }]);
		expect(replayMutations(21, empty, [], [mutation]).state.highlights)
			.toMatchObject([{ color: 'blue', style: 'highlight' }]);
	});

	it('returns page annotations in the same position and ID order as the server', () => {
		const later = { ...page, id: '018f0f7e-7b00-7000-8000-000000000003', position: 0.8 };
		const samePosition = { ...page, id: '018f0f7e-7b00-7000-8000-000000000002' };
		const result = replayMutations(21, { ...empty, page_annotations: [later, samePosition, page] }, [], []);
		expect(result.state.page_annotations?.map((item) => item.id)).toEqual([page.id, samePosition.id, later.id]);
	});
});

describe('offline comment replay', () => {
	const mark: Highlight = {
		id: '018f0f7e-7b00-7000-8000-00000000000a', book_id: 21, book_file_id: 3,
		locator: { type: 'pdf', page: 1 }, position: 0.4, text: 'Marked', body_md: 'Saved',
		color: 'yellow', style: 'highlight', chapter: null,
		created_at: iso, updated_at: iso, deleted_at: null, rev: 1
	};
	const data = {
		book_id: 21, book_file_id: 3, locator: { type: 'pdf', page: 1 }, position: 0.4,
		text: 'Marked', body_md: 'Saved', color: 'yellow', style: 'highlight', chapter: null
	};
	const edit = (at: number, patch: Record<string, unknown>): OutboxEntry => ({
		account: 1, sequence: 1, status: 'pending',
		mutation: { entity: 'highlights', id: mark.id, op: 'upsert', updated_at: at, data: { ...data, ...patch } }
	});

	it('keeps an offline colour-only edit and preserves the body when a queued upsert omits it', () => {
		const base = { ...empty, highlights: [mark] };
		expect(replayMutations(21, base, [], [edit(now + 1, { color: 'green' })]).state.highlights)
			.toMatchObject([{ color: 'green', body_md: 'Saved' }]);
		const { body_md: _body, ...withoutBody } = data;
		expect(replayMutations(21, base, [], [edit(now + 1, withoutBody)]).state.highlights)
			.toMatchObject([{ body_md: 'Saved' }]);
	});

	it('defaults the body of a cached highlight stored before comments existed', () => {
		const { body_md: _body, ...legacy } = mark;
		const base = { ...empty, highlights: [legacy as Highlight] };
		expect(replayMutations(21, base, [], []).state.highlights)
			.toMatchObject([{ id: mark.id, text: 'Marked', body_md: '' }]);
	});

	it('drops only the annotation when its delete replays', () => {
		const deletion: OutboxEntry = {
			account: 1, sequence: 1, status: 'pending',
			mutation: { entity: 'highlights', id: mark.id, op: 'delete', updated_at: now + 1, data: {} }
		};
		expect(replayMutations(21, { ...empty, highlights: [mark] }, [], [deletion]).state.highlights).toEqual([]);
	});
});
