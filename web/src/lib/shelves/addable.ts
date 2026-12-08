import { getSessionViewer, listAllShelves } from './api.js';
import { offersShelfManagement } from './form.js';
import type { SessionViewer, Shelf } from './types.js';

/** Collections accepting manual membership; the server still authorizes each add. */
export function addableShelves(shelves: readonly Shelf[], viewer: SessionViewer | null): Shelf[] {
	return shelves.filter((shelf) =>
		offersShelfManagement(shelf, viewer) && shelf.system_key !== 'unshelved'
	);
}

export async function loadAddableShelves(signal?: AbortSignal): Promise<Shelf[]> {
	const [all, viewer] = await Promise.all([listAllShelves(signal), getSessionViewer()]);
	return addableShelves(all, viewer);
}

/** Addable collections other than the one being viewed. */
export function collectionTargets(shelves: readonly Shelf[], excludeShelfID: number): Shelf[] {
	return shelves.filter((shelf) => shelf.id !== excludeShelfID);
}

export async function loadCollectionTargets(excludeShelfID: number, signal?: AbortSignal): Promise<Shelf[]> {
	return collectionTargets(await loadAddableShelves(signal), excludeShelfID);
}
