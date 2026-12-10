<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { onDestroy, tick, untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import * as m from '#lib/paraglide/messages.js';
	import { requestErrorKind } from '#lib/paging/errors.js';
	import { translate } from '#lib/paging/translate.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { AnnotationSearch } from '#lib/notes/AnnotationSearch.svelte.js';
	import PersonalActivityFeed from '#lib/notes/PersonalActivityFeed.svelte';
	import AnnotationsSummary from '#lib/notes/AnnotationsSummary.svelte';
	import AnnotationEntry from '#lib/notes/AnnotationEntry.svelte';
	import SearchField from '#lib/search/SearchField.svelte';
	import KindFilter from '#lib/notes/KindFilter.svelte';
	import DashboardTabs from '#lib/dashboard/DashboardTabs.svelte';
	import { annotationKindFilter } from '#lib/notes/entry.js';
	import {
		annotationErrorKey, annotationQueryIssue, isShortQuery,
		MAX_ANNOTATION_QUERY_CHARS, MAX_ANNOTATION_RESULTS, normalizeAnnotationQuery,
		NOTES_QUERY_PARAM, notesPageHref
	} from '#lib/notes/api.js';

	const search = new AnnotationSearch();
	const query = $derived(normalizeAnnotationQuery(page.url.searchParams.get(NOTES_QUERY_PARAM)));
	const kind = $derived(annotationKindFilter(page.url.searchParams.get('kind')));
	const queryIssue = $derived(annotationQueryIssue(query));
	let draft = $state('');
	let validation = $state('');
	let input = $state<HTMLInputElement | null>(null);
	const errorKind = $derived(requestErrorKind(search.error));

	$effect(() => {
		const current = query;
		const issue = queryIssue;
		const currentKind = kind;
		untrack(() => {
			draft = current;
			validation = issue === 'too_long' ? m['notes.too_long']({ max: MAX_ANNOTATION_QUERY_CHARS }) : '';
			void search.search(issue ? '' : current, currentKind);
		});
	});

	onDestroy(() => search.dispose());

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		const next = normalizeAnnotationQuery(draft);
		if (annotationQueryIssue(next) === 'too_long') {
			validation = m['notes.too_long']({ max: MAX_ANNOTATION_QUERY_CHARS });
			return;
		}
		validation = '';
		if (next === query) {
			if (search.status === 'error') await search.retry();
			return;
		}
		await goto(notesPageHref(next, kind), { reset: false });
	}

	async function clear() {
		draft = '';
		validation = '';
		if (query) await goto(notesPageHref('', kind), { reset: false });
		await tick();
		input?.focus();
	}

	const focusRing = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900';
</script>

<svelte:head>
	<title>{query ? `${query} · ${m['notes.title']()}` : m['notes.title']()} · {m['common.app_name']()}</title>
</svelte:head>

