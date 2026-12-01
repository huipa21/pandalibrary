import DOMPurify from 'dompurify';
import type { Config } from 'dompurify';
import { marked } from 'marked';

// One allowlist for every markdown surface so a rendering path cannot drift from the others.
function sanitizeConfig(links: boolean): Config {
	return {
		USE_PROFILES: { html: true },
		FORBID_TAGS: ['style', 'img', 'iframe', 'object', 'embed', 'form', 'input', 'video', 'audio', ...(links ? [] : ['a'])],
		FORBID_ATTR: ['style', 'target']
	};
}

export function renderMarkdown(markdown: string, links = true): string {
	return DOMPurify.sanitize(marked.parse(markdown, { async: false }), sanitizeConfig(links));
}

// Notes render over the book, so links stay disabled and single newlines must not collapse.
export function renderNoteMarkdown(markdown: string): string {
	return DOMPurify.sanitize(marked.parse(markdown, { async: false, breaks: true }), sanitizeConfig(false));
}
