import { api } from '#lib/api/client.js';
import { buildPagePath, type PageOptions } from '#lib/catalog/api.js';
import type { Page } from '#lib/catalog/types.js';
import type { LibraryDetail, LibraryMember, LibraryRole } from './types.js';

type RequestOptions = PageOptions & { signal?: AbortSignal };

export function buildMembersPath(libraryID: number, options: PageOptions = {}): string {
	return buildPagePath(`/libraries/${libraryID}/members`, options);
}

/** Lists a public library's membership grants for its owner. */
export async function listLibraryMembers(libraryID: number, options: RequestOptions = {}): Promise<Page<LibraryMember>> {
	return api.request(buildMembersPath(libraryID, options), { signal: options.signal });
}

/** Assigns an editor or reader role; owners cannot transfer ownership. */
export async function setLibraryMemberRole(libraryID: number, userID: number, role: LibraryRole): Promise<void> {
	await api.request<{ role: string }>(`/libraries/${libraryID}/members/${userID}`, {
		method: 'PUT',
		body: { role }
	});
}

export async function removeLibraryMember(libraryID: number, userID: number): Promise<void> {
	await api.request<{ removed: boolean }>(`/libraries/${libraryID}/members/${userID}`, { method: 'DELETE' });
}

/** Reads a library with its viewer role and capability flags. */
export async function getLibraryDetail(id: number): Promise<LibraryDetail> {
	return (await api.request<{ library: LibraryDetail }>(`/libraries/${id}`)).library;
}
