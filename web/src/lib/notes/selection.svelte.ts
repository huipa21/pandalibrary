import type { AnnotationEntry } from './types.js';

/** Stable identity of one row: the same key the list uses for its `{#each}` block. */
export function annotationKey(item: Pick<AnnotationEntry, 'kind' | 'id'>): string {
	return `${item.kind}:${item.id}`;
}

/** Reviews are not highlight rows, so they stay out of the bulk selection and its count. */
export function isSelectable(item: Pick<AnnotationEntry, 'kind'>): boolean {
	return item.kind !== 'review';
}

/** Selection over the annotation rows currently shown by the dashboard list. */
export class NotesSelection {
	items = $state<readonly AnnotationEntry[]>([]);
	selected = $state<string[]>([]);

	get selectableItems(): AnnotationEntry[] {
		return this.items.filter(isSelectable);
	}

	get selectedItems(): AnnotationEntry[] {
		const keys = new Set(this.selected);
		return this.selectableItems.filter((item) => keys.has(annotationKey(item)));
	}

	get allSelected(): boolean {
		const selectable = this.selectableItems;
		return selectable.length > 0 && this.selectedItems.length === selectable.length;
	}

	has(item: AnnotationEntry): boolean {
		return this.selected.includes(annotationKey(item));
	}

	toggle(item: AnnotationEntry): void {
		if (!isSelectable(item)) return;
		const key = annotationKey(item);
		this.selected = this.has(item) ? this.selected.filter((value) => value !== key) : [...this.selected, key];
	}

	toggleAll(): void {
		this.selected = this.allSelected ? [] : this.selectableItems.map(annotationKey);
	}

	clear(): void {
		this.selected = [];
	}

	/** Replaces the visible list and drops rows the reader can no longer see or select. */
	setItems(items: readonly AnnotationEntry[]): void {
		this.items = items;
		const keys = new Set(items.filter(isSelectable).map(annotationKey));
		if (this.selected.some((key) => !keys.has(key))) {
			this.selected = this.selected.filter((key) => keys.has(key));
		}
	}
}
