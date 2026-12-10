import { api, ApiError } from '#lib/api/client.js';

/**
 * Canonical Trash item detail types. Each trashed record reports exactly one of
 * them: a highlight that carries a comment is a `note`, and the same names select
 * the record family a mutation ref targets.
 */
export type TrashType =
	| 'book'
	| 'format'
	| 'library'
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
	'book', 'format', 'library', 'wordbook', 'word', 'phrase', 'sentence', 'passage',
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
	/** Comment image attachment hash; present on note items that carry one. */
	assetSha256?: string;
	/** Library a trashed book was deleted from; present on book items only. */
	libraryId?: number;
	/** True while that library is itself in Trash, so restoring the book needs a destination decision. */
	libraryTrashed?: boolean;
}
export type TrashAction = 'restore' | 'delete';

/**
 * Resolution for a selected book whose library is in Trash: `restore` also restores the
 * library, `keep` moves the book to the live library named by `id`.
 */
export interface TrashLibraryDecision {
	action: 'restore' | 'keep';
	id?: number;
}

export interface TrashActOptions {
	/** Sent by the restore request only; the purge endpoint ignores it. */
	library?: TrashLibraryDecision;
	signal?: AbortSignal;
}

/** Machine-readable `code` of the 409 that asks for a library decision before restoring. */
export const libraryChoiceRequiredCode = 'library_choice_required';

/**
 * Detects that 409. Its problem extensions carry `code` and an optional `items` list of the
 * refs that need the decision; callers re-prompt from their own selection instead of it.
 */
export function libraryChoiceRequired(error: unknown): boolean {
	if (!(error instanceof ApiError) || error.status !== 409) return false;
	return error.problem?.code === libraryChoiceRequiredCode;
}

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
	async act(
		action: TrashAction,
		items: readonly TrashReference[],
		{ library, signal }: TrashActOptions = {}
	): Promise<void> {
		const restore = action === 'restore';
		await api.request<void>(restore ? '/trash/restore' : '/trash', {
			method: restore ? 'POST' : 'DELETE',
			body: {
				items: items.map(({ id, type }) => ({ id, type })),
				...(restore && library
					? { library: library.id === undefined ? { action: library.action } : { action: library.action, id: library.id } }
					: {})
			},
			signal
		});
	}
};

export function trashKey(item: TrashReference): string {
	return JSON.stringify([item.type, item.id]);
}
