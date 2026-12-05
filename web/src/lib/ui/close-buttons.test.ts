import { readdirSync, readFileSync } from 'node:fs';
import { join, sep } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';

/** `web/src`, resolved from this file instead of the process working directory. */
const sourceRoot = fileURLToPath(new URL('../..', import.meta.url));

interface SourceFile {
	/** Path relative to `web/src`, always with forward slashes. */
	path: string;
	text: string;
}

const sourceFiles: SourceFile[] = readdirSync(sourceRoot, { recursive: true })
	.map((entry) => String(entry).split(sep).join('/'))
	.filter((entry) => entry.endsWith('.svelte'))
	.sort()
	.map((path) => ({ path, text: readFileSync(join(sourceRoot, path), 'utf8') }));

function lineAt(text: string, index: number): number {
	return text.slice(0, index).split('\n').length;
}

/**
 * Native dialogs that intentionally use their own close affordance instead of `DialogCloseButton`.
 * Each entry states why, because the shared button is the default the UI conventions require.
 */
const closeButtonAllowlist = new Map<string, string>([
	['lib/bookheap/UploadDialog.svelte', 'reference implementation: guarded X with its own stop-and-close confirm flow'],
	['lib/reader/pdf/sidebar/annotations/AnnotationDialog.svelte', 'reader-themed surface styled by the scoped annotations.css icon button']
]);

/**
 * Glyph ban patterns: the raw characters, plus the `&times;` entity when it is the whole element content.
 * Heuristic scan — a glyph embedded in longer text (e.g. `Clear × selection`) is not matched.
 */
const glyphPatterns = [/>\s*[×✕✖✗]\s*</g, />\s*&times;\s*</gi];

describe('close affordances', () => {
	it('never renders a bare × glyph as a close or remove button', () => {
		const offenders: string[] = [];
		for (const file of sourceFiles) {
			for (const pattern of glyphPatterns) {
				for (const match of file.text.matchAll(pattern)) {
					offenders.push(`${file.path}:${lineAt(file.text, match.index ?? 0)}`);
				}
			}
		}

		expect(offenders, 'use <Icon name="x" /> or DialogCloseButton instead of a × glyph').toEqual([]);
	});

	it('gives every native dialog the shared close button or an allowlisted reason', () => {
		const dialogFiles = sourceFiles.filter((file) => /<dialog[\s>]/.test(file.text));
		expect(dialogFiles.length).toBeGreaterThan(0);

		const offenders = dialogFiles
			.filter((file) => !/<DialogCloseButton[\s/>]/.test(file.text) && !closeButtonAllowlist.has(file.path))
			.map((file) => `${file.path}:${lineAt(file.text, file.text.search(/<dialog[\s>]/))}`);
		expect(offenders, 'a native dialog without DialogCloseButton needs an allowlist entry with a reason').toEqual([]);

		const staleAllowlist = [...closeButtonAllowlist.keys()].filter((path) => !dialogFiles.some((file) => file.path === path));
		expect(staleAllowlist, 'allowlist entry no longer renders a native dialog').toEqual([]);
	});

	// Forward-looking guard for future `HeapDialog` consumers: no consumer passes `headerActions` today,
	// so this asserts nothing about current code — it blocks a second text close button from creeping in.
	it('keeps HeapDialog headerActions snippets free of a second text close button', () => {
		const offenders: string[] = [];
		for (const file of sourceFiles) {
			if (!file.text.includes('<HeapDialog') || !file.text.includes('headerActions')) continue;
			for (const match of file.text.matchAll(/\{#snippet\s+headerActions\(\)\}([\s\S]*?)\{\/snippet\}/g)) {
				const snippet = match[1];
				const violation = /\bm\[['"][^'"]*close[^'"]*['"]\]/i.exec(snippet) ?? />\s*Close\s*</.exec(snippet);
				if (violation) offenders.push(`${file.path}:${lineAt(file.text, (match.index ?? 0) + violation.index)}`);
			}
		}

		expect(offenders, 'headerActions must not duplicate the header close button').toEqual([]);
	});
});
