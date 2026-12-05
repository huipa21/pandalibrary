import { describe, expect, it } from 'vitest';
import { render } from 'svelte/server';
import DialogCloseButton from './DialogCloseButton.svelte';

interface ButtonProps {
	label?: string;
	testid?: string;
	disabled?: boolean;
	title?: string;
}

function renderButton(props: ButtonProps = {}) {
	const { body } = render(DialogCloseButton, {
		props: { label: 'Close', onclick: () => {}, ...props }
	});
	const tag = body.match(/<button\b[^>]*>/);
	expect(tag, 'renders a button element').not.toBeNull();
	return { body, tag: tag![0] };
}

describe('DialogCloseButton', () => {
	it('renders a type="button" whose accessible name is the label prop', () => {
		const { tag } = renderButton({ label: 'Close book details' });

		expect(tag).toContain('type="button"');
		expect(tag).toContain('aria-label="Close book details"');
	});

	it('draws the x icon rather than a text or glyph label', () => {
		const { body } = renderButton();

		expect(body).toContain('data-icon="x"');
	});

	it('exposes the dialog-close test id by default and accepts an override', () => {
		expect(renderButton().tag).toContain('data-testid="dialog-close"');
		expect(renderButton({ testid: 'wordbook-close' }).tag).toContain('data-testid="wordbook-close"');
	});

	it('renders the disabled attribute only while disabled', () => {
		expect(renderButton().tag).not.toContain('disabled=""');
		expect(renderButton({ disabled: true }).tag).toContain('disabled=""');
	});

	it('renders a title only when one is passed', () => {
		expect(renderButton().tag).not.toMatch(/\stitle=/);
		expect(renderButton({ title: 'Close book details' }).tag).toContain('title="Close book details"');
	});
});
