<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { inputClass, secondaryButton } from '#lib/admin/ui.js';
	import { iconControlClass } from '#lib/catalog/filter-styles.js';
	import { AGE_RATINGS, IDENTIFIER_SCHEMES, identifierValue, withIdentifier } from '#lib/metadata/editor.js';
	import type { MergeField } from '#lib/metadata/types.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import Icon from '../Icon.svelte';
	import RatingStars from '../RatingStars.svelte';
	import ChipInput from './ChipInput.svelte';
	import MetadataHealth from './MetadataHealth.svelte';
	import MetadataSaveBar from './MetadataSaveBar.svelte';
	import MetadataSection from './MetadataSection.svelte';
	import ProvenanceBadge from './ProvenanceBadge.svelte';
	import type { MetadataEditorState } from './editor-state.svelte.js';
	import { ageRatingLabel, CONTENT_RATINGS, contentRatingLabel, fieldLabels, ROLES, roleLabel } from './labels.js';

	let { editor, coverSource, onSearch }: {
		editor: MetadataEditorState;
		coverSource: string | null;
		onSearch: () => void;
	} = $props();

	const draft = $derived(editor.draft);
	const hasCover = $derived(Boolean(editor.selections.cover || coverSource));
	const ageOptions = $derived.by(() => {
		const values: string[] = AGE_RATINGS.map(String);
		if (draft.age_rating !== '' && !values.includes(draft.age_rating)) values.push(draft.age_rating);
		return values;
	});
	const numberFormat = $derived(new Intl.NumberFormat(getLocale(), { maximumFractionDigits: 2 }));

	/** Provider ratings are 0-5 with decimals; the shared star component takes whole 1-10 steps. */
	function stars(score: number): number {
		return Math.min(10, Math.max(1, Math.round(score * 2)));
	}

	function movePerson(index: number, offset: -1 | 1) {
		const next = index + offset;
		if (next < 0 || next >= draft.authors.length) return;
		const authors = [...draft.authors];
		[authors[index], authors[next]] = [authors[next]!, authors[index]!];
		editor.setDraft({ ...draft, authors }, 'authors');
	}

	function setIsbn(scheme: 'isbn10' | 'isbn13', value: string) {
		editor.setDraft(withIdentifier(draft, scheme, value), 'identifiers');
	}

	const legendClass = 'mb-1 pr-20 text-sm font-medium text-slate-700';
	const srLegendClass = 'sr-only';
</script>

