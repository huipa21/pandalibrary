package reading

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"pandalibrary/internal/db"
	"pandalibrary/internal/db/sqlc"
)

const maxProgressSessions = 100

// ProgressSession is a client-reported reading interval queued while offline.
type ProgressSession struct {
	StartedAt int64 `json:"started_at"`
	EndedAt   int64 `json:"ended_at"`
}

// ProgressInput is the dedicated local-first progress upsert payload.
type ProgressInput struct {
	BookID     int64             `json:"book_id"`
	BookFileID *int64            `json:"book_file_id"`
	Percentage float64           `json:"percentage"`
	Locator    json.RawMessage   `json:"locator"`
	Device     string            `json:"device"`
	DeviceID   string            `json:"device_id"`
	UpdatedAt  int64             `json:"updated_at"`
	Rev        int64             `json:"rev"`
	Sessions   []ProgressSession `json:"sessions"`
}

// GetProgress returns the viewer's latest position for one visible book.
func (s *Service) GetProgress(ctx context.Context, viewer Viewer, bookID int64) (Progress, error) {
	var progress Progress
	if err := checkViewer(viewer); err != nil {
		return progress, err
	}
	if bookID < 1 {
		return progress, fmt.Errorf("%w: book ID is invalid", ErrInvalid)
	}
	err := readSnapshot(ctx, s.reader, func(tx *sql.Tx) error {
		row, err := sqlc.New(tx).ReadingGetProgress(ctx, sqlc.ReadingGetProgressParams{
			UserID: viewer.UserID, BookID: bookID, IncludeHidden: hiddenFlag(viewer),
		})
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get reading progress: %w", err)
		}
		progress = toProgress(row)
		return nil
	})
	return progress, err
}

// UpsertProgress applies the same last-write-wins clock as the sync push path and
// appends optional offline session intervals. The server remains the final arbiter.
func (s *Service) UpsertProgress(ctx context.Context, viewer Viewer, input ProgressInput) (Progress, error) {
	if err := checkViewer(viewer); err != nil {
		return Progress{}, err
	}
	if err := validateProgressInput(input); err != nil {
		return Progress{}, err
	}
	var result Progress
	now := s.now().UTC().UnixMilli()
	updatedAt := min(input.UpdatedAt, now)
	err := db.WithTx(ctx, s.writer, func(tx *sql.Tx) error {
		q := sqlc.New(tx)
		if err := s.requireVisibleBook(ctx, q, viewer, input.BookID); err != nil {
			return err
		}
		if input.BookFileID != nil {
			if _, err := q.ReadingVisibleBookFile(ctx, sqlc.ReadingVisibleBookFileParams{
				BookID: input.BookID, BookFileID: *input.BookFileID, UserID: viewer.UserID, IncludeHidden: hiddenFlag(viewer),
			}); errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: book file is unavailable", ErrInvalid)
			} else if err != nil {
				return fmt.Errorf("check progress book file: %w", err)
			}
		}
		clock, exists, err := readClock(ctx, func() (int64, error) {
			return q.ReadingGetProgressClock(ctx, sqlc.ReadingGetProgressClockParams{
				UserID: viewer.UserID, BookID: input.BookID,
			})
		})
		if err != nil {
			return err
		}
		if !exists || updatedAt > clock {
			previous, err := q.ReadingGetProgress(ctx, sqlc.ReadingGetProgressParams{
				UserID: viewer.UserID, BookID: input.BookID, IncludeHidden: hiddenFlag(viewer),
			})
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("get previous progress: %w", err)
			}
			percentage, err := storedProgressPercentage(ctx, q, viewer, input.BookID, input.Percentage)
			if err != nil {
				return err
			}
			rev, err := db.NextRev(ctx, tx)
			if err != nil {
				return err
			}
			rows, err := q.ReadingUpsertProgress(ctx, sqlc.ReadingUpsertProgressParams{
				UserID: viewer.UserID, BookID: input.BookID, IncludeHidden: hiddenFlag(viewer),
				BookFileID: nullableIntInput(input.BookFileID), Source: "web",
				Locator: nullableJSONInput(input.Locator), Percentage: percentage,
				Device: input.Device, DeviceID: input.DeviceID, UpdatedAt: updatedAt, Rev: rev,
			})
			if err != nil {
				return fmt.Errorf("upsert reading progress: %w", err)
			}
			if rows == 1 {
				if err := updateAutoStatus(ctx, q, tx, viewer, input.BookID, percentage,
					progressMoved(previous, percentage, input.Locator), now); err != nil {
					return err
				}
			}
		}
		for _, session := range input.Sessions {
			if err := insertProgressSession(ctx, q, tx, viewer, input, session, now); err != nil {
				return err
			}
		}
		row, err := q.ReadingGetProgress(ctx, sqlc.ReadingGetProgressParams{
			UserID: viewer.UserID, BookID: input.BookID, IncludeHidden: hiddenFlag(viewer),
		})
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read updated progress: %w", err)
		}
		result = toProgress(row)
		return nil
	})
	if err != nil {
		return Progress{}, fmt.Errorf("upsert progress: %w", err)
	}
	return result, nil
}