<div class="notes-page">
	<DashboardTabs />

	<section class="notes-layout">
	<section class="notes-container card" aria-labelledby="notes-heading">
		<header class="notes-toolbar">
			<h1 id="notes-heading" class="sr-only">{m['notes.title']()}</h1>
			<form role="search" aria-label={m['notes.landmark']()} class="notes-tools" onsubmit={submit} novalidate>
				<KindFilter value={kind} onchange={(next) => goto(notesPageHref(draft, next), { reset: false })} />
				<SearchField
					class="min-w-52 flex-1 sm:max-w-sm"
					id="notes-query"
					name={NOTES_QUERY_PARAM}
					label={m['notes.label']()}
					placeholder={m['notes.placeholder']()}
					aria-invalid={validation ? 'true' : undefined}
					aria-describedby={validation ? 'notes-validation' : undefined}
					clearLabel={m['notes.clear']()}
					disabled={search.status === 'loading'}
					onclear={clear}
					bind:value={draft}
					bind:input
				/>
			</form>
		</header>
		{#if validation}
			<p id="notes-validation" class="validation" role="alert">{validation}</p>
		{/if}
		<div class="notes-content">
			{#if !query}
				<PersonalActivityFeed {kind} />
			{:else if !queryIssue}
				<section class="space-y-4" aria-labelledby="notes-results-heading" aria-busy={search.status === 'loading'}>
					<h2 id="notes-results-heading" class="flex items-baseline gap-2 text-xl font-semibold">
						{m['notes.activity.heading']()}
						{#if search.status === 'ready'}<span class="text-sm font-normal text-slate-600" role="status">{search.results.length}</span>{/if}
					</h2>
					{#if isShortQuery(query)}
						<p class="text-sm text-slate-600">{m['notes.short_hint']()}</p>
					{/if}
					{#if search.status === 'error'}
						<AppMessage kind="error">
							<p class="min-w-0 flex-1">{translate(annotationErrorKey(search.error))}</p>
							{#if errorKind === 'unauthorized'}
								<a class="underline underline-offset-4 {focusRing}" href="/login">{m['notes.sign_in']()}</a>
							{:else if errorKind === 'invalid'}
								<button class="underline underline-offset-4 {focusRing}" onclick={clear}>{m['notes.restart']()}</button>
							{:else}
								<button class="underline underline-offset-4 {focusRing}" onclick={() => search.retry()}>{m['notes.retry']()}</button>
							{/if}
						</AppMessage>
					{:else if search.status === 'loading'}
						<p use:showLoadingAfterDelay role="status" class="text-sm text-slate-600">{m['notes.loading']()}</p>
					{:else if search.status === 'ready' && search.results.length === 0}
						<p role="status" class="text-sm text-slate-600">{m['notes.empty']({ query })}</p>
					{:else if search.status === 'ready'}
						{#if search.capped}<p role="status" class="text-sm text-slate-600">{m['notes.capped']({ max: MAX_ANNOTATION_RESULTS })}</p>{/if}
						<ol class="divide-y divide-slate-200" aria-label={m['notes.results_label']()}>
							{#each search.results as item (`${item.kind}:${item.id}`)}
								<li><AnnotationEntry {item} /></li>
							{/each}
						</ol>
					{/if}
				</section>
			{/if}
		</div>
	</section>
		<AnnotationsSummary />
	</section>
</div>

<style>
	.notes-page { display: grid; gap: .75rem; }
	.notes-layout { display: grid; grid-template-columns: minmax(0, 1fr) 20rem; gap: 1.25rem; align-items: start; }
	.notes-container { min-width: 0; overflow: hidden; }
	.notes-toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: .75rem; padding: .75rem 1rem; border-bottom: 1px solid var(--shell-border); }
	.notes-tools { display: flex; flex: 1; flex-wrap: wrap; min-width: 0; align-items: center; gap: .75rem; }
	.validation { padding: .75rem 1rem 0; font-size: .875rem; line-height: 1.25rem; color: var(--shell-danger, #b91c1c); }
	.notes-content { padding: 1rem; }
	@media (min-width: 40rem) { .notes-content { padding: 1.5rem; } }
	/* Two-column layout: pin the toolbar and summary, scroll only the annotation list. */
	@media (min-width: 60rem) {
		.notes-layout { height: calc(100dvh - var(--shell-content-top) - var(--shell-gap) - 3.75rem); min-height: 20rem; align-items: stretch; }
		.notes-container { display: flex; flex-direction: column; max-height: 100%; }
		.notes-toolbar { flex: none; }
		.notes-content { flex: 1; min-height: 0; overflow-y: auto; overscroll-behavior: contain; scrollbar-gutter: stable; }
	}
	@media (max-width: 75rem) { .notes-layout { grid-template-columns: minmax(0, 1fr) 19rem; } }
	@media (max-width: 60rem) { .notes-layout { height: auto; grid-template-columns: minmax(0, 1fr); } }
</style>
