<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale, type Locale } from '#lib/paraglide/runtime.js';
	import type { LanguageMode } from '#lib/shell/locale-preference.js';
	import {
		DATE_PRESETS,
		DEFAULT_DATE_FORMAT,
		DEFAULT_TIME_FORMAT,
		TIME_PRESET_OPTIONS,
		datePresetExample,
		timePresetExample,
		type DatePreset,
		type TimePreset
	} from '#lib/display/datetime.js';
	import {
		editableTimeZone,
		type DisplayOverrides
	} from '#lib/display/model.js';
	import {
		displayPreferences,
		previewDisplay
	} from '#lib/display/preferences.svelte.js';
	import {
		loadUserDisplayOverrides,
		saveUserDisplayOverrides
	} from '#lib/display/user.js';
	import { timeZoneOffset, timeZoneOptions } from '#lib/display/timezone.js';
	import SearchableSelect from './SearchableSelect.svelte';

	interface Props {
		account: number;
		mode: LanguageMode;
		onlocale: (locale: Locale) => void | Promise<void>;
		onsystem: () => void | Promise<void>;
	}

	let { account, mode, onlocale, onsystem }: Props = $props();

	const defaults = {
		timeZone: editableTimeZone(null),
		date: DEFAULT_DATE_FORMAT.kind === 'preset' ? DEFAULT_DATE_FORMAT.id : ('iso' as DatePreset),
		time: DEFAULT_TIME_FORMAT.kind === 'preset' ? DEFAULT_TIME_FORMAT.id : ('24h_seconds' as TimePreset)
	};
	let timeZone = $state(defaults.timeZone);
	let datePreset = $state<DatePreset>(defaults.date);
	let timePreset = $state<TimePreset>(defaults.time);
	let language = $state<string>(untrack(() => mode === 'system' ? 'system' : getLocale()));
	$effect(() => {
		language = mode === 'system' ? 'system' : getLocale();
	});
	let saved = $state({ ...defaults });
	let loading = $state(true);
	let busy = $state(false);
	let error = $state('');
	let notice = $state('');
	let zoneChoices = $state(timeZoneOptions(defaults.timeZone, defaults.timeZone));
	const dirty = $derived(timeZone !== saved.timeZone || datePreset !== saved.date || timePreset !== saved.time);

	const dateOptions = DATE_PRESETS.map((id) => ({ id, label: datePresetExample(id) }));
	const timeOptions = TIME_PRESET_OPTIONS.map((id) => ({ id, label: timePresetExample(id) }));
	const languageOptions = $derived([
		{ value: 'system', label: m['common.language_system']() },
		{ value: 'en', label: m['common.language_english']() },
		{ value: 'zh', label: m['common.language_chinese']() }
	]);
	const zoneOptions = $derived(zoneChoices.map((zone) => ({
		value: zone,
		label: zone,
		hint: `UTC${timeZoneOffset(zone)}`
	})));

	const preview = $derived(previewDisplay({
		locale: getLocale(),
		timeZone,
		date: { kind: 'preset', id: datePreset },
		time: { kind: 'preset', id: timePreset }
	}));

	onMount(async () => {
		await loadUserDisplayOverrides(account);
		const overrides = displayPreferences.overrides;
		timeZone = editableTimeZone(overrides.time_zone);
		datePreset = presetDate(overrides) ?? defaults.date;
		timePreset = presetTime(overrides) ?? defaults.time;
		zoneChoices = timeZoneOptions(timeZone, editableTimeZone(null));
		saved = { timeZone, date: datePreset, time: timePreset };
		loading = false;
	});

	function presetDate(overrides: DisplayOverrides): DatePreset | null {
		const date = overrides.date_format;
		return date?.kind === 'preset' && DATE_PRESETS.includes(date.id) ? date.id : null;
	}

	function presetTime(overrides: DisplayOverrides): TimePreset | null {
		const time = overrides.time_format;
		if (time?.kind !== 'preset') return null;
		return (TIME_PRESET_OPTIONS as readonly string[]).includes(time.id) ? (time.id as TimePreset) : null;
	}

	async function changeLanguage(value: string) {
		error = '';
		if (value === 'system') {
			language = 'system';
			try {
				await onsystem();
			} catch {
				error = m['settings.datetime.language_error']();
			}
			return;
		}
		const next: Locale = value === 'zh' ? 'zh' : 'en';
		language = next;
		try {
			await onlocale(next);
		} catch {
			error = m['settings.datetime.language_error']();
		}
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();
		if (!dirty) return;
		error = '';
		notice = '';
		busy = true;
		try {
			const result = await saveUserDisplayOverrides(account, {
				version: 1,
				time_zone: timeZone,
				date_format: { kind: 'preset', id: datePreset },
				time_format: { kind: 'preset', id: timePreset }
			});
			saved = { timeZone, date: datePreset, time: timePreset };
			notice = result === 'queued' ? m['settings.display.queued']() : m['settings.display.saved']();
		} catch {
			error = m['settings.display.error']();
		} finally {
			busy = false;
		}
	}

	function restore() {
		timeZone = saved.timeZone;
		datePreset = saved.date;
		timePreset = saved.time;
		notice = '';
		error = '';
	}
