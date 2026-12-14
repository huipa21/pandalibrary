package bookheap

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"pandalibrary/internal/catalog"
)

// publicationSnapshot is the public-bibliographic copy stored alongside a
// publication submission. It deliberately contains no user or library state:
// ownership, visibility, shelves, hides, reviews and provenance identities are
// re-established by the importer when the submission is approved.
type publicationSnapshot struct {
	Title         string                   `json:"title"`
	SortTitle     string                   `json:"sort_title"`
	Subtitle      *string                  `json:"subtitle"`
	OriginalTitle *string                  `json:"original_title"`
	Description   *string                  `json:"description"`
	Language      *string                  `json:"language"`
	Publisher     *string                  `json:"publisher"`
	PublishedDate *string                  `json:"published_date"`
	PageCount     *int64                   `json:"page_count"`
	Series        *publicationSeries       `json:"series"`
	CoverSHA256   *string                  `json:"cover_sha256"`
	CoverSource   *string                  `json:"cover_source"`
	AgeRating     *int64                   `json:"age_rating"`
	ContentRating *string                  `json:"content_rating"`
	Authors       []publicationAuthor      `json:"authors"`
	Tags          []string                 `json:"tags"`
	Identifiers   []publicationIdentifier  `json:"identifiers"`
	Terms         []publicationTerm        `json:"terms"`
	Ratings       []publicationRating      `json:"ratings"`
	FieldSources  []publicationFieldSource `json:"field_sources"`
	Files         []publicationFile        `json:"files"`
}

type publicationSeries struct {
	Name  string   `json:"name"`
	Index *float64 `json:"index"`
	Total *int64   `json:"total"`
}

type publicationAuthor struct {
	Name     string `json:"name"`
	SortName string `json:"sort_name"`
	Role     string `json:"role"`
	Position int64  `json:"position"`
}

type publicationIdentifier struct {
	Scheme string `json:"scheme"`
	Value  string `json:"value"`
}

type publicationTerm struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Position int64  `json:"position"`
}

type publicationRating struct {
	Provider    string   `json:"provider"`
	Rating      *float64 `json:"rating"`
	RatingCount *int64   `json:"rating_count"`
}

type publicationFieldSource struct {
	Field     string  `json:"field"`
	Source    string  `json:"source"`
	SourceRef *string `json:"source_ref"`
	ChosenAt  int64   `json:"chosen_at"`
}

type publicationFile struct {
	SHA256           string  `json:"sha256"`
	Format           string  `json:"format"`
	SizeBytes        int64   `json:"size_bytes"`
	OriginalFilename string  `json:"original_filename"`
	KoreaderMD5      *string `json:"koreader_md5"`
	IsDefault        bool    `json:"is_default"`
	BlankPageCount   *int64  `json:"blank_page_count"`
}

var _ catalog.PublicationRequester = (*Service)(nil)

// PublicationImporting is the review status reported when an administrator's
// copy skipped review and was queued for import instead.
const PublicationImporting = "importing"

// ErrPublicationDuplicate reports a publication whose file the public library
// already holds. It wraps catalog.ErrConflict so copy callers still answer 409,
// and lets the HTTP layer name the reason instead of answering a bare conflict.
var ErrPublicationDuplicate = fmt.Errorf("%w: the book is already in the public library", catalog.ErrConflict)

