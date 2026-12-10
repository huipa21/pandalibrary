import { describe, expect, it } from 'vitest';
import { annotationHref, annotationKind, annotationKindFilter, annotationTagClass } from './entry.js';
import type { AnnotationEntry } from './types.js';

const item: AnnotationEntry = {
	id: 'entry', kind: 'highlight', book_id: 21, book_file_id: 31,
	book_title: 'Book', cover_url: null, content: 'Text', created_at: ''
};

describe('annotation entries', () => {
	it('links reviews to book details and marks to their passage', () => {
		expect(annotationHref({ ...item, kind: 'review' })).toBe('/books/21#book-reviews-heading');
		for (const kind of ['note', 'comment', 'highlight', 'underline', 'strikeout']) {
			expect(annotationHref({ ...item, kind, highlight_id: 'passage' })).toBe('/read/21/31?highlight=passage');
		}
		expect(annotationHref({ ...item, kind: 'note' })).toBe('/read/21/31?highlight=entry');
		expect(annotationHref({ ...item, book_file_id: undefined })).toBe('/books/21');
	});

	it('labels passage notes as comments and uses distinct category colors', () => {
		expect(annotationKind({ ...item, kind: 'note', highlight_id: 'passage' })).toBe('comment');
		expect(annotationKindFilter('book_note')).toBe('');
		const kinds = ['review', 'comment', 'highlight', 'underline', 'strikeout'];
		expect(new Set(kinds.map(annotationTagClass)).size).toBe(kinds.length);
	});
});
