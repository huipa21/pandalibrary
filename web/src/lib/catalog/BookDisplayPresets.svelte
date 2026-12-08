<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import {
		applyBookDisplayChoice,
		bookDisplay,
		currentBookDisplayChoice,
		nextBookDisplayChoice,
		type BookDisplayPresetId
	} from './book-display.svelte.js';

	function presetLabel(id: BookDisplayPresetId): string {
		switch (id) {
			case 'small': return m['organize.cover_size_small']();
			case 'medium': return m['organize.cover_size_medium']();
			case 'big': return m['organize.cover_size_big']();
			case 'large': return m['organize.cover_size_large']();
		}
	}

	const activeChoice = $derived(currentBookDisplayChoice());
	const currentLabel = $derived(
		activeChoice === 'auto'
			? `${m['organize.cover_size_auto']()} · ${bookDisplay.size}px`
			: activeChoice === 'custom'
				? `${bookDisplay.size} × ${bookDisplay.spacing}px`
				: presetLabel(activeChoice)
	);

	function cycleChoice() {
		const current = activeChoice === 'custom' ? bookDisplay.size : activeChoice;
		applyBookDisplayChoice(nextBookDisplayChoice(current));
	}
</script>

<button
	type="button"
	class="control-button control-square"
	aria-label={m['organize.cover_size']()}
	title={`${m['organize.cover_size']()} · ${currentLabel}`}
	data-book-display-presets
	data-cover-preset={activeChoice}
	onclick={cycleChoice}
>
	<span
		aria-hidden="true"
		class="block rounded-[2px] border border-current"
		style={`width: ${bookDisplay.size / 12}px; height: ${bookDisplay.size / 8}px`}
	></span>
</button>
