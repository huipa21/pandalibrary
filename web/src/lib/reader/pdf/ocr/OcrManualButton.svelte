<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import Icon from '#lib/bookview/Icon.svelte';

	let { onrecognize, disabled = false }: { onrecognize: () => void; disabled?: boolean } = $props();
</script>

<button
	type="button"
	class="pv6-manual"
	data-testid="ocr-manual"
	aria-label={m['pv6.recognize_page']()}
	title={m['pv6.recognize_page']()}
	{disabled}
	onclick={onrecognize}
>
	<Icon name="ocr" class="size-4" />
</button>

<style>
	.pv6-manual {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		min-width: 2rem;
		min-height: 2rem;
		padding: 0 0.25rem;
		border-radius: 0.375rem;
		color: inherit;
		background: transparent;
	}
	.pv6-manual:hover:not(:disabled) {
		background: color-mix(in srgb, currentColor 10%, transparent);
	}
	.pv6-manual:focus-visible {
		outline: 2px solid currentColor;
		outline-offset: 1px;
	}
	.pv6-manual:disabled {
		opacity: 0.5;
		cursor: default;
	}
	@media (max-width: 639px) {
		.pv6-manual { display: none; }
	}
</style>
