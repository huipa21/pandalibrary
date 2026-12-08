import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '#lib/api/client.js';
import {
	buildMembersPath,
	getLibraryDetail,
	listLibraryMembers,
	removeLibraryMember,
	setLibraryMemberRole
} from './api.js';

afterEach(() => vi.restoreAllMocks());

describe('owner membership requests', () => {
	it('builds a paged member path and lists members', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ items: [], next_cursor: null });
		await listLibraryMembers(4, { cursor: 'next', limit: 25 });
		expect(request).toHaveBeenLastCalledWith('/libraries/4/members?limit=25&cursor=next', { signal: undefined });
		expect(buildMembersPath(4)).toBe('/libraries/4/members?limit=50');
	});

	it('assigns an editor or reader role through the owner endpoint', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ role: 'editor' });
		await setLibraryMemberRole(4, 9, 'editor');
		expect(request).toHaveBeenLastCalledWith('/libraries/4/members/9', {
			method: 'PUT',
			body: { role: 'editor' }
		});
	});

	it('removes a member through the owner endpoint', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ removed: true });
		await removeLibraryMember(4, 9);
		expect(request).toHaveBeenLastCalledWith('/libraries/4/members/9', { method: 'DELETE' });
	});

	it('reads a library with its viewer flags', async () => {
		const library = {
			id: 4, name: 'Fiction', slug: 'fiction', visible_book_count: 2,
			kind: 'public', personal: false, viewer_role: 'owner',
			can_manage_members: true, can_upload: true, can_purge: true,
			created_at: '2026-11-03T00:00:00Z', updated_at: '2026-11-03T00:00:00Z'
		};
		const request = vi.spyOn(api, 'request').mockResolvedValue({ library });
		await expect(getLibraryDetail(4)).resolves.toEqual(library);
		expect(request).toHaveBeenLastCalledWith('/libraries/4');
	});
});
