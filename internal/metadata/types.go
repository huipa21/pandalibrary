package metadata

import (
	"context"
	"errors"
	"time"

	"pandalibrary/internal/catalog"
)

var (
	ErrInvalid  = errors.New("invalid metadata request")
	ErrNotFound = errors.New("metadata candidate not found")
	ErrConflict = errors.New("metadata candidate is no longer available")
	ErrExists   = errors.New("metadata provider is already configured")
)

// Provider searches for normalized book records and retrieves a record by reference.
type Provider interface {
	Name() string
	Search(context.Context, Query) ([]Candidate, error)
	Get(context.Context, string) (*Candidate, error)
}

// Query is either an ISBN or a title with an optional first author and language.
// Providers optionally restricts the lookup to the named enabled providers.
type Query struct {
	ISBN      string   `json:"isbn,omitempty"`
	Title     string   `json:"title,omitempty"`
	Author    string   `json:"author,omitempty"`
	Language  string   `json:"language,omitempty"`
	Providers []string `json:"providers,omitempty"`
}

// Person is a contributor and their catalog role.
type Person struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

// Series is a series name with an optional position and total number of books.
type Series struct {
	Name  string   `json:"name"`
	Index *float64 `json:"index"`
	Total *int64   `json:"total"`
}

// Identifier is a recognized bibliographic identifier.
type Identifier struct {
	Scheme string `json:"scheme"`
	Value  string `json:"value"`
}

// Candidate is a provider record in the common metadata representation.
type Candidate struct {
	Provider      string   `json:"provider"`
	Reference     string   `json:"reference"`
	Title         string   `json:"title"`
	Subtitle      *string  `json:"subtitle"`
	OriginalTitle *string  `json:"original_title"`
	Authors       []Person `json:"authors"`
	Description   *string  `json:"description"`
	Publisher     *string  `json:"publisher"`
	PublishedDate *string  `json:"published_date"`
	Language      *string  `json:"language"`
	PageCount     *int64   `json:"page_count"`
	Series        *Series  `json:"series"`
	Tags          []string `json:"tags"`
	Genres        []string `json:"genres"`
	Moods         []string `json:"moods"`
	AgeRating     *int64   `json:"age_rating"`
	ContentRating *string  `json:"content_rating"`
	// Rating is the provider's community rating normalized to 0–5.
	Rating      *float64     `json:"rating"`
	RatingCount *int64       `json:"rating_count"`
	Identifiers []Identifier `json:"identifiers"`
	CoverURL    *string      `json:"cover_url"`
}

// ProviderSettings omits the write-only token.
type ProviderSettings struct {
	Provider  string    `json:"provider"`
	Enabled   bool      `json:"enabled"`
	Priority  int64     `json:"priority"`
	BaseURL   *string   `json:"base_url"`
	HasToken  bool      `json:"has_token"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ProviderPatch distinguishes absent properties from explicit nulls.
type ProviderPatch struct {
	Enabled  catalog.Optional[bool]   `json:"enabled"`
	Priority catalog.Optional[int64]  `json:"priority"`
	BaseURL  catalog.Optional[string] `json:"base_url"`
	APIToken catalog.Optional[string] `json:"api_token"`
}

// ProviderCreate adds a builtin provider back to the configuration.
// Omitted fields start from the builtin defaults: disabled, default priority, no token.
type ProviderCreate struct {
	Provider string  `json:"provider"`
	Enabled  bool    `json:"enabled"`
	Priority *int64  `json:"priority"`
	BaseURL  *string `json:"base_url"`
	APIToken *string `json:"api_token"`
}

// ProviderCatalogEntry is a builtin provider an administrator can add.
type ProviderCatalogEntry struct {
	Provider        string `json:"provider"`
	DefaultPriority int64  `json:"default_priority"`
}

// LookupError is a sanitized failure for one provider.
type LookupError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ProviderResult retains successes when other providers fail.
type ProviderResult struct {
	Provider   string       `json:"provider"`
	Candidates []Candidate  `json:"candidates"`
	Error      *LookupError `json:"error"`
}

// Selection identifies the cached candidate whose value is chosen for a field.
type Selection struct {
	Provider  string `json:"provider"`
	Reference string `json:"reference"`
}

// ApplyRequest chooses cached provider fields and optionally edits other fields manually.
type ApplyRequest struct {
	RequestKey string               `json:"request_key"`
	Fields     map[string]Selection `json:"fields"`
	Patch      catalog.BookPatch    `json:"patch,omitempty"`
	Mode       ApplyMode            `json:"mode,omitempty"`
	Reference  *Selection           `json:"reference,omitempty"`
}

// LookupResponse binds subsequent selections to this book's cached lookup.
type LookupResponse struct {
	RequestKey string           `json:"request_key"`
	Query      Query            `json:"query"`
	Providers  []ProviderResult `json:"providers"`
}

// CoverRequest identifies a cover without accepting a caller-supplied URL.
type CoverRequest struct {
	RequestKey string `json:"request_key"`
	Selection
}

// MetadataSettings holds administrator-tunable lookup and cover behaviour.
type MetadataSettings struct {
	Version        int                 `json:"version"`
	AutoComplete   bool                `json:"auto_complete"`
	PrefetchCover  bool                `json:"prefetch_cover"`
	Proxy          string              `json:"proxy"`
	CoverUserAgent string              `json:"cover_user_agent"`
	CoverReferer   string              `json:"cover_referer"`
	CoverHosts     map[string][]string `json:"cover_hosts"`
}

// MetadataSettingsKey identifies the metadata settings row in the settings store.
const MetadataSettingsKey = "metadata.settings.v1"

// DefaultMetadataSettings returns the initial, safe configuration.
func DefaultMetadataSettings() MetadataSettings {
	return MetadataSettings{
		Version:        1,
		AutoComplete:   false,
		PrefetchCover:  true,
		Proxy:          "",
		CoverUserAgent: "",
		CoverReferer:   "",
		CoverHosts:     map[string][]string{},
	}
}

// ApplyMode selects how an ApplyRequest expands into per-field selections.
type ApplyMode string

const (
	ApplyModeFields    ApplyMode = "fields"
	ApplyModeReference ApplyMode = "reference"
)

// probeISBN is a stable, well-known ISBN used for provider reachability checks.
const probeISBN = "9787536692930"

// StageResult is the outcome of one provider check stage.
type StageResult struct {
	OK    bool   `json:"ok"`
	Code  string `json:"code"`
	RTTMs int64  `json:"rtt_ms"`
}

// SourceCheck is the reachability report for a single provider.
type SourceCheck struct {
	Provider            string      `json:"provider"`
	Network             StageResult `json:"network"`
	Lookup              StageResult `json:"lookup"`
	Cover               StageResult `json:"cover"`
	Recommended         bool        `json:"recommended"`
	RecommendedPriority int64       `json:"recommended_priority"`
	ErrorCode           string      `json:"error_code"`
}

// CheckReport is the aggregate result of a provider reachability check.
type CheckReport struct {
	Providers    []SourceCheck `json:"providers"`
	GeneratedAt  int64         `json:"generated_at"`
	SettingsHash string        `json:"settings_hash"`
}
