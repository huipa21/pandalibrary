// Package dictionary answers selection lookups between English, Simplified Chinese
// and Japanese through an administrator-configured online dictionary API.
package dictionary

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"pandalibrary/internal/catalog"
)

// Lang is a supported dictionary language. Chinese is always Simplified Chinese.
type Lang string

const (
	English  Lang = "en"
	Chinese  Lang = "zh"
	Japanese Lang = "ja"
)

// Languages lists every supported language in display order.
var Languages = []Lang{English, Chinese, Japanese}

// ParseLang accepts only the supported language codes.
func ParseLang(value string) (Lang, bool) {
	switch Lang(value) {
	case English, Chinese, Japanese:
		return Lang(value), true
	}
	return "", false
}

const (
	MaxQueryRunes = 64
	DefaultLimit  = 20
	MaxLimit      = 50
)

// ErrInvalid marks a rejected lookup request; its message is safe to show to clients.
var ErrInvalid = errors.New("invalid dictionary request")

// ErrUnavailable marks a failed call to the online dictionary API.
var ErrUnavailable = errors.New("dictionary API is unavailable")

// ErrNotConfigured marks a lookup or test for which no enabled, usable provider exists.
var ErrNotConfigured = errors.New("dictionary API is not configured")

// ErrNotFound marks an unknown provider ID.
var ErrNotFound = errors.New("dictionary provider not found")

// ErrExists marks a built-in provider that is already configured.
var ErrExists = errors.New("dictionary provider is already configured")

// MatchKind explains how a lookup reached an entry.
type MatchKind string

const (
	// MatchExact matches the headword, a reading or a script variant of it.
	MatchExact MatchKind = "exact"
	// MatchLemma matches after reducing an inflected form to its dictionary form.
	MatchLemma MatchKind = "lemma"
	// MatchPrefix matches the longest dictionary word at the start of the selection.
	MatchPrefix MatchKind = "prefix"
)

// Query is one lookup request.
type Query struct {
	Text  string
	From  Lang
	To    Lang
	Limit int
}

// Entry is one dictionary entry in a lookup result.
type Entry struct {
	From              Lang      `json:"from,omitempty"`
	To                Lang      `json:"to,omitempty"`
	Source            string    `json:"source"`
	SourceName        string    `json:"sourceName"`
	Headword          string    `json:"headword"`
	Reading           string    `json:"reading,omitempty"`
	PartOfSpeech      string    `json:"partOfSpeech,omitempty"`
	Definitions       []string  `json:"definitions"`
	HiddenDefinitions []string  `json:"hiddenDefinitions,omitempty"`
	AudioURL          string    `json:"audioUrl,omitempty"` // https pronunciation recording
	Match             MatchKind `json:"match"`
}

// Result is the response to one lookup.
type Result struct {
	Query   string  `json:"query"`
	Term    string  `json:"term"`
	From    Lang    `json:"from"`
	To      Lang    `json:"to"`
	Entries []Entry `json:"entries"`
}

// Direction is an available lookup direction and the sources that serve it.
type Direction struct {
	From    Lang     `json:"from"`
	To      Lang     `json:"to"`
	Sources []string `json:"sources"`
}

// SourceTimestamp is the import time reported by a dictionary source. It accepts
// RFC3339 strings (the documented protocol) and Unix milliseconds for older servers.
type SourceTimestamp struct {
	time.Time
}

// MarshalJSON writes the documented RFC3339 form, or null for an unknown time.
func (t SourceTimestamp) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(t.UTC())
}

// UnmarshalJSON accepts an RFC3339 string, Unix milliseconds, or null.
func (t *SourceTimestamp) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		t.Time = time.Time{}
		return nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		parsed, err := time.Parse(time.RFC3339Nano, text)
		if err != nil {
			return fmt.Errorf("importedAt is not an RFC3339 timestamp: %w", err)
		}
		t.Time = parsed.UTC()
		return nil
	}
	var millis int64
	if err := json.Unmarshal(data, &millis); err == nil {
		t.Time = time.UnixMilli(millis).UTC()
		return nil
	}
	return errors.New("importedAt must be an RFC3339 timestamp or Unix milliseconds")
}

// SourceInfo describes one dictionary source reported by the online API.
type SourceInfo struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	License    string          `json:"license"`
	URL        string          `json:"url"`
	Entries    int64           `json:"entries"`
	ImportedAt SourceTimestamp `json:"importedAt"`
}