</script>

<section class="space-y-6">
	<p class="text-sm text-slate-600">{m['settings.datetime.description']()}</p>
	{#if error}<p class="rounded-md border border-red-200 bg-red-50 p-3 text-red-800" role="alert">{error}</p>{/if}
	{#if notice}<p class="rounded-md border border-green-200 bg-green-50 p-3 text-green-800" role="status">{notice}</p>{/if}
	{#if loading}
		<p class="text-sm text-slate-600">{m['settings.display.loading']()}</p>
	{:else}
		<form class="space-y-5" onsubmit={save}>
			<div class="grid gap-4 sm:grid-cols-2">
				<SearchableSelect
					id="settings-timezone"
					label={m['settings.display.timezone']()}
					value={timeZone}
					options={zoneOptions}
					onchange={(value) => (timeZone = value)}
					disabled={busy}
				/>
				<SearchableSelect
					id="settings-language"
					label={m['auth.profile.locale']()}
					value={language}
					options={languageOptions}
					onchange={changeLanguage}
					disabled={busy}
				/>
			</div>
			<div class="grid gap-4 sm:grid-cols-2">
				<label class="block space-y-2 text-sm font-medium" for="settings-date-format">
					<span>{m['settings.display.date_format']()}</span>
					<select id="settings-date-format" class="w-full rounded-md border border-slate-300 bg-white px-3 py-2"
						bind:value={datePreset} disabled={busy}>
						{#each dateOptions as option (option.id)}
							<option value={option.id}>{option.label}</option>
						{/each}
					</select>
				</label>
				<label class="block space-y-2 text-sm font-medium" for="settings-time-format">
					<span>{m['settings.display.time_format']()}</span>
					<select id="settings-time-format" class="w-full rounded-md border border-slate-300 bg-white px-3 py-2"
						bind:value={timePreset} disabled={busy}>
						{#each timeOptions as option (option.id)}
							<option value={option.id}>{option.label}</option>
						{/each}
					</select>
				</label>
			</div>
			<div class="rounded-md border border-slate-200 bg-slate-50 p-4">
				<p class="text-sm font-medium text-slate-700">{m['settings.display.preview']()}</p>
				<p class="mt-1 text-xl font-semibold">{preview.dateTime}</p>
				<p class="mt-1 text-sm text-slate-600">{preview.date} · {preview.time}</p>
			</div>
			<div class="flex flex-wrap gap-2">
				<button class="button-primary rounded-md px-4 py-2 font-medium disabled:opacity-60" disabled={busy || !dirty}>
					{m['settings.save']()}
				</button>
				<button type="button" class="button-secondary rounded-md border border-slate-300 px-4 py-2 font-medium disabled:opacity-60"
					disabled={busy || !dirty} onclick={restore}>{m['settings.restore']()}</button>
			</div>
		</form>
	{/if}
</section>
