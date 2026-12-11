import { describe, expect, it } from 'vitest';
import type { Highlight } from '../../types.js';
import { markSelection } from './mark-selection.js';

const rect = { x: 0.11, y: 0.08, width: 0.42, height: 0.04 };

function highlight(patch: Partial<Highlight> = {}): Highlight {
	return {
		id: '0190f5c2-7a00-7000-8000-000000000001', book_id: 21, book_file_id: 31, position: 0.25,
		locator: { type: 'pdf', page: 3, rects: [rect] }, text: 'From practice', body_md: '', asset_sha256: null,
		color: 'yellow', style: 'highlight', chapter: 'Chapter Two', created_at: '2024-01-01T00:00:00Z',
		updated_at: '2024-01-01T00:00:00Z', deleted_at: null, rev: 1, ...patch
	};
}

describe('markSelection', () => {
	it('rebuilds the selection an existing mark stands for', () => {
		expect(markSelection(highlight())).toEqual({
			text: 'From practice',
			fraction: 0.25,
			locator: { type: 'pdf', page: 3, rects: [rect] },
			chapter: 'Chapter Two'
		});
	});

	it('keeps the page group so a comment part stays attributable', () => {
		const chosen = markSelection(highlight({ locator: { type: 'pdf', page: 4, rects: [rect], group: 'g-1' } }));
		expect(chosen?.locator).toMatchObject({ group: 'g-1', page: 4 });
	});

	it('detaches the locator so downstream edits cannot rewrite the stored row', () => {
		const row = highlight();
		const chosen = markSelection(row)!;
		(chosen.locator as { page: number }).page = 9;
		expect(row.locator).toMatchObject({ page: 3 });
	});

	it('omits an empty chapter', () => {
		expect(markSelection(highlight({ chapter: null }))).not.toHaveProperty('chapter');
	});

	it('refuses rows without text, without a PDF locator, or without a row', () => {
		expect(markSelection(highlight({ text: '   ' }))).toBeNull();
		expect(markSelection(highlight({ locator: { type: 'cfi', value: 'epubcfi(/6/2)' } }))).toBeNull();
		expect(markSelection(null)).toBeNull();
		expect(markSelection(undefined)).toBeNull();
	});
});
