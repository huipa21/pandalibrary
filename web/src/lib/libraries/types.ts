import type { Library as CatalogLibrary } from '#lib/catalog/types.js';

/** Membership roles a regular user can hold in a public library. */
export const LIBRARY_ROLES = ['owner', 'editor', 'reader'] as const;
export type LibraryRole = (typeof LIBRARY_ROLES)[number];

/** Roles a library owner may assign; administrators additionally manage ownership. */
export const MEMBER_MANAGED_ROLES = ['editor', 'reader'] as const;
export type ManagedLibraryRole = (typeof MEMBER_MANAGED_ROLES)[number];

/**
 * A public library with the viewer-specific role and capability flags added by
 * the library DTO. Administrators are implicit owners, so their `viewer_role`
 * is also `owner`; use the session role when the UI must tell the two apart.
 */
export interface LibraryDetail extends CatalogLibrary {
	readonly kind: string;
	readonly personal: boolean;
	readonly viewer_role: LibraryRole | string;
	readonly can_manage_members: boolean;
	readonly can_upload: boolean;
	readonly can_purge: boolean;
}

/** One membership row returned by both the admin and owner access endpoints. */
export interface LibraryMember {
	readonly user_id: number;
	readonly role: LibraryRole;
	readonly granted_at: string;
}

/** A public library owned by an account, shown in the pre-deletion warning. */
export interface OwnedLibrary {
	readonly id: number;
	readonly name: string;
}

/** Pre-deletion account warning; never carries private book titles or counts. */
export interface UserDeletionWarning {
	readonly owned_libraries: OwnedLibrary[];
	readonly has_private_books: boolean;
}
