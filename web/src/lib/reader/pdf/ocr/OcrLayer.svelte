<script lang="ts">
	import { onMount } from 'svelte';
	import { getPdfReaderContext } from '../context.js';
	import { ocrLanguagesFor } from './languages.js';
	import OcrStatusChip from './OcrStatusChip.svelte';
	import OcrManualButton from './OcrManualButton.svelte';
	import type { OcrStatus } from './status.js';
	import type { createOcrEnhancer } from './enhancer.js';

	const reader = getPdfReaderContext();
	let status = $state<OcrStatus>({ state: 'idle' });
	let enhancer = $state<ReturnType<typeof createOcrEnhancer> | null>(null);

	onMount(() => {
		const engine = reader.engine;
		let disposed = false;
		reader.setToolbarStatus('ocr', chip);
		// Loaded lazily so non-scanned reading never pulls in the OCR runtime.
		void import('./enhancer.js').then(({ createOcrEnhancer }) => {
			if (disposed) return;
			enhancer = createOcrEnhancer({
				auto: () => reader.ocr.auto,
				autoActive: () => !disposed,
				pageVisible: (page) => {
					if (page !== engine.state.page) return false;
					const element = engine.pageElement(page);
					if (!element) return false;
					const rect = element.getBoundingClientRect();
					const view = engine.viewport.getBoundingClientRect();
					return rect.bottom > view.top && rect.top < view.bottom && rect.right > view.left && rect.left < view.right;
				},
				languages: () => ocrLanguagesFor(reader.bookLanguage),
				fingerprint: () => engine.fingerprint() || `book-file:${reader.controller.file?.id ?? 'unknown'}`,
				visiblePage: () => engine.state.page,
				onStatus: (next) => { status = next; }
			});
		}).catch((error) => console.error('Could not load scanned-page recognition', error));
		return () => {
			disposed = true;
			void enhancer?.dispose();
			reader.setToolbarStatus('ocr', null);
		};
	});

	$effect(() => {
		const instance = enhancer;
		if (instance) return reader.engine.addPageEnhancer(instance);
	});
</script>

{#snippet chip()}
	<OcrManualButton
		disabled={!enhancer}
		onrecognize={() => {
			const page = reader.engine.state.page;
			enhancer?.request(page);
			reader.engine.rerunEnhancers(page);
		}}
	/>
	<OcrStatusChip {status} />
{/snippet}
