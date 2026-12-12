WITH visible_books AS (
    SELECT b.id, b.title FROM active_books b
    WHERE @user_id > 0
      AND (b.visibility = 'public' OR b.owner_id = @user_id
           OR b.visibility = 'library')
      AND (CAST(@include_hidden AS INTEGER) = 1 OR NOT EXISTS (
          SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = @user_id
      ))
), sessions AS (
    -- Preserve StatsDaily's whole-session attribution to its local start day.
    SELECT CAST(json_extract(d.value, '$.date') AS TEXT) AS date,
           rs.book_id, rs.active_seconds
    FROM json_each(@days) d
    CROSS JOIN reading_sessions rs ON rs.user_id = @user_id
        AND rs.started_at >= json_extract(d.value, '$.start')
        AND rs.started_at < json_extract(d.value, '$.end')
    JOIN visible_books b ON b.id = rs.book_id
), buckets AS (
    SELECT date, SUM(active_seconds) AS active_seconds, COUNT(*) AS session_count
    FROM sessions GROUP BY date
), finished_events AS (
    SELECT rc.book_id, rc.started_at, rc.ended_at
    FROM reading_cycles rc JOIN visible_books b ON b.id = rc.book_id
    WHERE rc.user_id = @user_id AND rc.status = 'finished'
      AND rc.ended_at >= @start AND rc.ended_at < @end
    UNION ALL
    SELECT ub.book_id, ub.started_at, COALESCE(ub.finished_at, ub.updated_at)
    FROM user_books ub JOIN visible_books b ON b.id = ub.book_id
    WHERE ub.user_id = @user_id AND ub.status = 'finished'
      AND COALESCE(ub.finished_at, ub.updated_at) >= @start
      AND COALESCE(ub.finished_at, ub.updated_at) < @end
), read_books AS (
    SELECT DISTINCT book_id FROM finished_events
), reading_books AS (
    SELECT book_id FROM read_books
    UNION
    SELECT s.book_id FROM sessions s JOIN user_books ub ON ub.book_id = s.book_id
    WHERE ub.user_id = @user_id AND ub.status IN ('finished', 'reading')
)
SELECT
    (SELECT json_group_array(json_object(
        'date', date, 'active_seconds', active_seconds, 'session_count', session_count
    )) FROM buckets),
    (SELECT COUNT(*) FROM read_books),
    (SELECT COUNT(*) FROM reading_books);
