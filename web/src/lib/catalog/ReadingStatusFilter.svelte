<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { READ_STATUSES, readStatusLabel, type ReadStatus } from '#lib/bookview/user-book.js';
	import { filterControlClass } from './filter-styles.js';
	import Icon from '#lib/bookview/Icon.svelte';

	let { selected = [], onchange }: {
		selected?: readonly ReadStatus[];
		onchange: (value: string) => void;
	} = $props();

	function toggle(status: ReadStatus, checked: boolean) {
		const next = new Set(selected);
		if (checked) next.add(status);
		else next.delete(status);
		onchange(READ_STATUSES.filter((candidate) => next.has(candidate)).join(','));
	}
</script>

<details class="relative">
	<summary
		class="{filterControlClass} flex min-w-48 cursor-pointer list-none items-center justify-between gap-2 [&::-webkit-details-marker]:hidden"
	>
		<span class="truncate">{m['catalog.books.reading_status_filter']()}</span>
		{#if selected.length}
			<span class="text-slate-500">{selected.length}</span>
		{/if}
		<Icon name="chevron-down" class="size-4 shrink-0" />
	</summary>
	<div class="absolute left-0 z-20 mt-1 grid min-w-56 gap-2 rounded-md border border-slate-200 bg-white p-3 shadow-lg">
		<p class="text-xs text-slate-600">{m['catalog.books.reading_status_help']()}</p>
		<fieldset class="grid gap-1.5">
			<legend class="sr-only">{m['catalog.books.reading_status_filter']()}</legend>
			{#each READ_STATUSES as status (status)}
				<label class="flex items-center gap-2 text-sm font-normal text-slate-800">
					<input
						type="checkbox"
						class="size-4 rounded border-slate-300"
						checked={selected.includes(status)}
						onchange={(event) => toggle(status, event.currentTarget.checked)}
					/>
					<span>{readStatusLabel(status)}</span>
				</label>
			{/each}
		</fieldset>
	</div>
</details>
