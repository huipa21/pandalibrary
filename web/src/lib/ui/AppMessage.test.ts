import { describe, expect, it } from 'vitest';
import { createRawSnippet } from 'svelte';
import { render } from 'svelte/server';
import * as m from '#lib/paraglide/messages.js';
import { baseLocale } from '#lib/paraglide/runtime.js';
import AppMessage from './AppMessage.svelte';
import ToastRegion from './ToastRegion.svelte';
import { clearToasts } from './toast.svelte.js';

/** Every kind maps to one icon and one live-region role; the colour alone is never the signal. */
const kinds = [
	{ kind: 'primary', icon: 'message', role: 'status' },
	{ kind: 'success', icon: 'check', role: 'status' },
	{ kind: 'error', icon: 'circle-alert', role: 'alert' },
	{ kind: 'warning', icon: 'triangle-alert', role: 'status' },
	{ kind: 'info', icon: 'info', role: 'status' }
] as const;

function renderInline(props: Record<string, unknown> = {}) {
	const { body } = render(AppMessage, { props: { kind: 'info', inline: true, ...props } });
	const root = body.match(/<div\b[^>]*>/);
	expect(root, 'renders a root div').not.toBeNull();
	return { body, root: root![0] };
}

describe('AppMessage', () => {
	it('announces an error assertively and every other kind politely', () => {
		for (const { kind, role } of kinds) {
			const { root } = renderInline({ kind });

			expect(root).toContain(`role="${role}"`);
			expect(root).toContain('aria-atomic="true"');
		}
	});

	it('draws the icon that names the severity of each kind', () => {
		for (const { kind, icon } of kinds) {
			const { body } = renderInline({ kind });

			expect(body).toContain(`data-icon="${icon}"`);
		}
	});

	it('renders the message prop as the body copy with the kind heading', () => {
		const { body } = renderInline({ message: 'Could not save this book' });

		expect(body).toContain('Could not save this book');
		expect(body).toContain(m['ui.toast.info']({}, { locale: baseLocale }));
	});

	it('renders a children snippet instead of the message prop', () => {
		const children = createRawSnippet(() => ({
			render: () => '<span>Rich body</span>'
		}));

		const { body } = renderInline({ message: 'Ignored copy', children });

		expect(body).toContain('<span>Rich body</span>');
		expect(body).not.toContain('Ignored copy');
	});

	it('renders an action as a button carrying its label', () => {
		const { body } = renderInline({
			kind: 'error',
			message: 'Could not save',
			action: { label: 'Retry', onclick: () => {} }
		});

		expect(body).toMatch(/<button\b[^>]*type="button"[^>]*>Retry<\/button>/);
	});

	it('leaves a link inside the children snippet as a link', () => {
		const children = createRawSnippet(() => ({
			render: () => '<a href="/libraries">Open Libraries</a>'
		}));

		const { body } = renderInline({ message: 'Shelf missing', children });

		expect(body).toMatch(/<a\b[^>]*href="\/libraries"[^>]*>Open Libraries<\/a>/);
	});

	it('renders no close button when the message is not dismissable', () => {
		const { body } = renderInline({ message: 'Saved', dismissable: true });

		expect(body).not.toContain('data-testid="app-message-close"');
	});

	it('renders exactly one close button labelled with the Paraglide close message', () => {
		const { body } = renderInline({ message: 'Saved', dismissable: true, onclose: () => {} });
		const closeLabel = m['common.close']({}, { locale: baseLocale });

		expect(body.match(/data-testid="app-message-close"/g)).toHaveLength(1);
		expect(body).toContain(`aria-label="${closeLabel}"`);
	});

	it('marks the root as a themed message surface', () => {
		const { root } = renderInline({ message: 'Saved' });

		expect(root).toContain('message-surface');
	});

	it('renders nothing for a plain message so it can surface as a notification', () => {
		const { body } = render(AppMessage, { props: { kind: 'success', message: 'Saved' } });

		expect(body.replace(/<!--[\s\S]*?-->/g, '').trim()).toBe('');
	});
});

describe('ToastRegion', () => {
	it('renders no region at all while the queue is empty', () => {
		clearToasts();

		const { body } = render(ToastRegion, {});

		expect(body).not.toContain('data-testid="toast-region"');
	});
});
