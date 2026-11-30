<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import ProgressBar from '#lib/ui/ProgressBar.svelte';
	import { formatPercent } from './format.js';
	import type { ReadStatus } from './user-book.js';

	let { percentage, status }: { percentage: number | null; status: ReadStatus } = $props();
	const value = $derived(status === 'finished' ? 1 : percentage);
</script>

{#if value !== null && value > 0}
	{@const percent = formatPercent(value)}
	<div class="absolute inset-x-0 bottom-0 rounded-b-md bg-gradient-to-t from-black/70 to-transparent px-2 pt-6 pb-2">
		<div class="flex items-center gap-2">
			<ProgressBar
				class="min-w-0 flex-1"
				value={value * 100}
				max={100}
				label={m['bc4.progress']({ percent })}
				track="rgb(255 255 255 / 0.3)"
				fill="var(--color-emerald-400)"
			/>
			<span class="text-[11px] font-semibold text-white tabular-nums" aria-hidden="true">{percent}</span>
		</div>
	</div>
{/if}
