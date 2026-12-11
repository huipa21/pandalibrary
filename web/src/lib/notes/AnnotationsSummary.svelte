<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { BOOKS_CHANGED_EVENT } from '#lib/catalog/events.js';
	import { listPersonalActivity } from './activity.js';
	import { annotationKind, annotationKinds } from './entry.js';

	let { refresh = 0 }: { refresh?: number } = $props();
	let total = $state<number | null>(null);
	let rawCounts = $state<Record<string, number>>({});
	let version = 0;
	let controller: AbortController | null = null;

	async function load() {
		const current = ++version;
		controller?.abort();
		const request = new AbortController();
		controller = request;
		try {
			const page = await listPersonalActivity({ limit: 1, signal: request.signal });
			if (current === version) {
				total = page.total;
				rawCounts = page.counts ?? {};
			}
		} catch (error) {
			if (current === version && !request.signal.aborted) {
				console.error('Could not load the annotation summary', error);
				total = null;
				rawCounts = {};
			}
		}
	}

	// The page bumps `refresh` after a bulk delete so the totals follow the list.
	$effect(() => {
		void refresh;
		untrack(() => void load());
	});

	onMount(() => {
		const changed = () => void load();
		window.addEventListener(BOOKS_CHANGED_EVENT, changed);
		window.addEventListener('focus', changed);
		return () => {
			version += 1;
			controller?.abort();
			window.removeEventListener(BOOKS_CHANGED_EVENT, changed);
			window.removeEventListener('focus', changed);
		};
	});

	// Server kinds are folded to the one client vocabulary (a body-carrying annotation is a comment).
	const folded = $derived.by(() => {
		const counts: Record<string, number> = {};
		for (const [raw, value] of Object.entries(rawCounts)) {
			const kind = annotationKind({ kind: raw });
			counts[kind] = (counts[kind] ?? 0) + value;
		}
		return counts;
	});

	const rows = $derived(annotationKinds.map((kind) => ({ kind, count: folded[kind] ?? 0 })));

	function label(kind: string): string {
		return kind === 'review' ? m['notes.activity.review']()
			: kind === 'comment' ? m['notes.activity.comment']()
			: kind === 'highlight' ? m['notes.kind.highlight']()
			: kind === 'underline' ? m['pv10.underline']()
			: kind === 'strikeout' ? m['pv10.strikeout']()
			: m['notes.title']();
	}
</script>

<aside class="notes-summary card" aria-labelledby="notes-summary-heading">
	<h2 id="notes-summary-heading">{m['notes.summary.heading']()}</h2>
	<p class="muted">{m['notes.summary.help']()}</p>
	{#if total != null}
		<p>{m['notes.summary.total']({ count: total })}</p>
		<dl>
			{#each rows as row (row.kind)}
				<div><dt>{label(row.kind)}</dt><dd>{row.count}</dd></div>
			{/each}
		</dl>
	{/if}
</aside>

<style>
	.notes-summary { padding: 1rem; font-size: .85rem; }
	.notes-summary h2 { font-size: .85rem; font-weight: 700; }
	.notes-summary p { margin-top: .75rem; }
	dl { margin-top: .75rem; border-top: 1px solid var(--shell-border); }
	dl div { display: flex; justify-content: space-between; gap: 1rem; padding: .45rem 0; border-bottom: 1px solid var(--shell-border); }
	dt { color: var(--shell-muted); }
	dd { font-variant-numeric: tabular-nums; }
	.muted { color: var(--shell-muted); }
	/* Two-column layout: the summary stays pinned at its natural height and scrolls on its own. */
	@media (min-width: 60rem) {
		.notes-summary { align-self: start; max-height: 100%; overflow-y: auto; overscroll-behavior: contain; scrollbar-gutter: stable; }
	}
	@media (max-width: 60rem) { .notes-summary { width: 100%; max-width: 36rem; } }
</style>
