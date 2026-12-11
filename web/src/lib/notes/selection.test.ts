import { describe, expect, it } from 'vitest';
import type { AnnotationEntry } from './types.js';
import { NotesSelection, annotationKey } from './selection.svelte.js';

function entry(id: string, kind = 'highlight'): AnnotationEntry {
	return {
		id,
		book_id: 1,
		book_title: 'A Book',
		cover_url: null,
		kind,
		content: `content ${id}`,
		created_at: '2026-01-01T00:00:00Z'
	};
}

describe('NotesSelection', () => {
	it('keys rows by kind and id', () => {
		expect(annotationKey(entry('1', 'highlight'))).toBe('highlight:1');
		expect(annotationKey(entry('1', 'comment'))).toBe('comment:1');
	});

	it('selects all visible annotations but never reviews', () => {
		const selection = new NotesSelection();
		selection.setItems([entry('1'), entry('2'), entry('3', 'review')]);
		expect(selection.selectableItems.map((item) => item.id)).toEqual(['1', '2']);
		expect(selection.allSelected).toBe(false);

		selection.toggleAll();
		expect(selection.selectedItems.map((item) => item.id)).toEqual(['1', '2']);
		expect(selection.allSelected).toBe(true);

		selection.toggle(entry('3', 'review'));
		expect(selection.selectedItems).toHaveLength(2);
	});

	it('toggles one row and clears when everything is selected', () => {
		const selection = new NotesSelection();
		selection.setItems([entry('1'), entry('2')]);
		selection.toggle(entry('1'));
		expect(selection.selectedItems.map((item) => item.id)).toEqual(['1']);

		selection.toggleAll();
		expect(selection.allSelected).toBe(true);

		selection.toggleAll();
		expect(selection.selectedItems).toHaveLength(0);
	});

	it('prunes rows that leave the visible list', () => {
		const selection = new NotesSelection();
		const first = entry('1');
		const second = entry('2');
		selection.setItems([first, second]);
		selection.toggle(first);
		selection.toggle(second);

		selection.setItems([first]);
		expect(selection.selected).toEqual([annotationKey(first)]);
	});
});
