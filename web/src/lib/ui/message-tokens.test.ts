import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const messageSource = readFileSync(new URL('./message.ts', import.meta.url), 'utf8');
const layoutCSS = readFileSync(new URL('../../routes/layout.css', import.meta.url), 'utf8');

/** The dark-theme remap that gives every message colour class a readable value on the dark surface. */
const DARK_SURFACE_SELECTOR = ":root[data-theme='dark'] :is(.app-panel, .message-surface)";

/** Tailwind colour utilities `message.ts` returns: the border, background and text of a message box. */
const COLOUR_CLASS = /\b(?:border|bg|text)-(red|amber|emerald|sky|green)-(\d{2,3})\b/g;

/**
 * `family-shade` pairs used by `message.ts`, deduplicated. A shade that the dark block does not remap
 * inherits the light palette, which is the invisible-text regression this guard exists to catch.
 */
function messageColourTokens(source: string): string[] {
	const tokens = [...source.matchAll(COLOUR_CLASS)].map((match) => `${match[1]}-${match[2]}`);
	return [...new Set(tokens)].sort();
}

/** Body of the dark surface block, from its opening `{` to the matching `}`. */
function darkSurfaceBlock(css: string): string {
	const selectorStart = css.indexOf(DARK_SURFACE_SELECTOR);
	if (selectorStart === -1) throw new Error(`layout.css no longer declares ${DARK_SURFACE_SELECTOR}`);

	const open = css.indexOf('{', selectorStart);
	if (open === -1) throw new Error(`${DARK_SURFACE_SELECTOR} has no declaration block`);

	let depth = 0;
	for (let index = open; index < css.length; index += 1) {
		if (css[index] === '{') depth += 1;
		else if (css[index] === '}') {
			depth -= 1;
			if (depth === 0) return css.slice(open + 1, index);
		}
	}
	throw new Error(`${DARK_SURFACE_SELECTOR} declaration block is never closed`);
}

describe('message colour tokens', () => {
	it('reads a border, background and text colour for every message kind', () => {
		const tokens = messageColourTokens(messageSource);

		expect(tokens).toHaveLength(12);
		expect(new Set(tokens.map((token) => token.split('-')[0]))).toEqual(
			new Set(['red', 'amber', 'emerald', 'sky'])
		);
	});

	it('remaps every message colour shade inside the dark theme surface block', () => {
		const block = darkSurfaceBlock(layoutCSS);
		const unmapped = messageColourTokens(messageSource).filter(
			(token) => !block.includes(`--color-${token}:`)
		);

		expect(unmapped, 'add --color-<family>-<shade> to the dark :is(.app-panel, .message-surface) block').toEqual(
			[]
		);
	});
});
