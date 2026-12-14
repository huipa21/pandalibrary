package catalog

import (
	"bytes"
	"encoding/json"
	"time"
)

// Viewer is the trusted identity used to evaluate catalog visibility.
type Viewer struct {
	UserID               int64
	IsAdmin              bool
	PrivateShelfUnlocked bool
}

// PageOptions specifies a bounded keyset page.
type PageOptions struct {
	Limit  int
	Cursor string
}

// Page is the JSON list envelope. Items is an array and NextCursor is null at the end.
type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

// Library is an accessible library with its viewer-visible book count and UTC timestamps.
// An empty Icon selects the client's fallback.
type Library struct {
	VisibleBookCount int64     `json:"visible_book_count"`
	ID               int64     `json:"id"`
	Name             string    `json:"name"`
	Slug             string    `json:"slug"`
	Icon             string    `json:"icon"`
	Kind             string    `json:"kind"`
	Personal         bool      `json:"personal"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// Capabilities is the viewer's effective catalog capabilities for the shell.
type Capabilities struct {
	CanUploadPublic      bool   `json:"can_upload_public"`
	PersonalLibraryID    *int64 `json:"personal_library_id"`
	PrivateShelfUnlocked bool   `json:"private_shelf_unlocked"`
}

// Author is a book's ordered author or contributor.
type Author struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	Position int64  `json:"position"`
}

// Series is a book's series; Index is null when no decimal position is known.
type Series struct {
	ID    int64    `json:"id"`
	Name  string   `json:"name"`
	Index *float64 `json:"index"`
	Total *int64   `json:"total"`
}

// Tag is a catalog tag.
type Tag struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Identifier is a bibliographic identifier.
type Identifier struct {
	Scheme string `json:"scheme"`
	Value  string `json:"value"`
}

// BookFile is the public representation of a stored book format. OriginalFilename
// is always a base name without directories; CreatedAt is the UTC added time.
// BlankPageCount is null for formats that are not scanned (everything but PDF)
// and for PDFs imported before the blank-page check existed.
type BookFile struct {
	ID               int64     `json:"id"`
	Format           string    `json:"format"`
	SizeBytes        int64     `json:"size_bytes"`
	DownloadURL      string    `json:"download_url"`
	OriginalFilename string    `json:"original_filename"`
	CreatedAt        time.Time `json:"created_at"`
	IsDefault        bool      `json:"is_default"`
	BlankPageCount   *int64    `json:"blank_page_count"`
}

// FieldSource describes provenance. SourceRef and ChosenBy may be null.
type FieldSource struct {
	Field     string    `json:"field"`
	Source    string    `json:"source"`
	SourceRef *string   `json:"source_ref"`
	ChosenBy  *int64    `json:"chosen_by"`
	ChosenAt  time.Time `json:"chosen_at"`
}

// Book is the representation shared by lists and details. Subtitle, OriginalTitle,
// Description, Language, Publisher, PublishedDate, PageCount, CoverURL, CoverSource,
// and Series may be null; association and field-source collections are always arrays.
type Book struct {
	ID                  int64  `json:"id"`
	OwnerID             *int64 `json:"owner_id"`
	Visibility          string `json:"visibility"`
	CanManageVisibility bool   `json:"can_manage_visibility"`
	CanEdit             bool   `json:"can_edit"`
	CanDelete           bool   `json:"can_delete"`
	CanCopy             bool   `json:"can_copy"`
	CanHide             bool   `json:"can_hide"`
	// Unavailable means the book is archived or purged: metadata is readable, content is not.
	Unavailable   bool             `json:"unavailable,omitempty"`
	Hidden        bool             `json:"hidden"`
	LibraryID     int64            `json:"library_id"`
	Title         string           `json:"title"`
	SortTitle     string           `json:"sort_title"`
	Subtitle      *string          `json:"subtitle"`
	OriginalTitle *string          `json:"original_title"`
	Description   *string          `json:"description"`
	Language      *string          `json:"language"`
	Publisher     *string          `json:"publisher"`
	PublishedDate *string          `json:"published_date"`
	PageCount     *int64           `json:"page_count"`
	CoverURL      *string          `json:"cover_url"`
	CoverSource   *string          `json:"cover_source"`
	Authors       []Author         `json:"authors"`
	Series        *Series          `json:"series"`
	Tags          []Tag            `json:"tags"`
	Genres        []string         `json:"genres"`
	Moods         []string         `json:"moods"`
	AgeRating     *int64           `json:"age_rating"`
	ContentRating *string          `json:"content_rating"`
	Ratings       []ProviderRating `json:"ratings"`
	Identifiers   []Identifier     `json:"identifiers"`
	Files         []BookFile       `json:"files"`
	FieldSources  []FieldSource    `json:"field_sources"`
	CreatedAt     time.Time        `json:"created_at"`
	UpdatedAt     time.Time        `json:"updated_at"`
}

// Entity is an author, series, or tag with a viewer-filtered book count.
// Description is omitted when it is absent.
type Entity struct {
	ID               int64   `json:"id"`
	Name             string  `json:"name"`
	Description      *string `json:"description,omitempty"`
	VisibleBookCount int64   `json:"visible_book_count"`
}

// HiddenBook is one of the viewer's own hidden books and when it was hidden.
type HiddenBook struct {
	Book
	HiddenAt time.Time `json:"hidden_at"`
}

// BookFilters controls catalog book browsing.
type BookFilters struct {
	LibraryID int64
	AuthorID  int64
	SeriesID  int64
	TagID     int64
	Sort      string
	// ReadingStatuses restricts books to these viewer-private statuses. It is
	// normalized to the canonical order and deduplicated before use.
	ReadingStatuses []string
	// IncludeHidden includes the viewer's hidden rows. It is only honored for
	// the viewer's own personal library while the private shelf is unlocked.
	IncludeHidden bool
}

// readingStatusOrder is the single source of truth for the reader's statuses in
// canonical (display and validation) order.
var readingStatusOrder = []string{
	"unread", "want_to_read", "reading", "on_hold",
	"rereading", "finished", "skimmed", "abandoned",
}

// ReadingStatusAllowed reports whether value is one of the eight stored statuses.
func ReadingStatusAllowed(value string) bool {
	for _, status := range readingStatusOrder {
		if status == value {
			return true
		}
	}
	return false
}

// Optional distinguishes an absent PATCH field from an explicit null.
type Optional[T any] struct {
	Set   bool
	Value *T
}

// UnmarshalJSON records explicit nulls and rejects unknown nested object fields.
func (o *Optional[T]) UnmarshalJSON(data []byte) error {
	o.Set = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		o.Value = nil
		return nil
	}
	var value T
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	o.Value = &value
	return nil
}

// LibraryPatch describes partial library updates. Icon cannot be null; an empty
// string clears it, while omission preserves the stored selection.
type LibraryPatch struct {
	Name Optional[string] `json:"name"`
	Slug Optional[string] `json:"slug"`
	Icon Optional[string] `json:"icon"`
}

// AuthorInput describes a contributor in a book metadata update.
type AuthorInput struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

// SeriesInput describes a book's series and nullable decimal position.
type SeriesInput struct {
	Name  string   `json:"name"`
	Index *float64 `json:"index"`
	Total *int64   `json:"total"`
}

// BookPatch describes the supported partial book metadata update.
type BookPatch struct {
	LibraryID     Optional[int64]            `json:"library_id"`
	Title         Optional[string]           `json:"title"`
	Subtitle      Optional[string]           `json:"subtitle"`
	OriginalTitle Optional[string]           `json:"original_title"`
	Description   Optional[string]           `json:"description"`
	Language      Optional[string]           `json:"language"`
	Publisher     Optional[string]           `json:"publisher"`
	PublishedDate Optional[string]           `json:"published_date"`
	PageCount     Optional[int64]            `json:"page_count"`
	Series        Optional[SeriesInput]      `json:"series"`
	Authors       Optional[[]AuthorInput]    `json:"authors"`
	Tags          Optional[[]string]         `json:"tags"`
	Genres        Optional[[]string]         `json:"genres"`
	Moods         Optional[[]string]         `json:"moods"`
	AgeRating     Optional[int64]            `json:"age_rating"`
	ContentRating Optional[string]           `json:"content_rating"`
	Ratings       Optional[[]ProviderRating] `json:"ratings"`
	Identifiers   Optional[[]Identifier]     `json:"identifiers"`
}
