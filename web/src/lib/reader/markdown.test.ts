import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderMarkdown, renderNoteMarkdown } from './markdown.js';

// vitest runs in a node env with no DOM library, so DOMPurify reports isSupported = false and exposes
// no sanitize at all. Sanitizing is covered end to end in Playwright (bookview-real.e2e.ts,
// stats-notes.e2e.ts render notes through the real DOMPurify path), so here the spy passes markup
// through and the assertions sit on the marked output plus the shared sanitize config.
// Do not "fix" this by adding jsdom/happy-dom: the repo keeps unit tests DOM-free on purpose.
const sanitize = vi.hoisted(() => vi.fn((markup: string, _config?: unknown) => markup));

vi.mock('dompurify', () => ({ default: { isSupported: true, sanitize } }));

type SanitizeConfig = {
	USE_PROFILES: { html: boolean };
	FORBID_TAGS: string[];
	FORBID_ATTR: string[];
};

function lastConfig(): SanitizeConfig {
	const config = sanitize.mock.calls.at(-1)?.[1];
	if (!config) throw new Error('sanitize was called without a config');
	return config as SanitizeConfig;
}

beforeEach(() => sanitize.mockClear());

describe('renderNoteMarkdown', () => {
	it('renders strong and emphasis emitted by the note editor', () => {
		expect(renderNoteMarkdown('**bold**')).toContain('<strong>bold</strong>');
		expect(renderNoteMarkdown('*ital*')).toContain('<em>ital</em>');
	});

	it('renders strikethrough from markdown and from inline HTML', () => {
		expect(renderNoteMarkdown('~~gone~~')).toMatch(/<(?:del|s)>gone<\/(?:del|s)>/);
		expect(renderNoteMarkdown('<u>under</u> <s>struck</s>')).toContain('<u>under</u> <s>struck</s>');
	});

	it('keeps list items from consecutive dash lines', () => {
		const html = renderNoteMarkdown('- a\n- b');
		expect(html.match(/<li>/g)).toHaveLength(2);
	});

	it('turns a single newline into a break, unlike the shared renderer', () => {
		expect(renderNoteMarkdown('a\nb')).toContain('<br>');
		expect(renderMarkdown('a\nb')).not.toContain('<br>');
	});

	it('returns an empty string for empty input', () => {
		expect(renderNoteMarkdown('')).toBe('');
	});

	it('disables links and keeps the shared allowlist for notes', () => {
		renderNoteMarkdown('[link](https://example.com)');
		const config = lastConfig();
		expect(config.FORBID_TAGS).toContain('a');
		expect(config.FORBID_TAGS).toEqual([
			'style', 'img', 'iframe', 'object', 'embed', 'form', 'input', 'video', 'audio', 'a'
		]);
		expect(config.FORBID_ATTR).toEqual(['style', 'target']);
		expect(config.USE_PROFILES).toEqual({ html: true });
	});

	it('leaves links enabled for the shared renderer and hands markup to sanitize', () => {
		const html = renderMarkdown('[link](https://example.com)');
		expect(lastConfig().FORBID_TAGS).not.toContain('a');
		expect(html).toContain('href="https://example.com"');
		expect(sanitize).toHaveBeenCalledWith(html, expect.anything());
	});
});

describe('renderMarkdown', () => {
	it('still forbids links on request', () => {
		renderMarkdown('plain', false);
		expect(lastConfig().FORBID_TAGS).toContain('a');
	});
});
