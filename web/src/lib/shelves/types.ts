/** Collections are always personal; shared collections are not supported. */
export type ShelfKind = 'private';

export interface SystemShelf {
	readonly key: 'favorites' | 'unshelved';
	readonly name: string;
	readonly visible_book_count: number;
	readonly shelf_id: number | null;
	readonly description?: string | null;
}

/** SH1/UX2 shelf metadata. `visible_book_count` already applies the viewer's grants and hide list. */
export interface Shelf {
	readonly id: number;
	readonly icon?: string | null;
	readonly kind: ShelfKind;
	readonly owner_id: number | null;
	readonly name: string;
	readonly description: string | null;
	readonly created_by: number | null;
	readonly visible_book_count: number;
	/** Up to nine visible covers in manual order, used to compose the collection mosaic. */
	readonly preview_cover_urls?: readonly string[];
	readonly created_at: string;
	readonly updated_at: string;
	readonly system_key?: string | null;
}

export interface ShelfInput {
	readonly icon?: string;
	readonly name: string;
	readonly description: string | null;
}

/** Omitted fields are unchanged; null clears the description and an empty string clears the icon. */
export interface ShelfPatch {
	readonly icon?: string;
	readonly name?: string;
	readonly description?: string | null;
}

export interface SessionViewer {
	readonly id: number;
	readonly username: string;
	readonly display_name: string;
	readonly role: string;
}
