import { describe, expect, it } from 'vitest';
import { filterBookAnnotations, type BookAnnotation } from './book-annotations.js';
import type { AnnotationType } from './highlights-model.js';

const created_at = '2026-11-01T10:00:00Z';
const common = { book_id: 7, book_title: 'Book', cover_url: null, book_file_id: 70 };
const entry = (id: string, kind: string, content: string, position: number): BookAnnotation => ({
	...common, id, kind, content, position, created_at
});
const entries: BookAnnotation[] = [
	entry('text', 'highlight', 'Inserted text', 0.5),
	entry('ink', 'underline', 'Drawing', 0.4),
	entry('image', 'comment', 'Image', 0.3)
];
const filter = { query: '', types: new Set<AnnotationType>(), sort: 'reading' as const };

describe('book annotations', () => {
	it('applies type and text filters consistently', () => {
		expect(filterBookAnnotations(entries, { ...filter, types: new Set(['comment']) }).map((row) => row.id)).toEqual(['image']);
		// Position ties fall back to created_at then id, so the reading sort yields image, ink, text.
		expect(filterBookAnnotations(entries, { ...filter, types: new Set(['highlight', 'underline']) }).map((row) => row.id))
			.toEqual(['ink', 'text']);
		expect(filterBookAnnotations(entries, filter)).toHaveLength(3);
		expect(filterBookAnnotations(entries, { ...filter, query: 'inserted' }).map((row) => row.id)).toEqual(['text']);
		expect(filterBookAnnotations(entries, { ...filter, query: 'missing' })).toEqual([]);
		expect(filterBookAnnotations(entries, filter).at(-1)?.position).toBe(0.5);
		const newer = { ...entries[0], id: 'newer', created_at: '2026-11-02T10:00:00Z' };
		expect(filterBookAnnotations([...entries, newer], { ...filter, sort: 'newest' })[0].id).toBe('newer');
	});

	it('drops entry kinds that are not marks when a type filter is active', () => {
		const review = entry('review', 'review', 'Review', 0.1);
		expect(filterBookAnnotations([...entries, review], { ...filter, types: new Set(['highlight']) }).map((row) => row.id))
			.toEqual(['text']);
		expect(filterBookAnnotations([review], filter)).toHaveLength(1);
	});
});