// RequestPublication copies one of the viewer's personal books into the public
// library. Administrator copies are published immediately; every other viewer's
// copy waits for review. The source book is never modified; the staged file and
// a public-only metadata snapshot are applied to the new book after import.
func (s *Service) RequestPublication(ctx context.Context, viewer catalog.Viewer, bookID int64) (catalog.PublicationRequest, error) {
	result := catalog.PublicationRequest{}
	if err := s.checkScope(ctx, viewer, ScopePublic); err != nil {
		return result, err
	}
	if bookID < 1 {
		return result, fmt.Errorf("%w: book ID is invalid", catalog.ErrInvalid)
	}
	snapshot, source, err := s.publicationSnapshot(ctx, viewer, bookID)
	if err != nil {
		return result, err
	}
	if len(snapshot.Files) == 0 {
		return result, fmt.Errorf("%w: the book has no active file", catalog.ErrNotFound)
	}
	staged := snapshot.Files[0]
	for _, file := range snapshot.Files {
		if file.IsDefault {
			staged = file
			break
		}
	}
	if err := s.checkPublicationDuplicate(ctx, staged.SHA256); err != nil {
		return result, err
	}
	// Administrators are trusted, so their copy goes straight into the public
	// library; every other copy waits for review.
	approval := ApprovalPending
	if viewer.IsAdmin {
		approval = ApprovalLegacy
	}
	// Only the reviewed file is published: extra source files stay private
	// until an administrator has seen them.
	snapshot.Files = []publicationFile{staged}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return result, fmt.Errorf("encode publication snapshot: %w", err)
	}
	reader, err := s.blobs.OpenBook(staged.SHA256, staged.Format)
	if err != nil {
		return result, fmt.Errorf("open source book: %w", err)
	}
	pending, receiveErr := s.Receive(ctx, viewer, ScopePublic, jobName(staged.OriginalFilename), reader)
	closeErr := reader.Close()
	if receiveErr != nil || closeErr != nil {
		if pending != nil {
			_ = pending.Discard()
		}
		return result, errors.Join(receiveErr, closeErr)
	}
	item, err := s.CommitWith(ctx, viewer, ScopePublic, pending, CommitOptions{
		ApprovalState: approval,
		AfterInsert: func(ctx context.Context, tx *sql.Tx, itemID int64) error {
			now := s.now().UnixMilli()
			if _, err := tx.ExecContext(ctx, `
INSERT INTO bookheap_publications (item_id, source_book_id, metadata_json, created_at) VALUES (?, ?, ?, ?)`,
				itemID, source, string(encoded), now); err != nil {
				return fmt.Errorf("store publication snapshot: %w", err)
			}
			// Mirror the snapshot's display metadata onto the heap item so the
			// review queue shows exactly what approval will publish.
			names := make([]string, 0, len(snapshot.Authors))
			for _, author := range snapshot.Authors {
				names = append(names, author.Name)
			}
			authors, err := json.Marshal(names)
			if err != nil {
				return fmt.Errorf("encode publication authors: %w", err)
			}
			var series sql.NullString
			var seriesIndex sql.NullFloat64
			if snapshot.Series != nil {
				series = sql.NullString{String: snapshot.Series.Name, Valid: true}
				seriesIndex = nullableFloat(snapshot.Series.Index)
			}
			if _, err := tx.ExecContext(ctx, `
UPDATE bookheap_items SET title = ?, authors = ?, language = ?, series = ?, series_index = ?,
    cover_sha256 = ?, updated_at = ? WHERE id = ?`,
				snapshot.Title, string(authors), nullableText(snapshot.Language), series, seriesIndex,
				nullableText(snapshot.CoverSHA256), now, itemID); err != nil {
				return fmt.Errorf("update submission display metadata: %w", err)
			}
			return nil
		},
	})
	if err != nil {
		return result, err
	}
	if viewer.IsAdmin {
		if err := s.publishImmediately(ctx, viewer, item.ID); err != nil {
			return result, err
		}
		return catalog.PublicationRequest{ID: item.ID, BookID: bookID, Status: PublicationImporting, Title: snapshot.Title}, nil
	}
	s.notifyPending(ctx, viewer, item.ID, snapshot.Title)
	return catalog.PublicationRequest{ID: item.ID, BookID: bookID, Status: ApprovalPending, Title: snapshot.Title}, nil
}

// publishImmediately queues an administrator's publication copy for import and
// removes the heap row again when that fails, so no unreviewed leftover stays
// in the heap.
func (s *Service) publishImmediately(ctx context.Context, viewer catalog.Viewer, itemID int64) error {
	if s.catalog == nil || s.importer == nil {
		_ = s.deletePublishedCopy(ctx, viewer, itemID)
		return errors.New("publication import is not configured")
	}
	libraryID, err := s.catalog.PublicLibraryID(ctx)
	if err == nil {
		var results []AssignResult
		results, err = s.Assign(ctx, viewer, ScopePublic, []int64{itemID}, libraryID, nil, "")
		if err == nil && (len(results) != 1 || !results[0].OK) {
			err = fmt.Errorf("%w: the copy could not be queued for import", catalog.ErrConflict)
		}
	}
	if err != nil {
		_ = s.deletePublishedCopy(ctx, viewer, itemID)
		return err
	}
	return nil
}

// deletePublishedCopy drops a heap item whose immediate publication failed.
func (s *Service) deletePublishedCopy(ctx context.Context, viewer catalog.Viewer, itemID int64) error {
	if err := s.DeleteSubmission(ctx, viewer, itemID); err != nil {
		s.logger.Error("remove failed publication copy", "item_id", itemID, "error", s.safeError(err))
		return err
	}
	return nil
}

