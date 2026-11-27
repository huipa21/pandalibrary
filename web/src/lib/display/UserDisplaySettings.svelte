<script lang="ts">
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import {
		DATE_PRESETS,
		TIME_PRESET_OPTIONS,
		datePresetExample,
		previewDateTime,
		timePresetExample,
		validateCustomDateFormat,
		validateCustomTimeFormat,
		type DateFormatSpec,
		type DatePreset,
		type TimeFormatSpec,
		type TimePreset
	} from './datetime.js';
	import {
		browserTimeZone,
		editableTimeZone,
		resolveDisplay,
		type DisplayOverrides
	} from './model.js';
	import { timeZoneLabel, timeZoneOptions as buildTimeZoneOptions } from './timezone.js';
	import { displayPreferences } from './preferences.svelte.js';
	import { loadUserDisplayOverrides, saveUserDisplayOverrides } from './user.js';

	let { account }: { account: number } = $props();

	const fieldClass = 'w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-base font-normal focus-visible:outline-2 focus-visible:outline-offset-2 app-focus-ring';
	const panelClass = 'space-y-5 rounded-lg border border-slate-200 bg-white p-4 sm:p-6';
	const primaryButton = 'rounded-md button-primary px-4 py-2 font-medium focus-visible:outline-2 focus-visible:outline-offset-2 app-focus-ring disabled:opacity-60';
	const secondaryButton = 'rounded-md border border-slate-300 bg-white px-4 py-2 focus-visible:outline-2 focus-visible:outline-offset-2 app-focus-ring disabled:opacity-60';

	let loading = $state(true);
	let saving = $state(false);
	let error = $state('');
	let notice = $state('');
	let loaded = $state<DisplayOverrides>({ version: 1 });
	let timeZone = $state('inherit');
	let dateChoice = $state<'inherit' | DatePreset | 'custom'>('inherit');
	let timeChoice = $state<'inherit' | TimePreset | 'custom'>('inherit');
	let datePattern = $state('dd-mmm-yyyy');
	let timePattern = $state('HH:mm');

	const timeZoneValues = $derived(buildTimeZoneOptions(
		timeZone === 'inherit' ? displayPreferences.timeZone : timeZone,
		browserTimeZone()
	));
	const current = $derived(buildOverrides());
	const dirty = $derived(JSON.stringify(current) !== JSON.stringify(loaded));
	const dateValidation = $derived(validateCustomDateFormat(datePattern));
	const timeValidation = $derived(validateCustomTimeFormat(timePattern));
	const dateError = $derived(dateChoice === 'custom' && !dateValidation.ok
		? patternMessage(dateValidation.error)
		: '');
	const timeError = $derived(timeChoice === 'custom' && !timeValidation.ok
		? patternMessage(timeValidation.error)
		: '');
	const effective = $derived(resolveDisplay(displayPreferences.settings, current, browserTimeZone()));
	const preview = $derived.by(() => {
		try {
			return previewDateTime(effective.timeZone, effective.dateFormat, effective.timeFormat, getLocale());
		} catch {
			return '—';
		}
	});

	onMount(async () => {
		await loadUserDisplayOverrides(account);
		hydrate(displayPreferences.overrides);
		loading = false;
	});

	function buildOverrides(): DisplayOverrides {
		const date: DateFormatSpec | null = dateChoice === 'inherit'
			? null
			: dateChoice === 'custom'
				? { kind: 'custom', pattern: datePattern.trim() }
				: { kind: 'preset', id: dateChoice };
		const time: TimeFormatSpec | null = timeChoice === 'inherit'
			? null
			: timeChoice === 'custom'
				? { kind: 'custom', pattern: timePattern.trim() }
				: { kind: 'preset', id: timeChoice };
		return {
			version: 1,
			time_zone: timeZone === 'inherit' ? null : timeZone,
			date_format: date,
			time_format: time
		};
	}

	function hydrate(overrides: DisplayOverrides) {
		loaded = cloneOverrides(overrides);
		timeZone = overrides.time_zone === undefined || overrides.time_zone === null
			? 'inherit'
			: editableTimeZone(overrides.time_zone);
		if (!overrides.date_format) {
			dateChoice = 'inherit';
			datePattern = 'dd-mmm-yyyy';
		} else if (overrides.date_format.kind === 'preset') {
			dateChoice = overrides.date_format.id;
			datePattern = 'dd-mmm-yyyy';
		} else {
			dateChoice = 'custom';
			datePattern = overrides.date_format.pattern;
		}
		if (!overrides.time_format) {
			timeChoice = 'inherit';
			timePattern = 'HH:mm';
		} else if (overrides.time_format.kind === 'preset') {
			const normalized = normalizeTimeFormat(overrides.time_format);
			timeChoice = normalized.kind === 'preset' ? normalized.id : 'custom';
			timePattern = 'HH:mm';
		} else {
			timeChoice = 'custom';
			timePattern = overrides.time_format.pattern;
		}
	}

	function normalizeTimeFormat(format: TimeFormatSpec): TimeFormatSpec {
		return format.kind === 'preset' && format.id === 'short'
			? { kind: 'preset', id: '24h' }
			: format;
	}

	function cloneOverrides(overrides: DisplayOverrides): DisplayOverrides {
		return {
			version: 1,
			time_zone: overrides.time_zone === undefined || overrides.time_zone === null
				? null
				: editableTimeZone(overrides.time_zone),
			date_format: overrides.date_format ? { ...overrides.date_format } : null,
			time_format: overrides.time_format ? { ...normalizeTimeFormat(overrides.time_format) } : null
		};
	}

	function markDirty() {
		notice = '';
		error = '';
	}

	function discard() {
		hydrate(loaded);
		notice = '';
		error = '';
	}

	async function save() {
		error = '';
		notice = '';
		if (dateError || timeError) {
			error = dateError || timeError;
			return;
		}
		saving = true;
		try {
			const result = await saveUserDisplayOverrides(account, current);
			loaded = cloneOverrides(current);
			notice = result === 'queued'
				? m['settings.display.queued']()
				: m['settings.display.saved']();
		} catch (cause) {
			console.error('Could not save display preferences', cause);
			error = m['settings.display.error']();
		} finally {
			saving = false;
		}
	}

	function patternMessage(value: string | undefined): string {
		switch (value) {
			case 'empty': return m['admin.general.pattern.empty']();
			case 'too_long': return m['admin.general.pattern.too_long']();
			case 'control_character': return m['admin.general.pattern.control_character']();
			case 'date_token': return m['admin.general.pattern.date_token']();
			case 'time_token': return m['admin.general.pattern.time_token']();
			case 'missing_token': return m['admin.general.pattern.missing_token']();
			default: return m['admin.general.pattern.invalid']();
		}
	}
