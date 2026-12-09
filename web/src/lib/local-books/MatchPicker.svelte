<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { libraryDisplayName } from '#lib/libraries/display-name.js';
	import type { BookMatchResult } from './api.js';

	let {
		results,
		filename,
		busy = false,
		onconfirm
	}: {
		results: BookMatchResult[];
		filename: string;
		busy?: boolean;
		onconfirm: (result: BookMatchResult) => void;
	} = $props();
</script>

<section class="space-y-3" aria-labelledby="local-match-heading">
	<h2 id="local-match-heading" class="text-lg font-semibold">{m['reader.local.match.title']()}</h2>
	<p class="text-sm text-slate-600">{m['reader.local.match.help']({ filename })}</p>
	{#if results.length}
		<ul class="divide-y divide-slate-200 rounded-md border border-slate-200">
			{#each results as result (result.book_id)}
				<li class="flex flex-wrap items-center gap-3 p-3">
					{#if result.cover_url}
						<img class="h-20 w-14 rounded object-cover" src={result.cover_url} alt="" loading="lazy" />
					{:else}
						<div class="h-20 w-14 rounded bg-slate-100" aria-hidden="true"></div>
					{/if}
					<div class="min-w-0 flex-1">
						<p class="font-medium">{result.title}</p>
						{#if result.authors.length}<p class="text-sm text-slate-600">{result.authors.join(', ')}</p>{/if}
						<p class="text-sm text-slate-500">{libraryDisplayName(result.library)} · {result.format.toUpperCase()}</p>
					</div>
					<button class="button-primary rounded-md px-3 py-2 text-sm font-medium focus-visible:outline-2"
						disabled={busy} onclick={() => onconfirm(result)}>{m['reader.local.match.confirm']()}</button>
				</li>
			{/each}
		</ul>
	{:else}
		<p class="text-sm text-slate-600">{m['reader.local.match.empty']()}</p>
		<p class="text-sm text-slate-600">{m['reader.local.match.hint']()}</p>
	{/if}
</section>