// publicationSnapshot loads the source book only when it belongs to the
// viewer's personal library, then collects its public bibliographic data.
func (s *Service) publicationSnapshot(ctx context.Context, viewer catalog.Viewer, bookID int64) (publicationSnapshot, int64, error) {
	snapshot := publicationSnapshot{
		Authors:      []publicationAuthor{},
		Tags:         []string{},
		Identifiers:  []publicationIdentifier{},
		Terms:        []publicationTerm{},
		Ratings:      []publicationRating{},
		FieldSources: []publicationFieldSource{},
		Files:        []publicationFile{},
	}
	var (
		subtitle, originalTitle, description sql.NullString
		language, publisher, publishedDate   sql.NullString
		coverSHA, coverSource, contentRating sql.NullString
		pageCount, ageRating, seriesTotal    sql.NullInt64
		seriesIndex                          sql.NullFloat64
		seriesName                           sql.NullString
	)
	err := s.reader.QueryRowContext(ctx, `
SELECT b.title, b.sort_title, b.subtitle, b.original_title, b.description, b.language, b.publisher,
       b.published_date, b.page_count, b.cover_sha256, b.cover_source,
       b.age_rating, b.content_rating, b.series_index, b.series_total, s.name
FROM books b
JOIN libraries l ON l.id = b.library_id
LEFT JOIN series s ON s.id = b.series_id
WHERE b.id = ? AND b.deleted_at IS NULL AND l.deleted_at IS NULL
  AND l.kind = 'personal' AND l.personal_owner_id = ?`,
		bookID, viewer.UserID).Scan(
		&snapshot.Title, &snapshot.SortTitle, &subtitle, &originalTitle, &description, &language, &publisher,
		&publishedDate, &pageCount, &coverSHA, &coverSource, &ageRating, &contentRating,
		&seriesIndex, &seriesTotal, &seriesName,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return snapshot, 0, catalog.ErrNotFound
	}
	if err != nil {
		return snapshot, 0, fmt.Errorf("read publication source: %w", err)
	}
	snapshot.Subtitle = nullString(subtitle)
	snapshot.OriginalTitle = nullString(originalTitle)
	snapshot.Description = nullString(description)
	snapshot.Language = nullString(language)
	snapshot.Publisher = nullString(publisher)
	snapshot.PublishedDate = nullString(publishedDate)
	snapshot.PageCount = nullInt(pageCount)
	snapshot.CoverSHA256 = nullString(coverSHA)
	snapshot.CoverSource = nullString(coverSource)
	snapshot.AgeRating = nullInt(ageRating)
	snapshot.ContentRating = nullString(contentRating)
	if seriesName.Valid {
		snapshot.Series = &publicationSeries{
			Name: seriesName.String, Index: nullFloat(seriesIndex), Total: nullInt(seriesTotal),
		}
	}
	rows, err := s.reader.QueryContext(ctx, `
SELECT a.name, a.sort_name, ba.role, ba.position
FROM book_authors ba JOIN authors a ON a.id = ba.author_id
WHERE ba.book_id = ? ORDER BY ba.position, a.name COLLATE NOCASE, ba.role`, bookID)
	if err != nil {
		return snapshot, 0, fmt.Errorf("read publication authors: %w", err)
	}
	for rows.Next() {
		var author publicationAuthor
		if err := rows.Scan(&author.Name, &author.SortName, &author.Role, &author.Position); err != nil {
			_ = rows.Close()
			return snapshot, 0, fmt.Errorf("scan publication author: %w", err)
		}
		snapshot.Authors = append(snapshot.Authors, author)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return snapshot, 0, fmt.Errorf("read publication authors: %w", err)
	}
	rows, err = s.reader.QueryContext(ctx, `
SELECT t.name FROM book_tags bt JOIN tags t ON t.id = bt.tag_id
WHERE bt.book_id = ? ORDER BY t.name COLLATE NOCASE`, bookID)
	if err != nil {
		return snapshot, 0, fmt.Errorf("read publication tags: %w", err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			_ = rows.Close()
			return snapshot, 0, fmt.Errorf("scan publication tag: %w", err)
		}
		snapshot.Tags = append(snapshot.Tags, name)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return snapshot, 0, fmt.Errorf("read publication tags: %w", err)
	}
	rows, err = s.reader.QueryContext(ctx, `SELECT scheme, value FROM book_identifiers WHERE book_id = ? ORDER BY scheme, value`, bookID)
	if err != nil {
		return snapshot, 0, fmt.Errorf("read publication identifiers: %w", err)
	}
	for rows.Next() {
		var identifier publicationIdentifier
		if err := rows.Scan(&identifier.Scheme, &identifier.Value); err != nil {
			_ = rows.Close()
			return snapshot, 0, fmt.Errorf("scan publication identifier: %w", err)
		}
		snapshot.Identifiers = append(snapshot.Identifiers, identifier)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return snapshot, 0, fmt.Errorf("read publication identifiers: %w", err)
	}
	rows, err = s.reader.QueryContext(ctx, `SELECT kind, name, position FROM book_terms WHERE book_id = ? ORDER BY kind, position, name COLLATE NOCASE`, bookID)
	if err != nil {
		return snapshot, 0, fmt.Errorf("read publication terms: %w", err)
	}
	for rows.Next() {
		var term publicationTerm
		if err := rows.Scan(&term.Kind, &term.Name, &term.Position); err != nil {
			_ = rows.Close()
			return snapshot, 0, fmt.Errorf("scan publication term: %w", err)
		}
		snapshot.Terms = append(snapshot.Terms, term)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return snapshot, 0, fmt.Errorf("read publication terms: %w", err)
	}
	rows, err = s.reader.QueryContext(ctx, `SELECT provider, rating, rating_count FROM book_ratings WHERE book_id = ? ORDER BY provider`, bookID)
	if err != nil {
		return snapshot, 0, fmt.Errorf("read publication ratings: %w", err)
	}
	for rows.Next() {
		var rating publicationRating
		if err := rows.Scan(&rating.Provider, &rating.Rating, &rating.RatingCount); err != nil {
			_ = rows.Close()
			return snapshot, 0, fmt.Errorf("scan publication rating: %w", err)
		}
		snapshot.Ratings = append(snapshot.Ratings, rating)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return snapshot, 0, fmt.Errorf("read publication ratings: %w", err)
	}
	// chosen_by is intentionally omitted: provenance belongs to the source user.
	rows, err = s.reader.QueryContext(ctx, `
SELECT field, source, source_ref, chosen_at FROM book_field_sources WHERE book_id = ? ORDER BY field`, bookID)
	if err != nil {
		return snapshot, 0, fmt.Errorf("read publication field sources: %w", err)
	}
	for rows.Next() {
		var source publicationFieldSource
		if err := rows.Scan(&source.Field, &source.Source, &source.SourceRef, &source.ChosenAt); err != nil {
			_ = rows.Close()
			return snapshot, 0, fmt.Errorf("scan publication field source: %w", err)
		}
		snapshot.FieldSources = append(snapshot.FieldSources, source)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return snapshot, 0, fmt.Errorf("read publication field sources: %w", err)
	}
	rows, err = s.reader.QueryContext(ctx, `
SELECT sha256, format, size_bytes, original_filename, koreader_md5, is_default, blank_page_count
FROM book_files WHERE book_id = ? AND deleted_at IS NULL ORDER BY is_default DESC, id`, bookID)
	if err != nil {
		return snapshot, 0, fmt.Errorf("read publication files: %w", err)
	}
	for rows.Next() {
		var file publicationFile
		var isDefault int64
		if err := rows.Scan(&file.SHA256, &file.Format, &file.SizeBytes, &file.OriginalFilename,
			&file.KoreaderMD5, &isDefault, &file.BlankPageCount); err != nil {
			_ = rows.Close()
			return snapshot, 0, fmt.Errorf("scan publication file: %w", err)
		}
		file.IsDefault = isDefault == 1
		snapshot.Files = append(snapshot.Files, file)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return snapshot, 0, fmt.Errorf("read publication files: %w", err)
	}
	return snapshot, bookID, nil
}