// Status lists available directions and sources.
type Status struct {
	Directions []Direction  `json:"directions"`
	Sources    []SourceInfo `json:"sources"`
}

// Provider kinds stored in dictionary_providers.kind.
const (
	KindMWCollegiate = "mw-collegiate"
	KindMWThesaurus  = "mw-thesaurus"
	// KindCustom speaks PandaLibrary's own JSON protocol: GET {base}/status and GET {base}/lookup.
	KindCustom = "custom"
)

// Preset is a built-in provider that only needs an API key.
type Preset struct {
	Kind            string
	Name            string
	SignupURL       string
	DefaultPriority int64
	Directions      []Direction // Sources holds the entry source ID the preset reports
	RequestBase     string      // the word and ?key= are appended
}

// Presets are seeded by migration but can be removed and added back from the catalog.
// Both serve English → English.
var Presets = []Preset{
	{
		Kind: KindMWCollegiate, Name: "Merriam-Webster's Collegiate Dictionary", SignupURL: "https://dictionaryapi.com/register/index",
		DefaultPriority: 10,
		Directions:      []Direction{{From: English, To: English, Sources: []string{KindMWCollegiate}}},
		RequestBase:     "https://www.dictionaryapi.com/api/v3/references/collegiate/json/",
	},
	{
		Kind: KindMWThesaurus, Name: "Merriam-Webster's Collegiate Thesaurus", SignupURL: "https://dictionaryapi.com/register/index",
		DefaultPriority: 20,
		Directions:      []Direction{{From: English, To: English, Sources: []string{KindMWThesaurus}}},
		RequestBase:     "https://www.dictionaryapi.com/api/v3/references/thesaurus/json/",
	},
}

// PresetByKind returns the preset for kind.
func PresetByKind(kind string) (Preset, bool) {
	for _, preset := range Presets {
		if preset.Kind == kind {
			return preset, true
		}
	}
	return Preset{}, false
}

// ProviderCatalogEntry is a code-supported provider an administrator can add.
type ProviderCatalogEntry struct {
	Kind            string      `json:"kind"`
	Name            string      `json:"name"`
	DefaultPriority int64       `json:"default_priority"`
	Preset          bool        `json:"preset"`
	Advanced        bool        `json:"advanced"`
	SignupURL       string      `json:"signup_url,omitempty"`
	RequiresAPIKey  bool        `json:"requires_api_key"`
	SupportsBaseURL bool        `json:"supports_base_url"`
	Directions      []Direction `json:"directions"`
}

// Provider is the administrator view of one online dictionary; the API key is write-only.
type Provider struct {
	ID        int64   `json:"id"`
	Kind      string  `json:"kind"`
	Name      string  `json:"name"`
	Preset    bool    `json:"preset"`
	SignupURL string  `json:"signup_url,omitempty"`
	BaseURL   *string `json:"base_url"`
	HasAPIKey bool    `json:"has_api_key"`
	Enabled   bool    `json:"enabled"`
	// Verified is set only after a successful status and lookup test.
	Verified   bool        `json:"verified"`
	Priority   int64       `json:"priority"`
	Directions []Direction `json:"directions"`
	// CachedWords is the number of successful lookup responses stored for this provider.
	CachedWords int64     `json:"cached_words"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Providers is the administrator overview of configured providers, the addable catalog
// and the lookup cache.
type Providers struct {
	Providers    []Provider             `json:"providers"`
	Catalog      []ProviderCatalogEntry `json:"catalog"`
	CacheEntries int64                  `json:"cache_entries"`
}

// ProviderInput adds a catalog provider. Custom providers also require Name and BaseURL.
type ProviderInput struct {
	Kind     string  `json:"kind"`
	Name     string  `json:"name"`
	BaseURL  string  `json:"base_url"`
	APIKey   *string `json:"api_key"`
	Priority *int64  `json:"priority"`
}

// ProviderPatch distinguishes absent properties from explicit nulls, which clear a value.
// Changing a key or custom address disables the provider until it is tested again.
type ProviderPatch struct {
	Name     catalog.Optional[string] `json:"name"`
	BaseURL  catalog.Optional[string] `json:"base_url"`
	APIKey   catalog.Optional[string] `json:"api_key"`
	Enabled  catalog.Optional[bool]   `json:"enabled"`
	Priority catalog.Optional[int64]  `json:"priority"`
}
