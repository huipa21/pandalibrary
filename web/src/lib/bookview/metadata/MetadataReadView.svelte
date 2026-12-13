<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { createDraft } from '#lib/metadata/editor.js';
	import type { MergeField } from '#lib/metadata/types.js';
	import ExpandableText from '../ExpandableText.svelte';
	import { draftValues, fieldLabels } from './labels.js';
	import type { MetadataEditorState } from './editor-state.svelte.js';
	import MetadataCoverRail from './MetadataCoverRail.svelte';
	import MetadataHealth from './MetadataHealth.svelte';
	import MetadataSection from './MetadataSection.svelte';
	import ProviderRatings from './ProviderRatings.svelte';

	let { editor, coverSource, onEdit, onSearch }: {
		editor: MetadataEditorState;
		coverSource: string | null;
		onEdit: (field?: string) => void;
		onSearch: () => void;
	} = $props();

	const saved = $derived(createDraft(editor.book));
	const hasCover = $derived(Boolean(editor.selections.cover || coverSource));

	function text(field: MergeField): string {
		const values = draftValues(saved, field);
		return values.length ? values.join(', ') : '—';
	}

	function isbn(scheme: 'isbn10' | 'isbn13'): string {
		return saved.identifiers.find((identifier) => identifier.scheme === scheme)?.value || '—';
	}

	const otherIdentifiers = $derived(saved.identifiers.filter((identifier) =>
		identifier.scheme !== 'isbn10' && identifier.scheme !== 'isbn13'));
</script>

{#snippet row(field: string, label: string, value: string, span = '')}
	<div class={`grid grid-cols-[7.5rem_minmax(0,1fr)] items-baseline gap-2 text-sm ${span}`} data-field={field}>
		<dt class="text-slate-500">{label}</dt>
		<dd class="min-w-0 text-slate-800 [overflow-wrap:anywhere]">{value}</dd>
	</div>
{/snippet}

{#snippet chips(field: 'tags' | 'genres' | 'moods', label: string, tone: 'slate' | 'amber' = 'slate')}
	<div class="grid grid-cols-[7.5rem_minmax(0,1fr)] items-baseline gap-2 text-sm" data-field={field}>
		<dt class="text-slate-500">{label}</dt>
		<dd class="min-w-0">
			{#if saved[field].length}
				<div class="flex flex-wrap gap-1.5">
					{#each saved[field] as value (value)}
						<span class={`rounded-full px-2.5 py-0.5 text-xs font-medium ${tone === 'amber' ? 'bg-amber-100 text-amber-800' : 'bg-slate-100 text-slate-700'}`}>{value}</span>
					{/each}
				</div>
			{:else}
				<span class="text-slate-800">—</span>
			{/if}
		</dd>
	</div>
{/snippet}

<form aria-label={m['metadata.form.name']()} class="min-w-0">
	<div class="grid min-w-0 gap-4 md:grid-cols-[10rem_minmax(0,1fr)] xl:grid-cols-[10rem_minmax(0,1fr)_16rem]">
		<MetadataCoverRail mode="read" {editor} {coverSource} onEdit={() => onEdit()} {onSearch} />

		<div class="grid min-w-0 content-start gap-4">
			<MetadataSection id="metadata-section-book" title={m['metadata.section.book']()}>
				<dl class="grid gap-x-4 gap-y-1.5 xl:grid-cols-2">
					{@render row('title', fieldLabels.title(), text('title'), 'xl:col-span-2')}
					{@render row('original_title', fieldLabels.original_title(), text('original_title'), 'xl:col-span-2')}
					{@render row('subtitle', fieldLabels.subtitle(), text('subtitle'), 'xl:col-span-2')}
					{@render row('authors', fieldLabels.authors(), text('authors'), 'xl:col-span-2')}
				</dl>
			</MetadataSection>

			<MetadataSection id="metadata-section-publication" title={m['metadata.section.publication']()}>
				<dl class="grid gap-x-4 gap-y-1.5 xl:grid-cols-2">
					{@render row('publisher', fieldLabels.publisher(), text('publisher'))}
					{@render row('published_date', fieldLabels.published_date(), text('published_date'))}
					{@render row('language', fieldLabels.language(), text('language'))}
					{@render row('page_count', fieldLabels.page_count(), text('page_count'))}
					{@render row('series', fieldLabels.series(), text('series'))}
				</dl>
			</MetadataSection>

			<MetadataSection id="metadata-section-classification" title={m['metadata.section.classification']()}>
				<dl class="grid gap-x-4 gap-y-1.5 xl:grid-cols-2">
					{@render chips('genres', fieldLabels.genres())}
					{@render chips('moods', fieldLabels.moods(), 'amber')}
					{@render chips('tags', fieldLabels.tags())}
					{@render row('age_rating', fieldLabels.age_rating(), text('age_rating'))}
					{@render row('content_rating', fieldLabels.content_rating(), text('content_rating'))}
				</dl>
			</MetadataSection>

			<MetadataSection id="metadata-section-identifiers" title={m['metadata.section.providers']()}>
				<dl class="grid gap-x-4 gap-y-1.5 xl:grid-cols-2">
					{@render row('isbn10', m['metadata.field.isbn10'](), isbn('isbn10'))}
					{@render row('isbn13', m['metadata.field.isbn13'](), isbn('isbn13'))}
					<div class="grid grid-cols-[7.5rem_minmax(0,1fr)] items-baseline gap-2 text-sm xl:col-span-2" data-field="identifiers">
						<dt class="text-slate-500">{fieldLabels.identifiers()}</dt>
						<dd class="min-w-0 text-slate-800 [overflow-wrap:anywhere]">
							{#if otherIdentifiers.length}
								<ul class="space-y-0.5">
									{#each otherIdentifiers as identifier (`${identifier.scheme}:${identifier.value}`)}
										<li>{identifier.scheme}: {identifier.value}</li>
									{/each}
								</ul>
							{:else}
								—
							{/if}
						</dd>
					</div>
				</dl>
			</MetadataSection>

			<MetadataSection id="metadata-section-description" title={m['metadata.section.description']()}>
				<div class="text-sm text-slate-800" data-field="description">
					{#if saved.description.trim()}
						<ExpandableText text={saved.description} lines={4} />
					{:else}
						<p class="text-slate-800">—</p>
					{/if}
				</div>
			</MetadataSection>
		</div>

		<aside class="grid min-w-0 content-start gap-4 md:col-span-2 md:grid-cols-2 xl:col-span-1 xl:grid-cols-1">
			<ProviderRatings {editor} />
			<MetadataHealth draft={saved} {hasCover} onJump={(field) => onEdit(field)} />
		</aside>
	</div>
</form>
