<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { bookDisplay, updateBookDisplay } from '#lib/catalog/book-display.svelte.js';

	function updateSize(event: Event) {
		updateBookDisplay({ size: Number((event.currentTarget as HTMLInputElement).value) });
	}

	function updateSpacing(event: Event) {
		updateBookDisplay({ spacing: Number((event.currentTarget as HTMLInputElement).value) });
	}
</script>

<section class="space-y-6">
	<p class="text-sm text-slate-600">{m['appearance.description']()}</p>
	<div class="space-y-5">
		<label class="block space-y-2 text-sm font-medium" for="appearance-cover-size">
			<span>{m['organize.cover_size']()} <output>{bookDisplay.size}px</output></span>
			<input id="appearance-cover-size" class="w-full" type="range" min="100" max="280" step="1"
				value={bookDisplay.size} oninput={updateSize} />
		</label>
		<label class="block space-y-2 text-sm font-medium" for="appearance-spacing">
			<span>{m['organize.spacing']()} <output>{bookDisplay.spacing}px</output></span>
			<input id="appearance-spacing" class="w-full" type="range" min="0" max="48" step="2"
				value={bookDisplay.spacing} oninput={updateSpacing} />
		</label>
		{#if bookDisplay.error}
			<AppMessage kind="error" message={m['organize.display_error']()} />
		{/if}
	</div>
</section>
