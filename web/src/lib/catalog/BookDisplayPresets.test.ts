import { afterEach, describe, expect, it } from 'vitest';
import { render } from 'svelte/server';
import BookDisplayPresets from './BookDisplayPresets.svelte';
import { resetBookDisplay, updateBookDisplay } from './book-display.svelte.js';

afterEach(() => {
	resetBookDisplay();
});

describe('BookDisplayPresets', () => {
	it('renders one cover-size button without the old visible label or preset group', () => {
		const { body } = render(BookDisplayPresets);

		expect(body.match(/<button\b/g)).toHaveLength(1);
		expect(body).toContain('aria-label="Cover Size"');
		expect(body).toContain('data-book-display-presets');
		expect(body).toContain('data-cover-preset="auto"');
		expect(body).toContain('Cover Size · ');
		expect(body).not.toContain('role="group"');
	});

	it('marks a saved preset and keeps its translated label', () => {
		updateBookDisplay({ size: 160, spacing: 12 });
		const { body } = render(BookDisplayPresets);

		expect(body).toContain('data-cover-preset="medium"');
		expect(body).toContain('Cover Size · Medium');
	});

	it('marks a manual appearance value as custom with its actual pixels', () => {
		updateBookDisplay({ size: 180, spacing: 18 });
		const { body } = render(BookDisplayPresets);

		expect(body).toContain('data-cover-preset="custom"');
		expect(body).toContain('180 × 18px');
	});
});
