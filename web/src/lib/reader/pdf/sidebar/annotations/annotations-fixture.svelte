<script lang="ts">
	import { onMount } from 'svelte';
	import { createReaderController } from '../../../session/reader-controller.svelte.js';
	import { setPdfReaderContext } from '../../context.js';
	import { PdfViewerEngine } from '../../engine.js';
	import type { PdfViewState } from '../../types.js';
	import { createSidebarState } from '../sidebar-state.svelte.js';
	import AnnotationsTab from './AnnotationsTab.svelte';

	const controller = createReaderController(() => ({ bookId: '21', fileId: '31', bookmarkId: null, highlightId: null }));
	const sidebar = createSidebarState({ storage: null });
	const view = $state<PdfViewState>({
		page: 1, pageCount: 2, fraction: 0, offset: 0, zoom: 'auto', scale: 1, layout: 'single', rotation: 0
	});
	const engine = new PdfViewerEngine(document.createElement('div'), {
		relocate() {}, selection() {}, activity() {}, keyboard() {},
		error(error) { console.error('Reveal fixture engine failed', error); }
	});
	sidebar.show('annotations');
	setPdfReaderContext({
		controller, engine, sidebar, view,
		tool: { current: 'select', previous: 'select', set() {} },
		offline: false, bookLanguage: 'en', announce() {},
		ocr: { auto: false, setAuto() {}, request() {}, setRequest() {} }, setToolbarStatus() {}
	});
	onMount(() => {
		const reveal = (event: Event) => {
			if (!(event instanceof CustomEvent)) return;
			const detail: unknown = event.detail;
			if (!detail || typeof detail !== 'object' || !('kind' in detail) || !('id' in detail) ||
				typeof detail.id !== 'string') return;
			if (detail.kind === 'mark' || detail.kind === 'note' || detail.kind === 'insert') {
				sidebar.reveal(detail.kind, detail.id);
			}
		};
		const follow = (event: Event) => {
			if (!(event instanceof CustomEvent)) return;
			const detail: unknown = event.detail;
			if (!detail || typeof detail !== 'object' || !('page' in detail) || typeof detail.page !== 'number') return;
			view.page = detail.page;
			view.offset = 'offset' in detail && typeof detail.offset === 'number' ? detail.offset : 0;
		};
		window.addEventListener('rp7-reveal', reveal);
		window.addEventListener('rp7-follow', follow);
		return () => {
			window.removeEventListener('rp7-reveal', reveal);
			window.removeEventListener('rp7-follow', follow);
			controller.dispose();
			sidebar.dispose();
			void engine.destroy().catch((error: unknown) => console.error('Could not close reveal fixture engine', error));
		};
	});
</script>

<main>
	<h1>Annotations reveal fixture</h1>
	{#if controller.loadError}<p role="alert">{controller.loadError}</p>{/if}
	<div
		role="tabpanel"
		aria-label="Annotations"
		style="display: flex; height: 180px; width: 300px; --shell-text: #1f2937; --shell-surface: white; --shell-border: #cbd5e1;"
	>
		<AnnotationsTab />
	</div>
</main>
