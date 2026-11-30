import { describe, expect, it } from 'vitest';
import { sha256 } from './hash.js';

describe('sha256', () => {
	it('hashes a known buffer to lowercase hex', async () => {
		const blob = new Blob([new TextEncoder().encode('abc')]);
		expect(await sha256(blob)).toBe('ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad');
	});

	it('hashes a File by its content, not its name', async () => {
		const first = new File([new Uint8Array([0, 1, 2, 3])], 'same.epub');
		const second = new File([new Uint8Array([0, 1, 2, 3])], 'renamed.epub');
		expect(await sha256(first)).toBe(await sha256(second));
	});
});
