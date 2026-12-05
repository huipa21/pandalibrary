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
	.filter((entry) => entry.endsWith('.svelte') && !entry.startsWith('lib/paraglide/'))
	.sort()
	.map((path) => ({ path, text: readFileSync(join(sourceRoot, path), 'utf8') }));

/** Class combinations that hand-roll a message box instead of calling `messageBox(kind)`. */
const handRolledSurfaces = [
	'border-red-200 bg-red-50',
	'bg-green-50 p-3',
	'bg-emerald-50 p-3',
	'border-amber-300 bg-amber-50 p-3',
	'bg-sky-50 p-3'
];

interface SurfaceException {
	/** Path relative to `web/src`, always with forward slashes. */
	file: string;
	/** Exact class substring that must stay present, so a stale entry fails instead of hiding a regression. */
	pattern: string;
	reason: string;
}

/**
 * Blocks that legitimately reuse message colours for something that is not a message.
 * Every entry states why, because the shared vocabulary is the default the UI conventions require.
 */
const surfaceExceptions: SurfaceException[] = [
	{
		file: 'routes/+layout.svelte',
		pattern: 'border-amber-300 bg-amber-50 p-3',
		reason: 'offline/sync state strip in the shell header, not an anchored inline message'
	},
	{
		file: 'lib/shelves/ShelfForm.svelte',
		pattern: 'border-amber-300 bg-amber-50 p-3',
		reason: 'disabled <fieldset> grouping the shelf fields, not a message'
	},
	{
		file: 'lib/bookview/files/FilePanel.svelte',
		pattern: 'bg-emerald-50 p-3',
		reason: 'reading-progress chip showing how far into the book the reader is'
	}
];

function lineAt(text: string, index: number): number {
	return text.slice(0, index).split('\n').length;
}

/** Every start index of `literal` in `text`; class strings are compared literally, never as a pattern. */
function occurrences(text: string, literal: string): number[] {
	const indexes: number[] = [];
	for (let index = text.indexOf(literal); index !== -1; index = text.indexOf(literal, index + 1)) {
		indexes.push(index);
	}
	return indexes;
}

describe('message surfaces', () => {
	it('renders no hand-rolled message box outside the shared vocabulary', () => {
		const offenders: string[] = [];
		for (const file of sourceFiles) {
			for (const pattern of handRolledSurfaces) {
				const allowed = surfaceExceptions.some(
					(entry) => entry.file === file.path && entry.pattern === pattern
				);
				if (allowed) continue;
				for (const index of occurrences(file.text, pattern)) {
					offenders.push(`${file.path}:${lineAt(file.text, index)}: ${pattern}`);
				}
			}
		}

		expect(offenders, 'use AppMessage/ToastRegion via messageBox(kind) instead of hand-rolled classes').toEqual(
			[]
		);
	});

	it('keeps every surface exception matched by the exact pattern it excuses', () => {
		const stale = surfaceExceptions
			.filter((entry) => {
				const file = sourceFiles.find((candidate) => candidate.path === entry.file);
				return file === undefined || !file.text.includes(entry.pattern);
			})
			.map((entry) => entry.file);

		expect(stale, 'allowlist entry no longer matches its pattern; drop or update it').toEqual([]);
	});
});
