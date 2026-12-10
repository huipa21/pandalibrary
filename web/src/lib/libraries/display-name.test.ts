import { describe, expect, it } from 'vitest';
import * as m from '#lib/paraglide/messages.js';
import { libraryDisplayName } from './display-name.js';

describe('libraryDisplayName', () => {
	it('replaces the internal personal-library name with the localized label', () => {
		expect(libraryDisplayName({ personal: true }))
			.toBe(m['catalog.private_shelf.title']());
	});

	it('labels public libraries with the localized Public Library name', () => {
		expect(libraryDisplayName({ personal: false })).toBe(m['catalog.public_library.title']());
		expect(libraryDisplayName({})).toBe(m['catalog.public_library.title']());
	});
});
