<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import type { BookFile } from '#lib/catalog/types.js';
	import { renderMarkdown } from '#lib/reader/markdown.js';
	import { readerFormat } from '#lib/reader/types.js';
	import { resolveMarkColor } from '#lib/reader/annotations.js';
	import AnnotationImage from '#lib/reader/AnnotationImage.svelte';
	import { colorTone, matchSegments, type Mark } from './highlights-model.js';
	import { colorName, typeLabel } from './labels.js';

	let {
		mark,
		bookId,
		file,
		query,
		compact,
		locale,
		selected,
		onselect
	}: {
		mark: Mark;
		bookId: number;
		file: BookFile | undefined;
		query: string;
		compact: boolean;
		locale: string;
		selected: boolean;
		onselect: (checked: boolean) => void;
	} = $props();

	let expanded = $state(false);
	let textElement = $state<HTMLElement | null>(null);
	let overflowing = $state(false);

	const tone = $derived(colorTone(mark.color));
	const segments = $derived(matchSegments(mark.text, query));
	const created = $derived(new Date(mark.created_at));
	const validDate = $derived(Number.isFinite(created.getTime()));
	const dayLabel = $derived(validDate ? new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric' }).format(created) : '');
	const yearLabel = $derived(validDate ? new Intl.DateTimeFormat(locale, { year: 'numeric' }).format(created) : '');
	const readable = $derived(file !== undefined && readerFormat(file.format) !== null);
	const clamped = $derived(compact && !expanded);
	const typeTag = $derived(typeLabel(mark.style, mark.body_md, !!mark.asset_sha256));
	const excerpt = $derived(mark.text.trim().replace(/\s+/g, ' ').slice(0, 80));
	const selectLabel = $derived(m['bv9.select']({ title: excerpt || typeTag }));

	$effect(() => {
		void clamped;
		void mark.text;
		const element = textElement;
		if (!element) return;
		const measure = () => { overflowing = element.scrollHeight > element.clientHeight + 1; };
		measure();
		const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(measure);
		observer?.observe(element);
		return () => observer?.disconnect();
	});

	$effect(() => {
		if (!compact) expanded = false;
	});
</script>

<li class="relative flex gap-3 rounded-md py-4 sm:gap-4" class:bg-slate-50={selected} data-highlight-id={mark.id}>
	<input
		type="checkbox"
		class="relative z-10 mt-1.5 size-4 shrink-0 accent-slate-900 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900"
		checked={selected}
		aria-label={selectLabel}
		onchange={(event) => onselect(event.currentTarget.checked)}
	/>
	{#if readable && file}
		<!-- Stretched link: one target per row, painted above the row's static content so a click
		     anywhere opens the source; the expand button below is lifted to stay usable. -->
		<a
			class="absolute inset-0 rounded-md focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900"
			href={`/read/${bookId}/${file.id}?highlight=${encodeURIComponent(mark.id)}`}
			aria-label={m['bv9.open_label']()}
			title={m['bv9.open_label']()}
		></a>
	{/if}
	<div class="w-12 shrink-0 pt-1 text-right text-xs leading-tight text-slate-500">
		{#if validDate}
			<time datetime={mark.created_at}><span class="block">{dayLabel}</span><span class="block">{yearLabel}</span></time>
		{/if}
	</div>
	<div class="w-[3px] shrink-0 self-stretch rounded-full {tone.bar}" style:background-color={tone.hex} aria-hidden="true"></div>
	<div class="min-w-0 flex-1 space-y-3">
		<span class="sr-only">{m['bv9.highlight_color']({ color: colorName(mark.color) })}</span>
		<p
			bind:this={textElement}
			class="font-serif text-[1.05rem] leading-7 break-words whitespace-pre-line text-slate-900 {clamped ? 'line-clamp-2' : ''}"
			data-testid="highlight-text"
		>
			{#each segments as segment, index (index)}{#if segment.match}<mark class="rounded-sm bg-amber-200 px-0.5 text-inherit">{segment.text}</mark>{:else}{segment.text}{/if}{/each}
		</p>
		{#if mark.body_md.trim() || mark.asset_sha256}
			<!-- Border uses the saturated mark ink of the same hue: the pastel note fill would not read at 2px. -->
			<blockquote class="relative z-10 border-l-2 pl-3" style:border-color={resolveMarkColor(mark.color)}>
				{#if mark.asset_sha256}
					<div class="mb-2">
						<AnnotationImage sha256={mark.asset_sha256} alt={m['reader.note.image']()} class="max-h-64 max-w-full rounded border border-slate-200" />
					</div>
				{/if}
				{#if mark.body_md.trim()}
					<!-- Comment bodies only ever go through the shared sanitizer. -->
					<div class="reader-markdown text-sm break-words text-slate-800 {clamped ? 'line-clamp-2' : ''}">{@html renderMarkdown(mark.body_md)}</div>
				{/if}
			</blockquote>
		{/if}
		{#if compact && (overflowing || expanded)}
			<button
				type="button"
				class="relative z-10 text-sm font-medium text-slate-600 underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900"
				aria-expanded={expanded}
				onclick={() => (expanded = !expanded)}
			>
				{expanded ? m['bv9.collapse']() : m['bv9.expand']()}
			</button>
		{/if}
	</div>
	<div class="flex shrink-0 flex-col items-end gap-2">
		<div class="flex flex-wrap items-center justify-end gap-2">
			{#if file}
				<span class="rounded border border-slate-300 px-1.5 py-0.5 text-[0.7rem] font-semibold tracking-wide text-slate-600 uppercase">{file.format}</span>
			{/if}
			<span data-testid="highlight-kind" class="rounded border border-slate-300 px-1.5 py-0.5 text-[0.7rem] font-semibold tracking-wide text-slate-600">{typeTag}</span>
		</div>
	</div>
</li>
