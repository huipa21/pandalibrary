<script lang="ts">
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { errorBox, inputClass, panelClass, primaryButton, secondaryButton } from '#lib/admin/ui.js';
	import { saveDisplaySettings } from '#lib/display/api.js';
	import {
		DATE_PRESETS,
		TIME_PRESETS,
		previewDateTime,
		validateCustomDateFormat,
		validateCustomTimeFormat,
		type DateFormatSpec,
		type DatePreset,
		type TimeFormatSpec,
		type TimePreset
	} from '#lib/display/datetime.js';
	import {
		AUTO,
		DEFAULT_DISPLAY_SETTINGS,
		FORMAT_LOCALES,
		browserFormatLocale,
		browserLanguages,
		browserTimeZone,
		uiFallbackFormatLocale,
		type DisplaySettings,
		type FormatLocale,
		type FormatLocalePreference
	} from '#lib/display/model.js';
	import {
		displayPreferences,
		loadDisplaySettings,
		setDisplaySettings
	} from '#lib/display/preferences.svelte.js';

	type Status = 'loading' | 'ready' | 'error';

	const datePresetLabels: Record<DatePreset, () => string> = {
		iso: () => m['admin.general.format.date.iso'](),
		short: () => m['admin.general.format.date.short'](),
		medium: () => m['admin.general.format.date.medium'](),
		long: () => m['admin.general.format.date.long'](),
		full: () => m['admin.general.format.date.full']()
	};
	const timePresetLabels: Record<TimePreset, () => string> = {
		short: () => m['admin.general.format.time.short'](),
		'12h': () => m['admin.general.format.time.12h'](),
		'12h_seconds': () => m['admin.general.format.time.12h_seconds'](),
		'24h': () => m['admin.general.format.time.24h'](),
		'24h_seconds': () => m['admin.general.format.time.24h_seconds']()
	};
	const localeLabels: Record<FormatLocale, () => string> = {
		'en-US': () => m['admin.general.locale.en_us'](),
		'en-GB': () => m['admin.general.locale.en_gb'](),
		'zh-CN': () => m['admin.general.locale.zh_cn'](),
		'zh-TW': () => m['admin.general.locale.zh_tw']()
	};

	let status = $state<Status>('loading');
	let loadError = $state('');
	let saveError = $state('');
	let notice = $state('');
	let saving = $state(false);
	let loadedSettings = $state<DisplaySettings>(DEFAULT_DISPLAY_SETTINGS);
	let timeZone = $state<string>(AUTO);
	let formatLocale = $state<FormatLocalePreference>(AUTO);
	let datePreset = $state<DatePreset | 'custom'>('medium');
	let timePreset = $state<TimePreset | 'custom'>('short');
	let datePattern = $state('dd-mmm-yyyy');
	let timePattern = $state('HH:mm');

	const timeZoneOptions = $derived.by(() => {
		const values = new Set<string>([AUTO, browserTimeZone(), 'UTC', ...supportedTimeZones(), timeZone]);
		return [...values];
	});
	const current = $derived(buildSettings());
	const dateValidation = $derived(validateCustomDateFormat(datePattern));
	const timeValidation = $derived(validateCustomTimeFormat(timePattern));
	const dateError = $derived(datePreset === 'custom' && !dateValidation.ok
		? patternMessage(dateValidation.error)
		: '');
	const timeError = $derived(timePreset === 'custom' && !timeValidation.ok
		? patternMessage(timeValidation.error)
		: '');
	const dirty = $derived(JSON.stringify(current) !== JSON.stringify(loadedSettings));
	const preview = $derived.by(() => {
		const locale = formatLocale === AUTO
			? browserFormatLocale(browserLanguages(), uiFallbackFormatLocale(getLocale()))
			: formatLocale;
		const zone = timeZone === AUTO ? browserTimeZone() : timeZone;
		try {
			return previewDateTime(locale, zone, current.date_format, current.time_format);
		} catch {
			return '—';
		}
	});

	onMount(() => {
		void load();
	});

	async function load() {
		status = 'loading';
		loadError = '';
		saveError = '';
		notice = '';
		await loadDisplaySettings(true);
		if (displayPreferences.error) {
			loadError = m['admin.general.load_error']();
			status = 'error';
			return;
		}
		apply(displayPreferences.settings);
		status = 'ready';
	}

	function buildSettings(): DisplaySettings {
		const date: DateFormatSpec = datePreset === 'custom'
			? { kind: 'custom', pattern: datePattern.trim() }
			: { kind: 'preset', id: datePreset };
		const time: TimeFormatSpec = timePreset === 'custom'
			? { kind: 'custom', pattern: timePattern.trim() }
			: { kind: 'preset', id: timePreset };
		return {
			version: 1,
			time_zone: timeZone,
			format_locale: formatLocale,
			date_format: date,
			time_format: time
		};
	}

	function apply(settings: DisplaySettings) {
		loadedSettings = cloneSettings(settings);
		timeZone = settings.time_zone;
		formatLocale = settings.format_locale;
		if (settings.date_format.kind === 'preset') {
			datePreset = settings.date_format.id;
			datePattern = 'dd-mmm-yyyy';
		} else {
			datePreset = 'custom';
			datePattern = settings.date_format.pattern;
		}
		if (settings.time_format.kind === 'preset') {
			timePreset = settings.time_format.id;
			timePattern = 'HH:mm';
		} else {
			timePreset = 'custom';
			timePattern = settings.time_format.pattern;
		}
	}

	function cloneSettings(settings: DisplaySettings): DisplaySettings {
		return {
			...settings,
			date_format: { ...settings.date_format },
			time_format: { ...settings.time_format }
		};
	}

	function markDirty() {
		notice = '';
		saveError = '';
	}

	function discard() {
		apply(loadedSettings);
		notice = '';
		saveError = '';
	}

	async function save() {
		saveError = '';
		notice = '';
		if (dateError || timeError) {
			saveError = dateError || timeError;
			return;
		}
		saving = true;
		try {
			const saved = await saveDisplaySettings(current);
			setDisplaySettings(saved);
			apply(saved);
			notice = m['admin.general.saved']();
		} catch (cause) {
			console.error('Could not save display defaults', cause);
			saveError = m['admin.general.save_error']();
		} finally {
			saving = false;
		}
	}

	function patternMessage(error: string | undefined): string {
		switch (error) {
			case 'empty': return m['admin.general.pattern.empty']();
			case 'too_long': return m['admin.general.pattern.too_long']();
			case 'control_character': return m['admin.general.pattern.control_character']();
			case 'date_token': return m['admin.general.pattern.date_token']();
			case 'time_token': return m['admin.general.pattern.time_token']();
			case 'missing_token': return m['admin.general.pattern.missing_token']();
			default: return m['admin.general.pattern.invalid']();
		}
	}

	function supportedTimeZones(): string[] {
		const intl = Intl as typeof Intl & { supportedValuesOf?: (key: 'timeZone') => string[] };
		return intl.supportedValuesOf ? intl.supportedValuesOf('timeZone') : [];
	}
