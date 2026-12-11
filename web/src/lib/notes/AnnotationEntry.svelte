<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import BookCover from '#lib/bookview/BookCover.svelte';
	import { renderMarkdown } from '#lib/reader/markdown.js';
	import AnnotationImage from '#lib/reader/AnnotationImage.svelte';
	import type { AnnotationEntry } from './types.js';
	import { annotationHref, annotationKind, annotationTagClass } from './entry.js';
	import { formatDisplayDateTime } from '#lib/display/preferences.svelte.js';

	let {
		item,
		selectable = false,
		selected = false,
		onselect = () => {}
	}: {
		item: AnnotationEntry;
		selectable?: boolean;
		selected?: boolean;
		onselect?: (checked: boolean) => void;
	} = $props();
	const href = $derived(annotationHref(item));
	const kind = $derived(annotationKind(item));
	const excerpt = $derived(item.content.trim().replace(/\s+/g, ' ').slice(0, 80));
	const selectLabel = $derived(m['notes.select']({
		title: excerpt ? `${item.book_title} — ${excerpt}` : item.book_title
	}));
	const label = $derived(kind === 'review' ? m['notes.activity.review']()
		: kind === 'comment' ? m['notes.activity.comment']()
		: kind === 'highlight' ? m['notes.kind.highlight']()
		: kind === 'underline' ? m['pv10.underline']()
		: kind === 'strikeout' ? m['pv10.strikeout']()
		: m['notes.title']());
</script>

<div class="relative flex min-w-0 items-start gap-2">
	{#if selectable}
		<input
			type="checkbox"
			class="relative z-10 mt-4 size-4 shrink-0 accent-slate-900 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-700"
			checked={selected}
			aria-label={selectLabel}
			onchange={(event) => onselect(event.currentTarget.checked)}
		/>
	{/if}
	<a {href} class="flex min-w-0 flex-1 items-start gap-3 rounded-md px-2 py-4 text-inherit no-underline hover:bg-slate-50 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-700" class:bg-slate-50={selected}>
		<div class="w-12 shrink-0">
			<BookCover id={item.book_id} title={item.book_title} coverUrl={item.cover_url} size="xs" class="w-12" />
		</div>
		<div class="min-w-0 flex-1 space-y-1">
			<div class="flex flex-wrap items-center gap-x-3 gap-y-1">
				<span class="rounded-full px-2 py-0.5 text-xs font-semibold {annotationTagClass(kind)}">{label}</span>
				<time class="text-xs text-slate-500" datetime={item.created_at}>{formatDisplayDateTime(item.created_at)}</time>
			</div>
			<p class="break-words font-medium text-slate-900">{item.book_title}</p>
			{#if kind === 'comment' && item.anchor}
				<blockquote class="border-l-2 border-emerald-700 pl-3 text-sm text-slate-600">{item.anchor}</blockquote>
			{/if}
			{#if item.asset_sha256}
				<div class="max-w-xs">
					<AnnotationImage sha256={item.asset_sha256} alt={m['reader.note.image']()} class="max-h-64 max-w-full rounded border border-slate-200" />
				</div>
			{/if}
			{#if kind === 'comment'}
				<div class="reader-markdown break-words text-sm leading-6 text-slate-800">{@html renderMarkdown(item.content, false)}</div>
			{:else}
				<p class="break-words whitespace-pre-wrap text-sm leading-6 text-slate-800">{item.content}</p>
			{/if}
		</div>
	</a>
</div>
