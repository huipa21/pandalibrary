WITH visible_books AS (
    SELECT b.id, b.title, b.cover_sha256 FROM active_books b
    WHERE @user_id > 0
      AND (b.visibility = 'public' OR b.owner_id = @user_id
           OR (b.visibility = 'library' AND (@is_admin = 1 OR EXISTS (
               SELECT 1 FROM library_access la
               WHERE la.library_id = b.library_id AND la.user_id = @user_id
           ))))
      AND (CAST(@include_hidden AS INTEGER) = 1 OR NOT EXISTS (
          SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = @user_id
      ))
), book AS (
    SELECT * FROM visible_books WHERE id = @book_id
), period_sessions AS (
    SELECT rs.seq, rs.started_at, rs.active_seconds
    FROM json_each(@days) d
    JOIN reading_sessions rs ON rs.user_id = @user_id AND rs.book_id = @book_id
        AND rs.started_at >= json_extract(d.value, '$.start')
        AND rs.started_at < json_extract(d.value, '$.end')
), weekly_groups AS (
    SELECT CAST(json_extract(w.value, '$.date') AS TEXT) AS week_start,
           SUM(rs.active_seconds) AS active_seconds, COUNT(*) AS session_count
    FROM json_each(@weeks) w
    JOIN reading_sessions rs ON rs.user_id = @user_id AND rs.book_id = @book_id
        AND rs.started_at >= json_extract(w.value, '$.start')
        AND rs.started_at < json_extract(w.value, '$.end')
    GROUP BY week_start
), daily_progress AS (
    SELECT CAST(json_extract(d.value, '$.date') AS TEXT) AS recorded_on,
           rs.end_percentage,
           ROW_NUMBER() OVER (
               PARTITION BY json_extract(d.value, '$.date')
               ORDER BY rs.started_at DESC, rs.seq DESC
           ) AS position
    FROM json_each(@days) d
    JOIN reading_sessions rs ON rs.user_id = @user_id AND rs.book_id = @book_id
        AND rs.started_at >= json_extract(d.value, '$.start')
        AND rs.started_at < json_extract(d.value, '$.end')
        AND rs.end_percentage IS NOT NULL
)
SELECT
    b.id,
    b.title,
    COALESCE((SELECT json_group_array(name) FROM (
        SELECT a.name FROM book_authors ba JOIN authors a ON a.id = ba.author_id
        WHERE ba.book_id = b.id AND ba.role = 'author' ORDER BY ba.position, a.id
    )), json('[]')),
    CASE WHEN b.cover_sha256 IS NOT NULL THEN '/api/v1/books/' || b.id || '/cover' END,
    COALESCE((SELECT SUM(active_seconds) FROM period_sessions), 0),
    (SELECT COUNT(*) FROM period_sessions),
    (SELECT MAX(rs.started_at) FROM reading_sessions rs
     WHERE rs.user_id = @user_id AND rs.book_id = @book_id),
    COALESCE(
        (SELECT rp.percentage FROM reading_progress rp
         WHERE rp.user_id = @user_id AND rp.book_id = @book_id),
        (SELECT rs.end_percentage FROM reading_sessions rs
         WHERE rs.user_id = @user_id AND rs.book_id = @book_id
         ORDER BY rs.started_at DESC, rs.seq DESC LIMIT 1)
    ),
    COALESCE((SELECT json_group_array(json_object(
        'week_start', week_start, 'active_seconds', active_seconds, 'session_count', session_count
    )) FROM (SELECT * FROM weekly_groups ORDER BY week_start) w), json('[]')),
    COALESCE((SELECT json_group_array(json_object(
        'recorded_on', recorded_on, 'percentage', end_percentage
    )) FROM (SELECT * FROM daily_progress WHERE position = 1 ORDER BY recorded_on) p), json('[]'))
FROM book b;
