import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

function source(path: string): string {
	return readFileSync(new URL(path, import.meta.url), 'utf8');
}

const engine = source('./engine.ts');
const ocr = source('./ocr/Ocr.harness.ts');
const sections = source('../../bookview/highlights/pdf-sections.ts');

describe('PDF.js build selection', () => {
	it('uses the legacy build for every runtime entry point', () => {
		expect(engine).toContain("await import('pdfjs-dist/legacy/build/pdf.mjs')");
		expect(engine).toContain("import('pdfjs-dist/legacy/web/pdf_viewer.mjs')");
		expect(engine).toContain("import('pdfjs-dist/legacy/build/pdf.worker.min.mjs?url')");
		expect(engine).toContain("import 'pdfjs-dist/legacy/web/pdf_viewer.css'");

		expect(ocr).toContain("from 'pdfjs-dist/legacy/build/pdf.mjs'");
		expect(ocr).toContain("from 'pdfjs-dist/legacy/build/pdf.worker.min.mjs?url'");

		expect(sections).toContain("await import('pdfjs-dist/legacy/build/pdf.mjs')");
		expect(sections).toContain("await import('pdfjs-dist/legacy/build/pdf.worker.min.mjs?url')");
	});

	it('does not load the modern PDF.js runtime', () => {
		for (const sourceText of [engine, ocr, sections]) {
			expect(sourceText).not.toMatch(/(?:import|from)\s*\(?\s*['"]pdfjs-dist\/(?:build|web)\//);
		}
	});
});