</script>

<svelte:head>
	<title>{m['admin.general.heading']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="space-y-6" aria-labelledby="general-heading">
	<div class="space-y-2">
		<h1 id="general-heading" class="text-3xl font-semibold tracking-tight">{m['admin.general.heading']()}</h1>
		<p class="max-w-3xl text-slate-600">{m['admin.general.description']()}</p>
	</div>

	{#if notice}<p class="rounded-md border border-green-200 bg-green-50 p-3 text-sm text-green-800" role="status">{notice}</p>{/if}
	{#if saveError}<p class={errorBox} role="alert">{saveError}</p>{/if}

	{#if status === 'loading'}
		<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['admin.general.loading']()}</p>
	{:else if status === 'error'}
		<div class={errorBox} role="alert">
			<p>{loadError}</p>
			<button type="button" class={`mt-3 ${secondaryButton}`} onclick={load}>{m['admin.general.retry']()}</button>
		</div>
	{:else}
		<section class={panelClass} aria-labelledby="time-format-heading">
			<div class="space-y-1">
				<h2 id="time-format-heading" class="text-xl font-semibold">{m['admin.general.time.title']()}</h2>
				<p class="max-w-3xl text-sm text-slate-600">{m['admin.general.time.description']()}</p>
			</div>

			<div class="grid gap-5 sm:grid-cols-2">
				<label class="block space-y-2 text-sm font-medium" for="display-time-zone">
					<span>{m['admin.general.time.timezone']()}</span>
					<select id="display-time-zone" class={`w-full ${inputClass}`} bind:value={timeZone} onchange={markDirty}>
						<option value={AUTO}>{m['admin.general.time.timezone_auto_zone']({ zone: browserTimeZone() })}</option>
						{#each timeZoneOptions as zone (zone)}
							{#if zone !== AUTO}<option value={zone}>{zone}</option>{/if}
						{/each}
					</select>
					<span class="block text-xs font-normal text-slate-500">{m['admin.general.time.timezone_hint']()}</span>
				</label>

				<label class="block space-y-2 text-sm font-medium" for="display-format-locale">
					<span>{m['admin.general.time.locale']()}</span>
					<select id="display-format-locale" class={`w-full ${inputClass}`} bind:value={formatLocale} onchange={markDirty}>
						<option value={AUTO}>{m['admin.general.time.locale_auto']()}</option>
						{#each FORMAT_LOCALES as locale (locale)}
							<option value={locale}>{localeLabels[locale]()}</option>
						{/each}
					</select>
					<span class="block text-xs font-normal text-slate-500">{m['admin.general.time.locale_hint']()}</span>
				</label>
			</div>

			<div class="grid gap-5 lg:grid-cols-2">
				<div class="space-y-3">
					<label class="block space-y-2 text-sm font-medium" for="display-date-format">
						<span>{m['admin.general.time.date_format']()}</span>
						<select id="display-date-format" class={`w-full ${inputClass}`} bind:value={datePreset} onchange={markDirty}>
							{#each DATE_PRESETS as preset (preset)}
								<option value={preset}>{datePresetLabels[preset]()}</option>
							{/each}
							<option value="custom">{m['admin.general.format.custom']()}</option>
						</select>
					</label>
					{#if datePreset === 'custom'}
						<label class="block space-y-2 text-sm font-medium" for="display-date-pattern">
							<span>{m['admin.general.format.pattern']()}</span>
							<input
								id="display-date-pattern"
								class={`w-full font-mono ${inputClass}`}
								spellcheck="false"
								autocomplete="off"
								aria-invalid={Boolean(dateError)}
								aria-describedby={dateError ? 'display-date-pattern-error' : 'display-date-help'}
								bind:value={datePattern}
								oninput={markDirty}
							/>
						</label>
						{#if dateError}<p id="display-date-pattern-error" class="text-sm text-red-700" role="alert">{dateError}</p>{/if}
					{/if}
					<p id="display-date-help" class="text-xs text-slate-500">{m['admin.general.format.date_help']()}</p>
				</div>

				<div class="space-y-3">
					<label class="block space-y-2 text-sm font-medium" for="display-time-format">
						<span>{m['admin.general.time.time_format']()}</span>
						<select id="display-time-format" class={`w-full ${inputClass}`} bind:value={timePreset} onchange={markDirty}>
							{#each TIME_PRESETS as preset (preset)}
								<option value={preset}>{timePresetLabels[preset]()}</option>
							{/each}
							<option value="custom">{m['admin.general.format.custom']()}</option>
						</select>
					</label>
					{#if timePreset === 'custom'}
						<label class="block space-y-2 text-sm font-medium" for="display-time-pattern">
							<span>{m['admin.general.format.pattern']()}</span>
							<input
								id="display-time-pattern"
								class={`w-full font-mono ${inputClass}`}
								spellcheck="false"
								autocomplete="off"
								aria-invalid={Boolean(timeError)}
								aria-describedby={timeError ? 'display-time-pattern-error' : 'display-time-help'}
								bind:value={timePattern}
								oninput={markDirty}
							/>
						</label>
						{#if timeError}<p id="display-time-pattern-error" class="text-sm text-red-700" role="alert">{timeError}</p>{/if}
					{/if}
					<p id="display-time-help" class="text-xs text-slate-500">{m['admin.general.format.time_help']()}</p>
				</div>
			</div>

			<div class="rounded-lg border border-slate-200 bg-slate-50 p-4">
				<h3 class="text-sm font-medium text-slate-700">{m['admin.general.format.preview']()}</h3>
				<p class="mt-1 text-2xl font-semibold tracking-tight">{preview}</p>
				<p class="mt-2 text-xs text-slate-500">{m['admin.general.format.help']()}</p>
			</div>

			<p class="text-sm text-slate-600">{m['admin.general.time.scope_hint']()}</p>

			<div class="flex flex-wrap items-center gap-3">
				<button type="button" class={primaryButton} disabled={saving || !dirty} onclick={save}>
					{saving ? m['admin.general.saving']() : m['admin.general.save']()}
				</button>
				{#if dirty}
					<button type="button" class={secondaryButton} disabled={saving} onclick={discard}>{m['admin.general.discard']()}</button>
					<span class="text-sm text-amber-800" role="status">{m['admin.general.unsaved']()}</span>
				{/if}
			</div>
		</section>
	{/if}
</section>
