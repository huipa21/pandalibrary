import * as m from '#lib/paraglide/messages.js';
import type { Library } from '#lib/catalog/types.js';

/**
 * The backend stores an internal name for personal libraries and a default name
 * for the public library. Every user-facing surface shows the localized label
 * instead, so the two system libraries always read as Public/Private Library.
 */
export function libraryDisplayName(library: Pick<Library, 'personal'>): string {
	return library.personal === true ? m['catalog.private_shelf.title']() : m['catalog.public_library.title']();
}