func validateProgressInput(input ProgressInput) error {
	if input.BookID < 1 {
		return fmt.Errorf("%w: book ID is invalid", ErrInvalid)
	}
	if math.IsNaN(input.Percentage) || math.IsInf(input.Percentage, 0) ||
		input.Percentage < 0 || input.Percentage > 1 {
		return fmt.Errorf("%w: percentage must be between 0 and 1", ErrInvalid)
	}
	if input.UpdatedAt < 0 || input.Rev < 0 || len(input.Device) > 128 || len(input.DeviceID) > 128 ||
		!validOptionalJSON(input.Locator, maxLocatorBytes) {
		return fmt.Errorf("%w: progress fields are invalid", ErrInvalid)
	}
	if len(input.Sessions) > maxProgressSessions {
		return fmt.Errorf("%w: too many sessions", ErrInvalid)
	}
	for _, session := range input.Sessions {
		if session.StartedAt < 0 || session.EndedAt < session.StartedAt {
			return fmt.Errorf("%w: session interval is invalid", ErrInvalid)
		}
	}
	return nil
}

func insertProgressSession(
	ctx context.Context, q *sqlc.Queries, tx *sql.Tx, viewer Viewer,
	input ProgressInput, session ProgressSession, now int64,
) error {
	id, err := sessionUUIDv7(now)
	if err != nil {
		return err
	}
	endedAt := min(session.EndedAt, now)
	startedAt := min(session.StartedAt, endedAt)
	activeSeconds := max(int64(0), (endedAt-startedAt)/1000)
	rows, err := q.ReadingInsertSession(ctx, sqlc.ReadingInsertSessionParams{
		ID: id, UserID: viewer.UserID, BookID: input.BookID, IncludeHidden: hiddenFlag(viewer),
		Source: "web", Device: input.Device, StartedAt: startedAt, EndedAt: endedAt,
		ActiveSeconds: activeSeconds, StartPercentage: nullableFloatInput(&input.Percentage),
		EndPercentage: nullableFloatInput(&input.Percentage), CreatedAt: now,
	})
	if err != nil {
		return fmt.Errorf("insert reading session: %w", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

func sessionUUIDv7(now int64) (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", fmt.Errorf("generate reading session ID: %w", err)
	}
	millis := uint64(now) // #nosec G115 -- now is a UnixMilli timestamp; conversion only feeds UUIDv7 byte encoding
	id[0] = uuidv7TimestampByte(millis, 40)
	id[1] = uuidv7TimestampByte(millis, 32)
	id[2] = uuidv7TimestampByte(millis, 24)
	id[3] = uuidv7TimestampByte(millis, 16)
	id[4] = uuidv7TimestampByte(millis, 8)
	id[5] = uuidv7TimestampByte(millis, 0)
	id[6] = id[6]&0x0f | 0x70
	id[8] = id[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:]), nil
}

func uuidv7TimestampByte(millis uint64, shift uint) byte {
	return byte(millis >> shift) // #nosec G115 -- UUIDv7 intentionally keeps the low 8 bits of the shifted timestamp
}
