WITH visible_books AS (
    SELECT b.id, b.title, b.cover_sha256 FROM active_books b
    WHERE @user_id > 0
      AND (b.visibility = 'public' OR b.owner_id = @user_id
           OR b.visibility = 'library')
      AND (CAST(@include_hidden AS INTEGER) = 1 OR NOT EXISTS (
          SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = @user_id
      ))
), period_sessions AS (
    SELECT rs.book_id, rs.started_at, rs.active_seconds,
           CAST(json_extract(d.value, '$.date') AS TEXT) AS date, 1 AS current
    FROM json_each(@days) d
    CROSS JOIN reading_sessions rs ON rs.user_id = @user_id
        AND rs.started_at >= json_extract(d.value, '$.start')
        AND rs.started_at < json_extract(d.value, '$.end')
    JOIN visible_books b ON b.id = rs.book_id
    UNION ALL
    SELECT rs.book_id, rs.started_at, rs.active_seconds,
           CAST(json_extract(d.value, '$.date') AS TEXT) AS date, 0 AS current
    FROM json_each(@previous_days) d
    CROSS JOIN reading_sessions rs ON rs.user_id = @user_id
        AND rs.started_at >= json_extract(d.value, '$.start')
        AND rs.started_at < json_extract(d.value, '$.end')
    JOIN visible_books b ON b.id = rs.book_id
), current_sessions AS (
    SELECT * FROM period_sessions WHERE current = 1
), ranked AS (
    SELECT s.*,
           ROW_NUMBER() OVER (PARTITION BY book_id ORDER BY started_at DESC, book_id) AS last_position
    FROM current_sessions s
), book_totals AS (
    SELECT book_id, SUM(active_seconds) AS active_seconds,
           MAX(started_at) AS last_session_at,
           COUNT(*) AS session_count,
           COUNT(DISTINCT date) AS active_days
    FROM current_sessions GROUP BY book_id
), book_previous AS (
    SELECT book_id, COALESCE(SUM(active_seconds), 0) AS previous_active_seconds
    FROM period_sessions WHERE current = 0 GROUP BY book_id
), daily_groups AS (
    SELECT date, book_id, SUM(active_seconds) AS active_seconds
    FROM current_sessions GROUP BY date, book_id
), hour_sessions AS (
    -- Only the current span feeds the hours chart, bucketed by local start hour.
    SELECT CAST(json_extract(d.value, '$.date') AS TEXT) AS date,
           CAST(strftime('%H', (rs.started_at + json_extract(z.value, '$.offset')) / 1000.0, 'unixepoch') AS INTEGER) AS hour,
           rs.active_seconds
    FROM json_each(@days) d
    CROSS JOIN reading_sessions rs ON rs.user_id = @user_id
        AND rs.started_at >= json_extract(d.value, '$.start')
        AND rs.started_at < json_extract(d.value, '$.end')
    JOIN visible_books b ON b.id = rs.book_id
    JOIN json_each(@zones) z ON rs.started_at >= json_extract(z.value, '$.start')
        AND rs.started_at < json_extract(z.value, '$.end')
), hour_buckets AS (
    SELECT hour, SUM(active_seconds) AS active_seconds FROM hour_sessions GROUP BY hour
), book_rows AS (
    SELECT t.book_id, b.title, t.active_seconds, t.last_session_at,
           t.session_count, t.active_days,
           COALESCE(p.previous_active_seconds, 0) AS previous_active_seconds,
           (SELECT r.date FROM ranked r WHERE r.book_id = t.book_id AND r.last_position = 1) AS last_read,
           CASE WHEN b.cover_sha256 IS NOT NULL THEN '/api/v1/books/' || t.book_id || '/cover' END AS cover_url
    FROM book_totals t
    JOIN visible_books b ON b.id = t.book_id
    LEFT JOIN book_previous p ON p.book_id = t.book_id
)
SELECT
    COALESCE((SELECT json_group_array(json_object(
        'book_id', r.book_id, 'title', r.title, 'cover_url', r.cover_url,
        'last_read', r.last_read, 'last_session_at', r.last_session_at,
        'active_seconds', r.active_seconds, 'session_count', r.session_count,
        'active_days', r.active_days,
        'previous_active_seconds', r.previous_active_seconds
    )) FROM (
        SELECT * FROM book_rows ORDER BY last_session_at DESC, book_id
    ) r), json('[]')) AS books,
    json_object(
        'active_seconds', COALESCE((SELECT SUM(active_seconds) FROM current_sessions), 0),
        'session_count', (SELECT COUNT(*) FROM current_sessions),
        'books', (SELECT COUNT(DISTINCT book_id) FROM current_sessions),
        'active_days', (SELECT COUNT(DISTINCT date) FROM current_sessions)
    ) AS current_summary,
    json_object(
        'active_seconds', COALESCE((SELECT SUM(active_seconds) FROM period_sessions WHERE current = 0), 0),
        'session_count', (SELECT COUNT(*) FROM period_sessions WHERE current = 0),
        'books', (SELECT COUNT(DISTINCT book_id) FROM period_sessions WHERE current = 0),
        'active_days', (SELECT COUNT(DISTINCT date) FROM period_sessions WHERE current = 0)
    ) AS previous_summary,
    COALESCE((SELECT json_group_array(json_object(
        'date', d.date, 'book_id', d.book_id, 'active_seconds', d.active_seconds
    )) FROM (
        SELECT * FROM daily_groups ORDER BY date, active_seconds DESC, book_id
    ) d), json('[]')) AS daily,
    COALESCE((SELECT json_group_array(json_object(
        'hour', hour, 'active_seconds', active_seconds
    )) FROM (
        SELECT * FROM hour_buckets ORDER BY hour
    )), json('[]')) AS hours;