{#snippet text(field: 'title' | 'subtitle' | 'language' | 'publisher' | 'published_date' | 'page_count', span = '')}
	<fieldset class={`relative min-w-0 ${span}`} data-field={field}>
		<legend class={legendClass}>{fieldLabels[field]()}</legend>
		<div class="absolute right-0 top-0"><ProvenanceBadge {editor} {field} /></div>
		<input class={`${inputClass} w-full`} aria-label={fieldLabels[field]()} id={`metadata-${field}`}
			inputmode={field === 'page_count' ? 'numeric' : 'text'}
			bind:value={editor.draft[field]} oninput={() => editor.edited(field)} />
	</fieldset>
{/snippet}

{#snippet badge(field: MergeField)}<ProvenanceBadge {editor} {field} />{/snippet}

<form aria-label={m['metadata.form.name']()} class="min-w-0" onsubmit={(event) => {
	event.preventDefault();
	if (!editor.busy && !editor.lookupPending && editor.dirty) void editor.save();
}}>
	<div class="grid min-w-0 gap-6 md:grid-cols-[minmax(10rem,14rem)_minmax(0,1fr)]">
		<aside class="grid min-w-0 content-start gap-4">
			<section class="card min-w-0 space-y-3 p-4" aria-labelledby="metadata-cover-heading">
				<div class="flex items-center justify-between gap-2">
					<h2 id="metadata-cover-heading" class="text-xs font-semibold tracking-wider text-slate-500 uppercase">{fieldLabels.cover()}</h2>
					{@render badge('cover')}
				</div>
				<fieldset class="min-w-0" data-field="cover" disabled={editor.busy || editor.lookupPending}>
					<legend class={srLegendClass}>{fieldLabels.cover()}</legend>
					{#if editor.selections.cover}
						<p class="mb-2 text-sm text-slate-700">{m['metadata.cover.chosen']({ provider: editor.selections.cover.provider })}</p>
						{#if editor.chosenCoverPending}
							<p class="text-sm text-slate-600" role="status">{m['metadata.cover.previewing']()}</p>
						{:else if editor.chosenCoverUrl}
							<img class="block max-h-80 w-full rounded-md bg-slate-50 object-contain"
								src={editor.chosenCoverUrl} alt={m['metadata.cover.preview_alt']({ provider: editor.selections.cover.provider })} />
						{:else if editor.chosenCoverError}
							<AppMessage kind="error" message={editor.chosenCoverError} />
						{/if}
					{:else if coverSource}
						<img class="block max-h-80 w-full rounded-md bg-slate-50 object-contain" src={coverSource} alt={m['metadata.cover.current_alt']()} />
					{:else}
						<p class="grid aspect-[2/3] place-items-center rounded-md bg-slate-50 px-2 text-center text-sm text-slate-500">{m['metadata.cover.none']()}</p>
					{/if}
				</fieldset>

				<div class="cover-actions flex flex-wrap gap-2">
					{#if !editor.dirty}
						<button type="button" class={iconControlClass} aria-label={m['metadata.view.edit']()} title={m['metadata.view.edit']()}
							disabled={editor.busy || editor.lookupPending} onclick={() => document.getElementById('metadata-title')?.focus()}>
							<Icon name="pencil" />
						</button>
					{/if}
					<button type="button" class={iconControlClass} aria-label={m['metadata.restore_all']()} title={m['metadata.restore_all']()}
						disabled={editor.busy || editor.lookupPending || !editor.dirty} onclick={() => editor.restoreAll()}>
						<Icon name="undo" />
					</button>
					<button type="button" class={iconControlClass} aria-label={m['metadata.search.open']()} title={m['metadata.search.open']()}
						disabled={editor.busy || editor.lookupPending} onclick={onSearch}>
						<Icon name="search" />
					</button>
				</div>

				<div class="grid gap-1" aria-busy={editor.uploading}>
					<label class="text-sm font-medium text-slate-700" for="metadata-cover-upload">{m['metadata.cover.upload']()}</label>
					<input id="metadata-cover-upload" class="w-full min-w-0 text-xs" type="file" accept="image/jpeg,image/png,image/webp"
						disabled={editor.busy || editor.lookupPending}
						onchange={(event) => {
							const input = event.currentTarget;
							const file = input.files?.[0];
							input.value = '';
							if (file) void editor.uploadCover(file);
						}} />
					<p class="text-xs text-slate-500">{m['metadata.cover.upload_hint']()}</p>
					{#if editor.uploadError}<AppMessage kind="error" message={editor.uploadError} />{/if}
				</div>
			</section>

			<section class="card min-w-0 space-y-2 p-4" aria-labelledby="metadata-ratings-heading">
				<div class="flex items-center justify-between gap-2">
					<h2 id="metadata-ratings-heading" class="text-xs font-semibold tracking-wider text-slate-500 uppercase">{fieldLabels.ratings()}</h2>
					{@render badge('ratings')}
				</div>
				<fieldset class="min-w-0" data-field="ratings">
					<legend class={srLegendClass}>{fieldLabels.ratings()}</legend>
					{#if draft.ratings.length}
						<ul class="space-y-3">
							{#each draft.ratings as row (row.provider)}
								<li data-provider={row.provider} class="min-w-0 space-y-0.5">
									<span class="block truncate text-xs font-medium capitalize text-slate-600">{row.provider}</span>
									<span class="flex flex-wrap items-center gap-1.5">
										{#if row.rating == null}
											<span class="text-sm text-slate-500">–</span>
										{:else}
											<RatingStars value={stars(row.rating)} size="sm" showValue={false} />
											<span class="text-sm tabular-nums text-slate-700">{numberFormat.format(row.rating)}</span>
										{/if}
									</span>
									{#if row.count != null}
										<span class="block text-xs text-slate-500">{m['metadata.ratings.count']({ count: numberFormat.format(row.count) })}</span>
									{/if}
								</li>
							{/each}
						</ul>
					{:else}
						<p class="text-sm text-slate-500">{m['metadata.ratings.empty']()}</p>
					{/if}
				</fieldset>
			</section>

			<MetadataHealth draft={editor.draft} {hasCover} />
		</aside>

		<div class="min-w-0 space-y-6">
			<fieldset class="min-w-0 space-y-6" disabled={editor.busy || editor.lookupPending}>
			<MetadataSection id="metadata-section-book" title={m['metadata.section.book']()}>
				<div class="grid gap-4 sm:grid-cols-2">
					{@render text('title', 'sm:col-span-2')}
					{@render text('subtitle', 'sm:col-span-2')}
					<fieldset class="relative min-w-0 sm:col-span-2" data-field="authors">
						<legend class={legendClass}>{fieldLabels.authors()}</legend>
						<div class="absolute right-0 top-0">{@render badge('authors')}</div>
						<div class="space-y-2">
							{#each draft.authors as person, index (index)}
								<div class="flex flex-wrap items-center gap-2">
									<label class="sr-only" for={`person-name-${index}`}>{m['metadata.person.name']({ number: index + 1 })}</label>
									<input class={`${inputClass} min-w-40 flex-1`} id={`person-name-${index}`} value={person.name}
										oninput={(event) => { editor.draft.authors[index] = { ...person, name: event.currentTarget.value }; editor.edited('authors'); }} />
									<label class="sr-only" for={`person-role-${index}`}>{m['metadata.person.role']({ number: index + 1 })}</label>
									<select class={`${inputClass} w-28`} id={`person-role-${index}`} value={person.role}
										onchange={(event) => { editor.draft.authors[index] = { ...person, role: event.currentTarget.value }; editor.edited('authors'); }}>
										{#each ROLES as role (role)}<option value={role}>{roleLabel(role)}</option>{/each}
										{#if !(ROLES as readonly string[]).includes(person.role)}<option value={person.role}>{person.role}</option>{/if}
									</select>
									<div class="flex gap-1">
										<button type="button" class={iconControlClass} aria-label={m['metadata.person.up']({ number: index + 1 })} title={m['metadata.person.up']({ number: index + 1 })}
											disabled={index === 0} onclick={() => movePerson(index, -1)}>↑</button>
										<button type="button" class={iconControlClass} aria-label={m['metadata.person.down']({ number: index + 1 })} title={m['metadata.person.down']({ number: index + 1 })}
											disabled={index === draft.authors.length - 1} onclick={() => movePerson(index, 1)}>↓</button>
										<button type="button" class={iconControlClass} aria-label={m['metadata.person.remove']({ number: index + 1 })} title={m['metadata.person.remove']({ number: index + 1 })}
											onclick={() => editor.setDraft({ ...draft, authors: draft.authors.filter((_, position) => position !== index) }, 'authors')}><Icon name="x" class="size-4" /></button>
									</div>
								</div>
							{/each}
							<button type="button" class={secondaryButton}
								onclick={() => editor.setDraft({ ...draft, authors: [...draft.authors, { name: '', role: 'author' }] }, 'authors')}>{m['metadata.person.add']()}</button>
						</div>
					</fieldset>
				</div>
			</MetadataSection>

			<MetadataSection id="metadata-section-publication" title={m['metadata.section.publication']()}>
				<div class="grid gap-4 sm:grid-cols-2">
					{@render text('publisher')}
					{@render text('published_date')}
					{@render text('language')}
					{@render text('page_count')}
					<fieldset class="relative min-w-0 sm:col-span-2" data-field="series">
						<legend class={legendClass}>{fieldLabels.series()}</legend>
						<div class="absolute right-0 top-0">{@render badge('series')}</div>
						<div class="grid gap-3 sm:grid-cols-[minmax(0,2fr)_minmax(0,1fr)_minmax(0,1fr)]">
							<div class="min-w-0">
								<label class="mb-1 block text-xs text-slate-600" for="series-name">{m['metadata.series.name']()}</label>
								<input class={`${inputClass} w-full`} id="series-name" bind:value={editor.draft.series.name} oninput={() => editor.edited('series')} />
							</div>
							<div class="min-w-0">
								<label class="mb-1 block text-xs text-slate-600" for="series-index">{m['metadata.series.index']()}</label>
								<input class={`${inputClass} w-full`} id="series-index" inputmode="decimal" bind:value={editor.draft.series.index} oninput={() => editor.edited('series')} />
							</div>
							<div class="min-w-0">
								<label class="mb-1 block text-xs text-slate-600" for="series-total">{m['metadata.series.total']()}</label>
								<input class={`${inputClass} w-full`} id="series-total" inputmode="numeric" bind:value={editor.draft.series.total} oninput={() => editor.edited('series')} />
							</div>
						</div>
					</fieldset>
				</div>
			</MetadataSection>

			<MetadataSection id="metadata-section-classification" title={m['metadata.section.classification']()}>
				<div class="space-y-4">
					<fieldset class="relative min-w-0" data-field="genres">
						<legend class={legendClass}>{fieldLabels.genres()}</legend>
						<div class="absolute right-0 top-0">{@render badge('genres')}</div>
						<ChipInput {editor} field="genres" newLabel={m['metadata.genres.new']()} addLabel={m['metadata.genres.add']()}
							removeLabel={(name) => m['metadata.genres.remove_named']({ name })} emptyLabel={m['metadata.genres.empty']()} removeText={m['metadata.tags.remove']()} />
					</fieldset>
					<fieldset class="relative min-w-0" data-field="moods">
						<legend class={legendClass}>{fieldLabels.moods()}</legend>
						<div class="absolute right-0 top-0">{@render badge('moods')}</div>
						<ChipInput {editor} field="moods" newLabel={m['metadata.moods.new']()} addLabel={m['metadata.moods.add']()}
							removeLabel={(name) => m['metadata.moods.remove_named']({ name })} emptyLabel={m['metadata.moods.empty']()} removeText={m['metadata.tags.remove']()} />
					</fieldset>
					<fieldset class="relative min-w-0" data-field="tags">
						<legend class={legendClass}>{fieldLabels.tags()}</legend>
						<div class="absolute right-0 top-0">{@render badge('tags')}</div>
						<ChipInput {editor} field="tags" newLabel={m['metadata.tags.new']()} addLabel={m['metadata.tags.add']()}
							removeLabel={(name) => m['metadata.tags.remove_named']({ name })} emptyLabel={m['metadata.tags.empty']()} removeText={m['metadata.tags.remove']()} />
					</fieldset>
					<div class="grid gap-4 sm:grid-cols-2">
						<fieldset class="relative min-w-0" data-field="age_rating">
							<legend class={legendClass}>{fieldLabels.age_rating()}</legend>
							<div class="absolute right-0 top-0">{@render badge('age_rating')}</div>
							<select class={`${inputClass} w-full`} aria-label={fieldLabels.age_rating()} id="metadata-age_rating" bind:value={editor.draft.age_rating} onchange={() => editor.edited('age_rating')}>
								<option value="">{m['metadata.age.none']()}</option>
								{#each ageOptions as age (age)}<option value={age}>{ageRatingLabel(age)}</option>{/each}
							</select>
						</fieldset>
						<fieldset class="relative min-w-0" data-field="content_rating">
							<legend class={legendClass}>{fieldLabels.content_rating()}</legend>
							<div class="absolute right-0 top-0">{@render badge('content_rating')}</div>
							<select class={`${inputClass} w-full`} aria-label={fieldLabels.content_rating()} id="metadata-content_rating" bind:value={editor.draft.content_rating} onchange={() => editor.edited('content_rating')}>
								<option value="">{m['metadata.content.none']()}</option>
								{#each CONTENT_RATINGS as rating (rating)}<option value={rating}>{contentRatingLabel(rating)}</option>{/each}
							</select>
						</fieldset>
					</div>
				</div>
			</MetadataSection>

			<MetadataSection id="metadata-section-identifiers" title={m['metadata.section.providers']()}>
				<p class="text-sm text-slate-600">{m['metadata.provider_section.help']()}</p>
				<div class="grid gap-4 sm:grid-cols-2">
					<fieldset class="min-w-0" data-field="isbn10">
						<legend class={legendClass}>{m['metadata.field.isbn10']()}</legend>
						<input class={`${inputClass} w-full`} aria-label={m['metadata.field.isbn10']()} id="metadata-isbn10" value={identifierValue(draft, 'isbn10')}
							oninput={(event) => setIsbn('isbn10', event.currentTarget.value)} />
					</fieldset>
					<fieldset class="min-w-0" data-field="isbn13">
						<legend class={legendClass}>{m['metadata.field.isbn13']()}</legend>
						<input class={`${inputClass} w-full`} aria-label={m['metadata.field.isbn13']()} id="metadata-isbn13" value={identifierValue(draft, 'isbn13')}
							oninput={(event) => setIsbn('isbn13', event.currentTarget.value)} />
					</fieldset>
				</div>
				<fieldset class="relative min-w-0" data-field="identifiers">
					<legend class={srLegendClass}>{fieldLabels.identifiers()}</legend>
					<div class="absolute right-0 top-0">{@render badge('identifiers')}</div>
					<div class="space-y-2">
						{#each draft.identifiers as identifier, index (index)}
							<div class="flex flex-wrap items-center gap-2">
								<label class="sr-only" for={`identifier-scheme-${index}`}>{m['metadata.identifier.scheme']({ number: index + 1 })}</label>
								<select class={`${inputClass} w-32`} id={`identifier-scheme-${index}`} value={identifier.scheme}
									onchange={(event) => { editor.draft.identifiers[index] = { ...identifier, scheme: event.currentTarget.value }; editor.edited('identifiers'); }}>
									{#if identifier.scheme === ''}<option value=""></option>{/if}
									{#each IDENTIFIER_SCHEMES as scheme (scheme)}<option value={scheme}>{scheme}</option>{/each}
									{#if identifier.scheme !== '' && !(IDENTIFIER_SCHEMES as readonly string[]).includes(identifier.scheme)}<option value={identifier.scheme}>{identifier.scheme}</option>{/if}
								</select>
								<label class="sr-only" for={`identifier-value-${index}`}>{m['metadata.identifier.value']({ number: index + 1 })}</label>
								<input class={`${inputClass} min-w-40 flex-1`} id={`identifier-value-${index}`} value={identifier.value}
									oninput={(event) => { editor.draft.identifiers[index] = { ...identifier, value: event.currentTarget.value }; editor.edited('identifiers'); }} />
								<button type="button" class={iconControlClass} aria-label={m['metadata.identifier.remove']({ number: index + 1 })} title={m['metadata.identifier.remove']({ number: index + 1 })}
									onclick={() => editor.setDraft({ ...draft, identifiers: draft.identifiers.filter((_, position) => position !== index) }, 'identifiers')}><Icon name="x" class="size-4" /></button>
							</div>
						{/each}
						<button type="button" class={secondaryButton}
							onclick={() => editor.setDraft({ ...draft, identifiers: [...draft.identifiers, { scheme: '', value: '' }] }, 'identifiers')}>{m['metadata.identifier.add']()}</button>
					</div>
				</fieldset>
			</MetadataSection>

			<MetadataSection id="metadata-section-description" title={m['metadata.section.description']()}>
				<fieldset class="relative min-w-0" data-field="description">
					<legend class={srLegendClass}>{fieldLabels.description()}</legend>
					<div class="mb-1 flex flex-wrap items-center justify-end gap-2">
						<span class="text-xs tabular-nums text-slate-500">{m['metadata.description.count']({ count: numberFormat.format(draft.description.length) })}</span>
						{@render badge('description')}
					</div>
					<textarea class={`${inputClass} min-h-40 w-full resize-y`} aria-label={fieldLabels.description()} id="metadata-description" rows="8"
						bind:value={editor.draft.description} oninput={() => editor.edited('description')}></textarea>
				</fieldset>
			</MetadataSection>
			</fieldset>

			{#if editor.dirty || editor.saveError || editor.recoveryBlocked}
				<MetadataSaveBar {editor} showRestore={false} />
			{/if}
		</div>
	</div>
</form>
