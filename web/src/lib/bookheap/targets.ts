import * as m from '#lib/paraglide/messages.js';
import { listAllLibraries } from '#lib/catalog/api.js';
import type { Library } from '#lib/catalog/types.js';
import { getSessionViewer, listAllShelves } from '#lib/shelves/api.js';
import type { SessionViewer, Shelf } from '#lib/shelves/types.js';

/** Public libraries the viewer may upload to; the personal shelf is not an assignment target. */
export function assignableLibraries(libraries: readonly Library[]): Library[] {
	return libraries
		.filter((library) => library.can_upload === true && library.personal !== true)
		.toSorted((a, b) => a.name.localeCompare(b.name));
}

/**
 * Assignment accepts manual additions to rule-based collections too. Collections
 * are personal, so only the viewer's own collections are targets; Favorites sorts first.
 */
export function writableCollections(shelves: readonly Shelf[], viewer: Pick<SessionViewer, 'id'>): Shelf[] {
	const byId = new Map<number, Shelf>();
	for (const shelf of shelves) {
		if (shelf.system_key && shelf.system_key !== 'favorites') continue;
		if (shelf.owner_id !== viewer.id) continue;
		byId.set(shelf.id, shelf);
	}
	return [...byId.values()].sort((a, b) => {
		const favorite = Number(b.system_key === 'favorites') - Number(a.system_key === 'favorites');
		return favorite || a.name.localeCompare(b.name);
	});
}

export function shelfLabel(shelf: Shelf): string {
	return shelf.system_key === 'favorites' ? m['ux3.shelves.favorites']() : shelf.name;
}

export interface AssignTargets {
	readonly libraries: Library[];
	readonly shelves: Shelf[];
}

/** Loads every live public upload library and writable collection for the Assign dialog. */
export async function loadAssignTargets(signal?: AbortSignal): Promise<AssignTargets> {
	const [libraries, shelves, viewer] = await Promise.all([
		listAllLibraries(signal),
		listAllShelves(signal),
		getSessionViewer()
	]);
	return {
		libraries: assignableLibraries(libraries),
		shelves: writableCollections(shelves, viewer)
	};
}
