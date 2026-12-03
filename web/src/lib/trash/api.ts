import { api } from '#lib/api/client.js';

/**
 * Canonical Trash item detail types. Each trashed record reports exactly one of
 * them: a highlight that carries a comment is a `note`, a PDF page annotation is
 * a `note`, and the same names select the record family a mutation ref targets.
 */
export type TrashType =
	| 'book'
	| 'format'
	| 'wordbook'
	| 'word'
	| 'phrase'
	| 'sentence'
	| 'passage'
	| 'highlight'
	| 'underline'
	| 'strikeout'
	| 'note'
	| 'review';

/** Canonical detail order used for the repeated `filter` query and for labels. */
export const trashTypes: readonly TrashType[] = [
	'book', 'format', 'wordbook', 'word', 'phrase', 'sentence', 'passage',
	'highlight', 'underline', 'strikeout', 'note', 'review'
];

export interface TrashReference { id: string; type: TrashType }

/** Owning book or wordbook a trashed record was deleted from, rendered as a cover thumbnail. */
export interface TrashCover {
	kind: 'book' | 'wordbook';
	id: number;
	title: string;
	/** Book cover endpoint for a live book, or `GET /api/v1/wordbooks/{id}/cover`; never a data URL. */
	url?: string;
	/** Wordbook cover color name; the book row may rely on the generated cloth cover instead. */
	color?: string;
}

export interface TrashItem extends TrashReference {
	title: string;
	subtitle?: string;
	restoreTo?: string;
	deletedAt: string;
	/** Owning book or wordbook; items with no recoverable owner have none. */
	cover?: TrashCover;
	/** Markdown comment body of a note; absent for highlights and other items. */
	body?: string;
}
export type TrashAction = 'restore' | 'delete';

/** Drops duplicates and restores canonical order so the query string stays stable. */
export function normalizeTrashFilters(filters: readonly TrashType[]): TrashType[] {
	return trashTypes.filter((type) => filters.includes(type));
}

export const trashApi = {
	async list(search = '', filters: readonly TrashType[] = [], signal?: AbortSignal): Promise<TrashItem[]> {
		const params = new URLSearchParams();
		for (const type of normalizeTrashFilters(filters)) params.append('filter', type);
		if (search.trim()) params.set('search', search.trim());
		const query = params.toString();
		const response = await api.request<{ items: TrashItem[] }>(`/trash${query ? `?${query}` : ''}`, {
			signal, cache: 'no-store'
		});
		return response.items;
	},
	async act(action: TrashAction, items: readonly TrashReference[], signal?: AbortSignal): Promise<void> {
		await api.request<void>(action === 'restore' ? '/trash/restore' : '/trash', {
			method: action === 'restore' ? 'POST' : 'DELETE',
			body: { items: items.map(({ id, type }) => ({ id, type })) },
			signal
		});
	}
};

export function trashKey(item: TrashReference): string {
	return JSON.stringify([item.type, item.id]);
}