</script>

<section class={panelClass} aria-labelledby="user-display-heading">
	<div class="space-y-1">
		<h2 id="user-display-heading" class="text-xl font-semibold">{m['settings.display.title']()}</h2>
		<p class="max-w-3xl text-sm text-slate-600">{m['settings.display.description']()}</p>
		<p class="max-w-3xl text-xs text-slate-500">{m['settings.display.hint']()}</p>
	</div>

	{#if loading}
		<p class="text-slate-600" role="status">{m['settings.display.loading']()}</p>
	{:else}
		{#if error}<p class="rounded-md border border-red-200 bg-red-50 p-3 text-sm text-red-800" role="alert">{error}</p>{/if}
		{#if notice}<p class="rounded-md border border-green-200 bg-green-50 p-3 text-sm text-green-800" role="status">{notice}</p>{/if}

		<div class="grid gap-5 sm:grid-cols-2">
			<label class="block space-y-2 text-sm font-medium" for="user-display-time-zone">
				<span>{m['settings.display.timezone']()}</span>
				<select id="user-display-time-zone" class={`w-full ${fieldClass}`} bind:value={timeZone} onchange={markDirty}>
					<option value="inherit">{m['settings.display.inherit']()}</option>
					{#each timeZoneValues as zone (zone)}
						<option value={zone}>{timeZoneLabel(zone)}</option>
					{/each}
				</select>
			</label>
		</div>

		<div class="grid gap-5 lg:grid-cols-2">
			<div class="space-y-3">
				<label class="block space-y-2 text-sm font-medium" for="user-display-date-format">
					<span>{m['settings.display.date_format']()}</span>
					<select id="user-display-date-format" class={`w-full ${fieldClass}`} bind:value={dateChoice} onchange={markDirty}>
						<option value="inherit">{m['settings.display.inherit']()}</option>
						{#each DATE_PRESETS as item (item)}
							<option value={item}>{datePresetExample(item)}</option>
						{/each}
						<option value="custom">{m['admin.general.format.custom']()}</option>
					</select>
				</label>
				{#if dateChoice === 'custom'}
					<label class="block space-y-2 text-sm font-medium" for="user-display-date-pattern">
						<span>{m['admin.general.format.pattern']()}</span>
						<input
							id="user-display-date-pattern"
							class={`w-full font-mono ${fieldClass}`}
							spellcheck="false"
							autocomplete="off"
							aria-invalid={Boolean(dateError)}
							aria-describedby={dateError ? 'user-display-date-error' : 'user-display-date-help'}
							bind:value={datePattern}
							oninput={markDirty}
						/>
					</label>
					{#if dateError}<p id="user-display-date-error" class="text-sm text-red-700" role="alert">{dateError}</p>{/if}
				{/if}
				<p id="user-display-date-help" class="text-xs text-slate-500">{m['admin.general.format.date_help']()}</p>
			</div>

			<div class="space-y-3">
				<label class="block space-y-2 text-sm font-medium" for="user-display-time-format">
					<span>{m['settings.display.time_format']()}</span>
					<select id="user-display-time-format" class={`w-full ${fieldClass}`} bind:value={timeChoice} onchange={markDirty}>
						<option value="inherit">{m['settings.display.inherit']()}</option>
						{#each TIME_PRESET_OPTIONS as item (item)}
							<option value={item}>{timePresetExample(item)}</option>
						{/each}
						<option value="custom">{m['admin.general.format.custom']()}</option>
					</select>
				</label>
				{#if timeChoice === 'custom'}
					<label class="block space-y-2 text-sm font-medium" for="user-display-time-pattern">
						<span>{m['admin.general.format.pattern']()}</span>
						<input
							id="user-display-time-pattern"
							class={`w-full font-mono ${fieldClass}`}
							spellcheck="false"
							autocomplete="off"
							aria-invalid={Boolean(timeError)}
							aria-describedby={timeError ? 'user-display-time-error' : 'user-display-time-help'}
							bind:value={timePattern}
							oninput={markDirty}
						/>
					</label>
					{#if timeError}<p id="user-display-time-error" class="text-sm text-red-700" role="alert">{timeError}</p>{/if}
				{/if}
				<p id="user-display-time-help" class="text-xs text-slate-500">{m['admin.general.format.time_help']()}</p>
			</div>
		</div>

		<div class="rounded-lg border border-slate-200 bg-slate-50 p-4">
			<h3 class="text-sm font-medium text-slate-700">{m['settings.display.preview']()}</h3>
			<p class="mt-1 text-2xl font-semibold tracking-tight">{preview}</p>
		</div>

		<div class="flex flex-wrap items-center gap-3">
			<button type="button" class={primaryButton} disabled={saving || !dirty} onclick={save}>
				{saving ? m['settings.display.saving']() : m['settings.display.save']()}
			</button>
			{#if dirty}
				<button type="button" class={secondaryButton} disabled={saving} onclick={discard}>{m['settings.display.discard']()}</button>
				<span class="text-sm text-amber-800" role="status">{m['settings.display.unsaved']()}</span>
			{/if}
		</div>
	{/if}
</section>
