<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { READ_STATUSES, readStatusLabel, type ReadStatus } from '#lib/bookview/user-book.js';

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

<fieldset class="grid gap-1">
	<legend class="text-sm font-medium">{m['catalog.books.reading_status_filter']()}</legend>
	<p class="text-xs text-slate-600">{m['catalog.books.reading_status_help']()}</p>
	<div class="grid grid-cols-2 gap-x-2 gap-y-1">
		{#each READ_STATUSES as status (status)}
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
</fieldset>