func (s *Service) checkPublicationDuplicate(ctx context.Context, sha string) error {
	var found int
	err := s.reader.QueryRowContext(ctx, `
SELECT 1 FROM book_files bf
JOIN books b ON b.id = bf.book_id
JOIN libraries l ON l.id = b.library_id
WHERE bf.sha256 = ? AND bf.deleted_at IS NULL AND b.deleted_at IS NULL
  AND l.kind = 'public' AND l.deleted_at IS NULL LIMIT 1`, sha).Scan(&found)
	if err == nil {
		return ErrPublicationDuplicate
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check publication duplicate: %w", err)
	}
	return nil
}

func (s *Service) notifyPending(ctx context.Context, viewer catalog.Viewer, itemID int64, title string) {
	if s.pendingNotifier == nil {
		return
	}
	submitter := fmt.Sprint(viewer.UserID)
	var username string
	if err := s.reader.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, viewer.UserID).Scan(&username); err == nil {
		submitter = username
	}
	if err := s.pendingNotifier.SubmissionPending(ctx, itemID, viewer.UserID, title, submitter); err != nil {
		s.logger.Warn("notify publication submission", "item_id", itemID, "error", s.safeError(err))
	}
}

func nullFloat(value sql.NullFloat64) *float64 {
	if !value.Valid {
		return nil
	}
	return &value.Float64
}
