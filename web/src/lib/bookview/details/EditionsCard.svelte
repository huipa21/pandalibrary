<script lang="ts">
	import type { Book } from '#lib/catalog/types.js';
	import * as m from '#lib/paraglide/messages.js';
	import ProgressBar from '#lib/ui/ProgressBar.svelte';
	import type { Progress } from '#lib/reader/types.js';
	import FormatBadge from '../FormatBadge.svelte';
	import { formatPercent, formatSize } from '../format.js';

	let { book, progress }: { book: Book; progress: Progress | null } = $props();
</script>

<section class="min-w-0 space-y-4 card p-5" aria-labelledby="book-editions-heading">
	<h2 id="book-editions-heading" class="text-xs font-semibold tracking-wider text-slate-500 uppercase">{m['bv6.editions']()}</h2>
	{#if book.files.length}
		<ul class="space-y-4">
			{#each book.files as file (file.id)}
				<li class="space-y-2">
					<div class="flex flex-wrap items-center justify-between gap-2">
						<FormatBadge files={[file]} size="xs" />
						<span class="text-xs text-slate-500">{formatSize(file.size_bytes)}</span>
					</div>
					<p class="text-sm text-slate-700 [overflow-wrap:anywhere]">{file.original_filename}</p>
					{#if progress?.book_file_id === file.id}
						<div class="flex items-center gap-2">
							<ProgressBar
								class="min-w-0 flex-1"
								value={progress.percentage * 100}
								max={100}
								label={m['bv6.progress']()}
								height="0.375rem"
								track="var(--color-slate-100)"
								fill="var(--color-emerald-500)"
							/>
							<span class="text-xs text-slate-600">{formatPercent(progress.percentage)}</span>
						</div>
					{/if}
				</li>
			{/each}
		</ul>
	{:else}
		<p class="text-sm text-slate-500">{m['catalog.book.no_files']()}</p>
	{/if}
	<p class="text-sm text-slate-500">
		{m['bv6.files_on_disk']({ count: String(book.files.length) })}
	</p>
</section>
