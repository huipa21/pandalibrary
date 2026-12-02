import type { Book } from '#lib/catalog/types.js';
import type { AnnotationEntry } from '#lib/notes/types.js';
import type { BookState } from '#lib/reader/types.js';
import { foldText, type AnnotationType, type MarkSort } from './highlights-model.js';

export type BookAnnotation = AnnotationEntry & { position: number };

/**
 * This book's page annotations (inserted text, ink drawing, image).
 * A highlight and its comments stay in the chapter list, and a comment cannot outlive its
 * highlight, so nothing else belongs in this list.
 */
export function otherBookAnnotations(book: Book, state: BookState): BookAnnotation[] {
	const base = { book_id: book.id, book_title: book.title, cover_url: book.cover_url };
	const entries: BookAnnotation[] = [];
	for (const row of state.page_annotations ?? []) {
		if (row.book_id !== book.id || row.deleted_at) continue;
		entries.push({
			...base, id: row.id, kind: row.kind, book_file_id: row.book_file_id ?? undefined,
			locator: row.locator, position: row.position, created_at: row.created_at,
			content: row.kind === 'text' ? row.data.text : '',
			...(row.kind === 'ink' ? { data: row.data } : {})
		});
	}
	return entries;
}

/**
 * Filter types of a book annotation: only the page annotations are filterable here, as inserts.
 * Any other entry kind — including a `comment` or `review` row — contributes no type, so it is
 * dropped whenever a Types checkbox is ticked.
 */
export function entryFilterTypes(entry: BookAnnotation): readonly AnnotationType[] {
	switch (entry.kind) {
		case 'text':
		case 'ink':
		case 'image': return ['inserts'];
		default: return [];
	}
}

export function filterBookAnnotations(
	entries: readonly BookAnnotation[],
	options: { query: string; types?: ReadonlySet<AnnotationType>; sort: MarkSort }
): BookAnnotation[] {
	const query = foldText(options.query);
	return entries.filter((entry) =>
		(!options.types?.size || entryFilterTypes(entry).some((type) => options.types!.has(type))) &&
		foldText(entry.content).includes(query)
	).sort((a, b) => options.sort === 'reading'
		? a.position - b.position || a.created_at.localeCompare(b.created_at) || a.id.localeCompare(b.id)
		: (options.sort === 'newest' ? -1 : 1) * (a.created_at.localeCompare(b.created_at) || a.id.localeCompare(b.id)));
}
