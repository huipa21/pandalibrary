import { loadHighlights } from '#lib/bookview/highlights/book-state.js';
import { markGroup } from '#lib/reader/annotations.js';
import type { Highlight } from '#lib/reader/types.js';

export type HighlightLoader = (bookId: number) => Promise<readonly Highlight[]>;

interface DeletableAnnotation {
	readonly id: string;
	readonly book_id: number;
	readonly kind: string;
}

/**
 * Expands selected annotations to the highlight rows their deletion must remove. A multi-page PDF
 * comment is several rows sharing one group, so selecting any part deletes the whole annotation.
 * A book whose rows cannot be read keeps its selected ids, so an offline delete still removes what
 * the reader picked instead of failing outright. Reviews are not highlight rows and are skipped.
 */
export async function annotationRowIds(
	items: readonly DeletableAnnotation[],
	load: HighlightLoader = (bookId) => loadHighlights(bookId)
): Promise<string[]> {
	const byBook = new Map<number, string[]>();
	for (const item of items) {
		if (item.kind === 'review') continue;
		byBook.set(item.book_id, [...(byBook.get(item.book_id) ?? []), item.id]);
	}
	const rows = new Set<string>();
	for (const [bookId, selected] of byBook) {
		let highlights: readonly Highlight[];
		try {
			highlights = await load(bookId);
		} catch (error) {
			console.error('Could not load annotations for deletion', error);
			for (const id of selected) rows.add(id);
			continue;
		}
		const live = new Map(highlights.filter((row) => !row.deleted_at).map((row) => [row.id, row]));
		// A selection that already disappeared contributes nothing: the row is gone, not stale.
		const groups = new Set(selected.flatMap((id) => {
			const row = live.get(id);
			return row ? [markGroup(row)] : [];
		}));
		for (const row of live.values()) {
			if (groups.has(markGroup(row))) rows.add(row.id);
		}
	}
	return [...rows];
}
