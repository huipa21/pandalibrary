package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"unicode"

	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/db/sqlc"
)

// fileBaseName returns the stored original filename without any directory or
// drive prefix, falling back to "<title>.<format>" when nothing usable remains.
func fileBaseName(stored, title, format string) string {
	name := strings.ReplaceAll(strings.TrimSpace(stripControl(stored)), `\`, "/")
	if len(name) >= 2 && name[1] == ':' && isASCIILetter(name[0]) {
		name = name[2:]
	}
	name = strings.TrimRight(name, "/")
	if name != "" {
		name = path.Base(name)
	}
	if name == "" || name == "." || name == ".." || name == "/" {
		safeTitle := strings.NewReplacer("/", "_", `\`, "_").Replace(strings.TrimSpace(stripControl(title)))
		if safeTitle == "" {
			safeTitle = "book"
		}
		return safeTitle + "." + format
	}
	return name
}

func isASCIILetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func stripControl(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '_'
		}
		return r
	}, value)
}

func libraryDTO(row sqlc.Library) Library {
	return Library{
		ID: row.ID, Name: row.Name, Slug: row.Slug, Icon: row.Icon,
		Kind: row.Kind, Personal: row.Kind == "personal",
		CreatedAt: utcMillis(row.CreatedAt), UpdatedAt: utcMillis(row.UpdatedAt),
	}
}

// ListLibraries returns libraries visible to the viewer, including empty libraries.
func (s *Service) ListLibraries(ctx context.Context, viewer Viewer, options PageOptions) (Page[Library], error) {
	if err := checkViewer(viewer); err != nil {
		return Page[Library]{}, err
	}
	scope := viewerScope(viewer)
	limit, after, err := parsePage(options, "libraries", scope, "")
	if err != nil {
		return Page[Library]{}, err
	}
	rows, err := sqlc.New(s.reader).CatalogListLibraries(ctx, sqlc.CatalogListLibrariesParams{UserID: viewer.UserID, IncludeHidden: hiddenFlag(viewer.PrivateShelfUnlocked),
		AfterID: after.ID, AfterName: after.Text, PageSize: int64(limit + 1),
	})
	if err != nil {
		return Page[Library]{}, fmt.Errorf("list libraries: %w", err)
	}
	rows, next, err := paginate(rows, limit, func(row sqlc.CatalogListLibrariesRow) cursor {
		return cursor{Version: 1, Kind: "libraries", Scope: scope, ID: row.ID, Text: row.Name}
	})
	if err != nil {
		return Page[Library]{}, err
	}
	items := make([]Library, 0, len(rows))
	for _, row := range rows {
		item := libraryDTO(sqlc.Library{
			ID: row.ID, Name: row.Name, Slug: row.Slug, Icon: row.Icon,
			Kind: row.Kind, PersonalOwnerID: row.PersonalOwnerID,
			CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
		item.VisibleBookCount = row.VisibleBookCount
		items = append(items, item)
	}
	return Page[Library]{Items: items, NextCursor: next}, nil
}

// GetLibrary returns a library only when the viewer has access to it.
func (s *Service) GetLibrary(ctx context.Context, viewer Viewer, id int64) (Library, error) {
	if err := checkViewer(viewer); err != nil {
		return Library{}, err
	}
	if id < 1 {
		return Library{}, invalid("library ID is invalid")
	}
	return readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (Library, error) {
		row, err := libraryInTx(ctx, queries, viewer, id)
		if err != nil {
			return Library{}, err
		}
		return libraryWithCount(ctx, queries, viewer, row)
	})
}

func libraryWithCount(ctx context.Context, queries *sqlc.Queries, viewer Viewer, row sqlc.Library) (Library, error) {
	count, err := queries.CatalogLibraryVisibleBookCount(ctx, sqlc.CatalogLibraryVisibleBookCountParams{
		LibraryID: row.ID, UserID: viewer.UserID, IncludeHidden: hiddenFlag(viewer.PrivateShelfUnlocked),
	})
	if err != nil {
		return Library{}, fmt.Errorf("count visible library books: %w", err)
	}
	item := libraryDTO(row)
	item.VisibleBookCount = count
	return item, nil
}

// ListBooks returns a visibility-filtered, keyset-paginated catalog.
func (s *Service) ListBooks(ctx context.Context, viewer Viewer, filters BookFilters, options PageOptions) (Page[Book], error) {
	if err := checkViewer(viewer); err != nil {
		return Page[Book]{}, err
	}
	filters, err := normalizeBookFilters(filters)
	if err != nil {
		return Page[Book]{}, err
	}
	if filters.IncludeHidden {
		if err := s.requireOwnPersonalShelf(ctx, viewer, filters.LibraryID); err != nil {
			return Page[Book]{}, err
		}
	}
	scope := bookFilterScope(viewer, filters)
	limit, after, err := parsePage(options, "books", scope, filters.Sort)
	if err != nil {
		return Page[Book]{}, err
	}
	return readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (Page[Book], error) {
		var rows []sqlc.ActiveBook
		var err error
		switch filters.Sort {
		case "title", "title_desc":
			if filters.Sort == "title" {
				rows, err = queries.CatalogListBooksByTitle(ctx, sqlc.CatalogListBooksByTitleParams{UserID: viewer.UserID, IncludeHidden: hiddenFlag(filters.IncludeHidden), LibraryID: filters.LibraryID,
					AuthorID: filters.AuthorID, SeriesID: filters.SeriesID, TagID: filters.TagID,
					ReadingStatus: readingStatusParam(filters.ReadingStatuses),
					AfterID:       after.ID, AfterTitle: after.Text, PageSize: int64(limit + 1),
				})
			} else {
				rows, err = queries.CatalogListBooksByTitleDesc(ctx, sqlc.CatalogListBooksByTitleDescParams{UserID: viewer.UserID, IncludeHidden: hiddenFlag(filters.IncludeHidden), LibraryID: filters.LibraryID,
					AuthorID: filters.AuthorID, SeriesID: filters.SeriesID, TagID: filters.TagID,
					ReadingStatus: readingStatusParam(filters.ReadingStatuses),
					AfterID:       after.ID, AfterTitle: after.Text, PageSize: int64(limit + 1),
				})
			}
		case "added":
			rows, err = queries.CatalogListBooksByAdded(ctx, sqlc.CatalogListBooksByAddedParams{UserID: viewer.UserID, IncludeHidden: hiddenFlag(filters.IncludeHidden), LibraryID: filters.LibraryID,
				AuthorID: filters.AuthorID, SeriesID: filters.SeriesID, TagID: filters.TagID,
				ReadingStatus: readingStatusParam(filters.ReadingStatuses),
				AfterID:       after.ID, AfterCreatedAt: after.Time, PageSize: int64(limit + 1),
			})
		case "read":
			rows, err = queries.CatalogListBooksByRead(ctx, sqlc.CatalogListBooksByReadParams{UserID: viewer.UserID, IncludeHidden: hiddenFlag(filters.IncludeHidden), LibraryID: filters.LibraryID,
				AuthorID: filters.AuthorID, SeriesID: filters.SeriesID, TagID: filters.TagID,
				ReadingStatus: readingStatusParam(filters.ReadingStatuses),
				AfterID:       after.ID, AfterReadAt: after.Time, PageSize: int64(limit + 1),
			})
		case "series":
			afterNull := int64(0)
			if after.Null {
				afterNull = 1
			}
			rows, err = queries.CatalogListBooksBySeries(ctx, sqlc.CatalogListBooksBySeriesParams{UserID: viewer.UserID, IncludeHidden: hiddenFlag(filters.IncludeHidden), LibraryID: filters.LibraryID,
				AuthorID: filters.AuthorID, SeriesID: sql.NullInt64{Int64: filters.SeriesID, Valid: true},
				TagID: filters.TagID, ReadingStatus: readingStatusParam(filters.ReadingStatuses),
				AfterID: after.ID, AfterNull: afterNull,
				AfterIndex: after.Index, PageSize: int64(limit + 1),
			})
		}
		if err != nil {
			return Page[Book]{}, fmt.Errorf("list books: %w", err)
		}
		return browseBookPage(ctx, queries, viewer, rows, limit, "books", scope, filters.Sort, filters.IncludeHidden)
	})
}

func normalizeBookFilters(filters BookFilters) (BookFilters, error) {
	if filters.LibraryID < 0 || filters.AuthorID < 0 || filters.SeriesID < 0 || filters.TagID < 0 {
		return BookFilters{}, invalid("book filter IDs must be positive")
	}
	if filters.Sort == "" {
		filters.Sort = "title"
	}
	if filters.Sort != "title" && filters.Sort != "title_desc" && filters.Sort != "added" &&
		filters.Sort != "read" && filters.Sort != "series" {
		return BookFilters{}, invalid("book sort is invalid")
	}
	if filters.Sort == "series" && filters.SeriesID == 0 {
		return BookFilters{}, invalid("series sorting requires a series filter")
	}
	statuses := make(map[string]bool, len(filters.ReadingStatuses))
	for _, status := range filters.ReadingStatuses {
		if !ReadingStatusAllowed(status) {
			return BookFilters{}, invalid("reading status is invalid")
		}
		statuses[status] = true
	}
	normalized := make([]string, 0, len(statuses))
	for _, status := range readingStatusOrder {
		if statuses[status] {
			normalized = append(normalized, status)
		}
	}
	filters.ReadingStatuses = normalized
	return filters, nil
}

// readingStatusParam renders the canonical status selection as a JSON array for
// SQLite json_each. An empty selection means no reading-status filter.
func readingStatusParam(statuses []string) string {
	if len(statuses) == 0 {
		return ""
	}
	encoded, err := json.Marshal(statuses)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func bookFilterScope(viewer Viewer, filters BookFilters) string {
	return fmt.Sprintf("%s:%d:%d:%d:%d:%t:%s", viewerScope(viewer),
		filters.LibraryID, filters.AuthorID, filters.SeriesID, filters.TagID, filters.IncludeHidden,
		readingStatusParam(filters.ReadingStatuses))
}

// apiVisibility maps the internal visibility vocabulary onto the public API.
// Books in public libraries are exposed as "public"; personal-library books are
// "private". The retired internal 'public' value also maps to the same API value.
func apiVisibility(visibility string) string {
	if visibility == "library" || visibility == "public" {
		return "public"
	}
	return "private"
}

func browseBookPage(ctx context.Context, queries *sqlc.Queries, viewer Viewer, rows []sqlc.ActiveBook, limit int, kind, scope, sort string, includeHidden bool) (Page[Book], error) {
	readAt, err := readTimes(ctx, queries, viewer.UserID, rows, limit, sort)
	if err != nil {
		return Page[Book]{}, err
	}
	rows, next, err := paginate(rows, limit, func(row sqlc.ActiveBook) cursor {
		result := cursor{
			Version: 1, Kind: kind, Scope: scope, Sort: sort, ID: row.ID,
			Text: row.SortTitle, Time: row.CreatedAt, Index: row.SeriesIndex.Float64,
			Null: !row.SeriesIndex.Valid,
		}
		if sort == "read" {
			result.Time = readAt[row.ID]
		}
		return result
	})
	if err != nil {
		return Page[Book]{}, err
	}
	items := make([]Book, 0, len(rows))
	for _, row := range rows {
		book, err := hydrateBook(ctx, queries, viewer, row, includeHidden)
		if err != nil {
			return Page[Book]{}, err
		}
		if includeHidden {
			if err := applyHiddenFlag(ctx, queries, viewer, &book); err != nil {
				return Page[Book]{}, err
			}
		}
		items = append(items, book)
	}
	return Page[Book]{Items: items, NextCursor: next}, nil
}

// readTimes loads the viewer's last-read timestamp for every book on a
// read-sorted page. Only the read sort needs them, and only the last row
// feeds the next cursor.
func readTimes(ctx context.Context, queries *sqlc.Queries, userID int64, rows []sqlc.ActiveBook, limit int, sort string) (map[int64]int64, error) {
	if sort != "read" || len(rows) <= limit {
		return nil, nil
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("encode reading progress IDs: %w", err)
	}
	items, err := queries.CatalogReadingProgressTimes(ctx, sqlc.CatalogReadingProgressTimesParams{
		UserID: userID, BookIds: string(encoded),
	})
	if err != nil {
		return nil, fmt.Errorf("read book progress times: %w", err)
	}
	times := make(map[int64]int64, len(items))
	for _, item := range items {
		times[item.BookID] = item.UpdatedAt
	}
	return times, nil
}

// applyHiddenFlag records whether the viewer has hidden the book on their
// personal shelf, so a list fetched with include_hidden can badge it.
func applyHiddenFlag(ctx context.Context, queries *sqlc.Queries, viewer Viewer, book *Book) error {
	hidden, err := queries.CatalogBookHiddenByViewer(ctx, sqlc.CatalogBookHiddenByViewerParams{
		BookID: book.ID, UserID: viewer.UserID,
	})
	if err != nil {
		return fmt.Errorf("read book hidden flag: %w", err)
	}
	book.Hidden = hidden
	return nil
}

// CountBooks returns the number of books visible to the viewer across all libraries.
func (s *Service) CountBooks(ctx context.Context, viewer Viewer) (int64, error) {
	if err := checkViewer(viewer); err != nil {
		return 0, err
	}
	count, err := readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (int64, error) {
		return queries.CatalogVisibleBookCount(ctx, sqlc.CatalogVisibleBookCountParams{UserID: viewer.UserID, IncludeHidden: hiddenFlag(viewer.PrivateShelfUnlocked)})
	})
	if err != nil {
		return 0, fmt.Errorf("count books: %w", err)
	}
	return count, nil
}

// GetBook returns a visible book and its related catalog data.
func (s *Service) GetBook(ctx context.Context, viewer Viewer, id int64) (Book, error) {
	if err := checkViewer(viewer); err != nil {
		return Book{}, err
	}
	if id < 1 {
		return Book{}, invalid("book ID is invalid")
	}
	var addedBy sql.NullInt64
	book, err := readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (Book, error) {
		row, err := viewerBook(ctx, queries, viewer, id)
		if errors.Is(err, ErrNotFound) {
			// Archived or purged books keep readable metadata but no content.
			return unavailableBook(ctx, queries, viewer, id, viewer.PrivateShelfUnlocked)
		}
		if err != nil {
			return Book{}, err
		}
		addedBy = row.AddedBy
		return hydrateBook(ctx, queries, viewer, row, viewer.PrivateShelfUnlocked)
	})
	if err != nil {
		return Book{}, err
	}
	if book.Unavailable {
		return book, nil
	}
	return s.applyBookPermissions(ctx, viewer, book, addedBy)
}

// mutableBook rejects archived and purged books so write paths never touch tombstones.
func (s *Service) mutableBook(ctx context.Context, viewer Viewer, id int64) (Book, error) {
	book, err := s.GetBook(ctx, viewer, id)
	if err != nil {
		return Book{}, err
	}
	if book.Unavailable {
		return Book{}, ErrNotFound
	}
	return book, nil
}

func visibleBook(ctx context.Context, queries *sqlc.Queries, viewer Viewer, id int64) (sqlc.ActiveBook, error) {
	row, err := queries.CatalogGetBook(ctx, sqlc.CatalogGetBookParams{
		BookID: id, UserID: viewer.UserID,
	})
	if err != nil {
		return sqlc.ActiveBook{}, notFound(fmt.Errorf("get visible book: %w", err))
	}
	return row, nil
}

// GetBookIncludingHidden returns one of the viewer's own hidden personal-shelf
// books. It is only available while the private shelf is unlocked and never
// exposes a book from another library.
func (s *Service) GetBookIncludingHidden(ctx context.Context, viewer Viewer, id int64) (Book, error) {
	if err := checkViewer(viewer); err != nil {
		return Book{}, err
	}
	if id < 1 {
		return Book{}, invalid("book ID is invalid")
	}
	var addedBy sql.NullInt64
	book, err := readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (Book, error) {
		row, err := queries.CatalogGetBookIncludingHidden(ctx, sqlc.CatalogGetBookIncludingHiddenParams{
			BookID: id, UserID: viewer.UserID,
		})
		if errors.Is(err, sql.ErrNoRows) {
			// The fallback only applies where the include-hidden branch would
			// have allowed the read: the viewer's own unlocked personal shelf.
			book, err := unavailableBook(ctx, queries, viewer, id, viewer.PrivateShelfUnlocked)
			if err != nil {
				return Book{}, err
			}
			if err := requireOwnPersonalLibrary(ctx, queries, viewer, book.LibraryID); err != nil {
				return Book{}, err
			}
			return book, nil
		}
		if err != nil {
			return Book{}, notFound(fmt.Errorf("get book including hidden: %w", err))
		}
		if err := requireOwnPersonalLibrary(ctx, queries, viewer, row.LibraryID); err != nil {
			return Book{}, err
		}
		addedBy = row.AddedBy
		return hydrateBook(ctx, queries, viewer, row, true)
	})
	if err != nil {
		return Book{}, err
	}
	if book.Unavailable {
		return book, nil
	}
	return s.applyBookPermissions(ctx, viewer, book, addedBy)
}

// unavailableBook builds the metadata-only detail of an archived or purged
// book. Content, covers, and associations stay empty because the book left the
// catalog: applyBookPermissions and hydrateBook are skipped on purpose.
func unavailableBook(ctx context.Context, queries *sqlc.Queries, viewer Viewer, id int64, includeHidden bool) (Book, error) {
	row, err := queries.CatalogGetBookUnavailable(ctx, sqlc.CatalogGetBookUnavailableParams{
		BookID: id, UserID: viewer.UserID, IncludeHidden: hiddenFlag(includeHidden),
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Book{}, ErrNotFound
		}
		return Book{}, fmt.Errorf("get unavailable book: %w", err)
	}
	book := Book{
		ID: row.ID, LibraryID: row.LibraryID, Title: row.Title, SortTitle: row.SortTitle,
		Subtitle: stringPointer(row.Subtitle), OriginalTitle: stringPointer(row.OriginalTitle),
		Description: stringPointer(row.Description),
		Language:    stringPointer(row.Language), Publisher: stringPointer(row.Publisher),
		PublishedDate: stringPointer(row.PublishedDate), PageCount: intPointer(row.PageCount),
		Unavailable: true, Authors: []Author{}, Tags: []Tag{}, Genres: []string{},
		Moods: []string{}, Ratings: []ProviderRating{}, Identifiers: []Identifier{},
		Files: []BookFile{}, FieldSources: []FieldSource{},
		CreatedAt: utcMillis(row.CreatedAt), UpdatedAt: utcMillis(row.UpdatedAt),
	}
	authors, err := queries.CatalogBookAuthorsAny(ctx, row.ID)
	if err != nil {
		return Book{}, fmt.Errorf("load unavailable book authors: %w", err)
	}
	for _, author := range authors {
		book.Authors = append(book.Authors, Author{
			ID: author.ID, Name: author.Name, Role: author.Role, Position: author.Position,
		})
	}
	return book, nil
}

// applyBookPermissions fills the viewer's edit, copy, hide, and hidden flags on
// a book detail. List DTOs leave them false so a list does not pay one read per
// book.
func (s *Service) applyBookPermissions(ctx context.Context, viewer Viewer, book Book, addedBy sql.NullInt64) (Book, error) {
	identity, err := s.libraryIdentity(ctx, book.LibraryID)
	if err != nil {
		return Book{}, err
	}
	personalOwner := identity.Kind == "personal" && identity.PersonalOwnerID.Valid &&
		identity.PersonalOwnerID.Int64 == viewer.UserID
	public := identity.Kind == "public"
	// The personal owner manages their own library; administrators manage the
	// public library. Copying only adds a record, so every viewer may copy a
	// public book; a personal book is offered to the public library by its
	// uploader or an administrator.
	canManage := personalOwner || (public && viewer.IsAdmin)
	book.CanEdit = canManage
	book.CanDelete = canManage
	book.CanHide = personalOwner
	book.CanCopy = public || (personalOwner &&
		(viewer.IsAdmin || (addedBy.Valid && addedBy.Int64 == viewer.UserID)))
	hidden, err := s.bookHidden(ctx, viewer, book.ID)
	if err != nil {
		return Book{}, err
	}
	book.Hidden = hidden
	return book, nil
}

// bookHidden reports whether the viewer has hidden the book on their personal
// shelf.
func (s *Service) bookHidden(ctx context.Context, viewer Viewer, bookID int64) (bool, error) {
	return readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (bool, error) {
		hidden, err := queries.CatalogBookHiddenByViewer(ctx, sqlc.CatalogBookHiddenByViewerParams{
			BookID: bookID, UserID: viewer.UserID,
		})
		if err != nil {
			return false, fmt.Errorf("read book hidden flag: %w", err)
		}
		return hidden, nil
	})
}

// requireOwnPersonalShelf verifies that libraryID is the viewer's personal
// library and that the session has unlocked the private shelf.
func (s *Service) requireOwnPersonalShelf(ctx context.Context, viewer Viewer, libraryID int64) error {
	if libraryID < 1 {
		return invalid("personal shelf filters require a library")
	}
	_, err := readSnapshot(ctx, s.reader, func(queries *sqlc.Queries) (struct{}, error) {
		return struct{}{}, requireOwnPersonalLibrary(ctx, queries, viewer, libraryID)
	})
	return err
}

// requireOwnPersonalLibrary enforces that libraryID is the personal library
// owned by viewer and that the private shelf is unlocked.
func requireOwnPersonalLibrary(ctx context.Context, queries *sqlc.Queries, viewer Viewer, libraryID int64) error {
	if !viewer.PrivateShelfUnlocked {
		return ErrForbidden
	}
	identity, err := queries.CatalogLibraryIdentity(ctx, libraryID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("read library identity: %w", err)
	}
	if identity.Kind != "personal" || !identity.PersonalOwnerID.Valid || identity.PersonalOwnerID.Int64 != viewer.UserID {
		return ErrForbidden
	}
	return nil
}

// hydrateBook builds the Book DTO for a row. includeHidden lets the hidden-book
// list read the associations of a book the viewer has hidden.
func hydrateBook(ctx context.Context, queries *sqlc.Queries, viewer Viewer, row sqlc.ActiveBook, includeHidden bool) (Book, error) {
	book := Book{
		ID: row.ID, LibraryID: row.LibraryID, Title: row.Title, SortTitle: row.SortTitle,
		OwnerID: intPointer(row.OwnerID), Visibility: apiVisibility(row.Visibility),
		CanManageVisibility: false,
		Subtitle:            stringPointer(row.Subtitle), OriginalTitle: stringPointer(row.OriginalTitle),
		Description: stringPointer(row.Description),
		Language:    stringPointer(row.Language), Publisher: stringPointer(row.Publisher),
		PublishedDate: stringPointer(row.PublishedDate), PageCount: intPointer(row.PageCount),
		CoverSource: stringPointer(row.CoverSource), Authors: []Author{}, Tags: []Tag{},
		Genres: []string{}, Moods: []string{}, AgeRating: intPointer(row.AgeRating),
		ContentRating: stringPointer(row.ContentRating), Ratings: []ProviderRating{},
		Identifiers: []Identifier{}, Files: []BookFile{}, FieldSources: []FieldSource{},
		CreatedAt: utcMillis(row.CreatedAt), UpdatedAt: utcMillis(row.UpdatedAt),
	}
	if row.CoverSha256.Valid {
		if !blobstore.ValidHash(row.CoverSha256.String) {
			return Book{}, fmt.Errorf("book %d has an invalid cover hash", row.ID)
		}
		url := fmt.Sprintf("/api/v1/books/%d/cover?v=%s", row.ID, row.CoverSha256.String)
		book.CoverURL = &url
	}
	authors, err := queries.CatalogBookAuthors(ctx, sqlc.CatalogBookAuthorsParams{
		BookID: row.ID, UserID: viewer.UserID,
		IncludeHidden: hiddenFlag(includeHidden),
	})
	if err != nil {
		return Book{}, fmt.Errorf("load book authors: %w", err)
	}
	for _, author := range authors {
		book.Authors = append(book.Authors, Author{
			ID: author.ID, Name: author.Name, Role: author.Role, Position: author.Position,
		})
	}
	if row.SeriesID.Valid {
		series, err := queries.CatalogBookSeries(ctx, sqlc.CatalogBookSeriesParams{
			BookID: row.ID, UserID: viewer.UserID,
			IncludeHidden: hiddenFlag(includeHidden),
		})
		if err != nil {
			return Book{}, fmt.Errorf("load book series: %w", err)
		}
		book.Series = &Series{
			ID: series.ID, Name: series.Name, Index: floatPointer(series.SeriesIndex),
			Total: intPointer(series.SeriesTotal),
		}
	}
	tags, err := queries.CatalogBookTags(ctx, sqlc.CatalogBookTagsParams{
		BookID: row.ID, UserID: viewer.UserID,
		IncludeHidden: hiddenFlag(includeHidden),
	})
	if err != nil {
		return Book{}, fmt.Errorf("load book tags: %w", err)
	}
	for _, tag := range tags {
		book.Tags = append(book.Tags, Tag{ID: tag.ID, Name: tag.Name})
	}
	identifiers, err := queries.CatalogBookIdentifiers(ctx, sqlc.CatalogBookIdentifiersParams{
		BookID: row.ID, UserID: viewer.UserID,
		IncludeHidden: hiddenFlag(includeHidden),
	})
	if err != nil {
		return Book{}, fmt.Errorf("load book identifiers: %w", err)
	}
	for _, identifier := range identifiers {
		book.Identifiers = append(book.Identifiers, Identifier{Scheme: identifier.Scheme, Value: identifier.Value})
	}
	terms, err := queries.CatalogBookTerms(ctx, sqlc.CatalogBookTermsParams{
		BookID: row.ID, UserID: viewer.UserID,
		IncludeHidden: hiddenFlag(includeHidden),
	})
	if err != nil {
		return Book{}, fmt.Errorf("load book genres and moods: %w", err)
	}
	for _, term := range terms {
		switch term.Kind {
		case "genre":
			book.Genres = append(book.Genres, term.Name)
		case "mood":
			book.Moods = append(book.Moods, term.Name)
		}
	}
	ratings, err := queries.CatalogBookRatings(ctx, sqlc.CatalogBookRatingsParams{
		BookID: row.ID, UserID: viewer.UserID,
		IncludeHidden: hiddenFlag(includeHidden),
	})
	if err != nil {
		return Book{}, fmt.Errorf("load book ratings: %w", err)
	}
	for _, rating := range ratings {
		book.Ratings = append(book.Ratings, ProviderRating{
			Provider: rating.Provider, Rating: floatPointer(rating.Rating), Count: intPointer(rating.RatingCount),
		})
	}
	files, err := queries.CatalogBookFiles(ctx, sqlc.CatalogBookFilesParams{
		BookID: row.ID, UserID: viewer.UserID,
		IncludeHidden: hiddenFlag(includeHidden),
	})
	if err != nil {
		return Book{}, fmt.Errorf("load book files: %w", err)
	}
	for _, file := range files {
		if _, err := blobstore.BookPath(file.Sha256, file.Format); err != nil {
			return Book{}, fmt.Errorf("book %d has an invalid file key: %w", row.ID, err)
		}
		book.Files = append(book.Files, BookFile{
			ID: file.ID, Format: file.Format, SizeBytes: file.SizeBytes,
			DownloadURL:      fmt.Sprintf("/api/v1/books/%d/files/%d?v=%s", row.ID, file.ID, file.Sha256),
			OriginalFilename: fileBaseName(file.OriginalFilename, row.Title, file.Format),
			CreatedAt:        utcMillis(file.CreatedAt),
			IsDefault:        file.IsDefault == 1,
			BlankPageCount:   intPointer(file.BlankPageCount),
		})
	}
	sources, err := queries.CatalogBookFieldSources(ctx, sqlc.CatalogBookFieldSourcesParams{
		BookID: row.ID, UserID: viewer.UserID,
		IncludeHidden: hiddenFlag(includeHidden),
	})
	if err != nil {
		return Book{}, fmt.Errorf("load book field sources: %w", err)
	}
	for _, source := range sources {
		book.FieldSources = append(book.FieldSources, FieldSource{
			Field: source.Field, Source: source.Source, SourceRef: stringPointer(source.SourceRef),
			ChosenBy: intPointer(source.ChosenBy), ChosenAt: utcMillis(source.ChosenAt),
		})
	}
	return book, nil
}

type entityRow struct {
	entity  Entity
	sortKey string
}

// ListEntities lists authors, series, or tags associated with visible books.
func (s *Service) ListEntities(ctx context.Context, viewer Viewer, kind string, options PageOptions) (Page[Entity], error) {
	if err := checkViewer(viewer); err != nil {
		return Page[Entity]{}, err
	}
	if kind != "authors" && kind != "series" && kind != "tags" {
		return Page[Entity]{}, invalid("catalog entity kind is invalid")
	}
	scope := viewerScope(viewer)
	limit, after, err := parsePage(options, kind, scope, "")
	if err != nil {
		return Page[Entity]{}, err
	}
	queries := sqlc.New(s.reader)
	rows := make([]entityRow, 0, limit+1)
	switch kind {
	case "authors":
		found, err := queries.CatalogListAuthors(ctx, sqlc.CatalogListAuthorsParams{UserID: viewer.UserID, IncludeHidden: hiddenFlag(viewer.PrivateShelfUnlocked),
			AfterID: after.ID, AfterName: after.Text, PageSize: int64(limit + 1),
		})
		if err != nil {
			return Page[Entity]{}, fmt.Errorf("list authors: %w", err)
		}
		for _, row := range found {
			rows = append(rows, entityRow{
				entity:  Entity{ID: row.ID, Name: row.Name, VisibleBookCount: row.VisibleBookCount},
				sortKey: row.SortName,
			})
		}
	case "series":
		found, err := queries.CatalogListSeries(ctx, sqlc.CatalogListSeriesParams{UserID: viewer.UserID, IncludeHidden: hiddenFlag(viewer.PrivateShelfUnlocked),
			AfterID: after.ID, AfterName: after.Text, PageSize: int64(limit + 1),
		})
		if err != nil {
			return Page[Entity]{}, fmt.Errorf("list series: %w", err)
		}
		for _, row := range found {
			rows = append(rows, entityRow{
				entity:  Entity{ID: row.ID, Name: row.Name, Description: stringPointer(row.Description), VisibleBookCount: row.VisibleBookCount},
				sortKey: row.Name,
			})
		}
	case "tags":
		found, err := queries.CatalogListTags(ctx, sqlc.CatalogListTagsParams{UserID: viewer.UserID, IncludeHidden: hiddenFlag(viewer.PrivateShelfUnlocked),
			AfterID: after.ID, AfterName: after.Text, PageSize: int64(limit + 1),
		})
		if err != nil {
			return Page[Entity]{}, fmt.Errorf("list tags: %w", err)
		}
		for _, row := range found {
			rows = append(rows, entityRow{
				entity:  Entity{ID: row.ID, Name: row.Name, VisibleBookCount: row.VisibleBookCount},
				sortKey: row.Name,
			})
		}
	}
	rows, next, err := paginate(rows, limit, func(row entityRow) cursor {
		return cursor{Version: 1, Kind: kind, Scope: scope, ID: row.entity.ID, Text: row.sortKey}
	})
	if err != nil {
		return Page[Entity]{}, err
	}
	items := make([]Entity, 0, len(rows))
	for _, row := range rows {
		items = append(items, row.entity)
	}
	return Page[Entity]{Items: items, NextCursor: next}, nil
}

// GetEntity returns an author, series, or tag only when it has a visible book.
func (s *Service) GetEntity(ctx context.Context, viewer Viewer, kind string, id int64) (Entity, error) {
	if err := checkViewer(viewer); err != nil {
		return Entity{}, err
	}
	if id < 1 {
		return Entity{}, invalid("catalog entity ID is invalid")
	}
	queries := sqlc.New(s.reader)
	switch kind {
	case "authors":
		row, err := queries.CatalogGetAuthor(ctx, sqlc.CatalogGetAuthorParams{
			AuthorID: id, UserID: viewer.UserID,
			IncludeHidden: hiddenFlag(viewer.PrivateShelfUnlocked),
		})
		if err != nil {
			return Entity{}, notFound(fmt.Errorf("get author: %w", err))
		}
		return Entity{ID: row.ID, Name: row.Name, VisibleBookCount: row.VisibleBookCount}, nil
	case "series":
		row, err := queries.CatalogGetSeries(ctx, sqlc.CatalogGetSeriesParams{
			SeriesID: id, UserID: viewer.UserID,
			IncludeHidden: hiddenFlag(viewer.PrivateShelfUnlocked),
		})
		if err != nil {
			return Entity{}, notFound(fmt.Errorf("get series: %w", err))
		}
		return Entity{ID: row.ID, Name: row.Name, Description: stringPointer(row.Description), VisibleBookCount: row.VisibleBookCount}, nil
	case "tags":
		row, err := queries.CatalogGetTag(ctx, sqlc.CatalogGetTagParams{
			TagID: id, UserID: viewer.UserID,
			IncludeHidden: hiddenFlag(viewer.PrivateShelfUnlocked),
		})
		if err != nil {
			return Entity{}, notFound(fmt.Errorf("get tag: %w", err))
		}
		return Entity{ID: row.ID, Name: row.Name, VisibleBookCount: row.VisibleBookCount}, nil
	default:
		return Entity{}, invalid("catalog entity kind is invalid")
	}
}
