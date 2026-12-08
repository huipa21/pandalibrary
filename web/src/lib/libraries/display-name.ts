import * as m from '#lib/paraglide/messages.js';
import type { Library } from '#lib/catalog/types.js';

/**
 * The backend stores an internal name for personal libraries. Every user-facing
 * surface shows the localized label instead; public library names stay as-is.
 */
export function libraryDisplayName(library: Pick<Library, 'name' | 'personal'>): string {
	return library.personal === true ? m['catalog.private_shelf.title']() : library.name;
}
