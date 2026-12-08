import { describe, expect, it } from 'vitest';
import * as m from '#lib/paraglide/messages.js';
import { libraryDisplayName } from './display-name.js';

describe('libraryDisplayName', () => {
	it('replaces the internal personal-library name with the localized label', () => {
		expect(libraryDisplayName({ name: 'Private Shelf 7', personal: true }))
			.toBe(m['catalog.private_shelf.title']());
	});

	it('keeps public library names untouched', () => {
		expect(libraryDisplayName({ name: 'Main', personal: false })).toBe('Main');
		expect(libraryDisplayName({ name: 'Main' })).toBe('Main');
	});
});
