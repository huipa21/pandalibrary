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
