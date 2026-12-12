<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { READ_STATUSES, readStatusLabel, type ReadStatus } from '#lib/bookview/user-book.js';
	import { filterControlClass } from './filter-styles.js';

	let { selected = [], onchange }: {
		selected?: readonly ReadStatus[];
		onchange: (value: string) => void;
	} = $props();

	let query = $state('');
	const visible = $derived.by(() => {
		const needle = query.trim().toLocaleLowerCase();
		if (!needle) return READ_STATUSES;
		return READ_STATUSES.filter((status) => readStatusLabel(status).toLocaleLowerCase().includes(needle));
	});

	function toggle(status: ReadStatus, checked: boolean) {
		const next = new Set(selected);
		if (checked) next.add(status);
		else next.delete(status);
		onchange(READ_STATUSES.filter((candidate) => next.has(candidate)).join(','));
	}
</script>

<fieldset class="grid gap-1">
	<legend class="text-sm font-medium">{m['catalog.books.reading_status_filter']()}</legend>
	<p class="text-xs text-slate-600">{m['catalog.books.reading_status_help']()}</p>
	<input
		type="text"
		class="{filterControlClass} w-full"
		placeholder={m['catalog.books.status_search']()}
		aria-label={m['catalog.books.status_search']()}
		autocomplete="off"
		bind:value={query}
	/>
	{#if visible.length === 0}
		<p class="text-sm font-normal text-slate-500">{m['catalog.books.no_matches']()}</p>
	{:else}
		<div class="grid grid-cols-2 gap-x-2 gap-y-1">
			{#each visible as status (status)}
				<label class="flex cursor-pointer items-center gap-2 rounded px-1 py-1 text-sm font-normal text-slate-800 hover:bg-slate-50">
					<input
						type="checkbox"
						class="size-4 shrink-0 rounded border-slate-300"
						checked={selected.includes(status)}
						onchange={(event) => toggle(status, event.currentTarget.checked)}
					/>
					<span>{readStatusLabel(status)}</span>
				</label>
			{/each}
		</div>
	{/if}
</fieldset>
