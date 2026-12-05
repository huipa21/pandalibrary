<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { onMount, onDestroy } from 'svelte';
	import { beforeNavigate } from '$app/navigation';
	import { page } from '$app/state';
	import * as m from '#lib/paraglide/messages.js';
	import { createReaderController } from '#lib/reader/session/reader-controller.svelte.js';
	import ReflowReaderView from '#lib/reader/views/ReflowReaderView.svelte';
	import PdfReaderView from '#lib/reader/views/PdfReaderView.svelte';
	const controller = createReaderController(() => ({
		bookId: page.params.bookId ?? '', fileId: page.params.fileId ?? '',
		bookmarkId: page.url.searchParams.get('bookmark'), highlightId: page.url.searchParams.get('highlight'),
		annotationId: page.url.searchParams.get('annotation'),
		contextLocator: page.url.searchParams.get('locator'), contextFraction: page.url.searchParams.get('fraction'),
		localHash: page.url.searchParams.get('local')
	}));
	onMount(() => controller.mount());
	beforeNavigate((navigation) => controller.beforeNavigate(navigation));
	onDestroy(() => controller.dispose());
</script>

{#if controller.loadError}
	<AppMessage kind="error">
		<p class="min-w-0 flex-1">{controller.loadError}</p>
		<button class="underline underline-offset-4 focus-visible:outline-2" onclick={() => controller.retry()}>{m['reader.retry']()}</button>
		<a class="underline underline-offset-4 focus-visible:outline-2" href="/read">{m['reader.back_to_books']()}</a>
	</AppMessage>
{:else if !controller.book || !controller.file || !controller.format}
	<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['reader.loading']()}</p>
{:else if controller.format === 'pdf'}
	<PdfReaderView {controller} />
{:else}
	<ReflowReaderView {controller} />
{/if}
