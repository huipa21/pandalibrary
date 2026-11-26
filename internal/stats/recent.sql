WITH visible_books AS (
    SELECT b.id, b.title, b.cover_sha256 FROM active_books b
    WHERE @user_id > 0
      AND (b.visibility = 'public' OR b.owner_id = @user_id
           OR (b.visibility = 'library' AND (@is_admin = 1 OR EXISTS (
               SELECT 1 FROM library_access la
               WHERE la.library_id = b.library_id AND la.user_id = @user_id
           ))))
      AND NOT EXISTS (
          SELECT 1 FROM book_hidden h WHERE h.book_id = b.id AND h.user_id = @user_id
      )
), period_sessions AS (
    SELECT rs.seq, rs.book_id, rs.started_at, rs.active_seconds, rs.pages_turned,
           rs.start_percentage, rs.end_percentage,
           CAST(json_extract(d.value, '$.date') AS TEXT) AS date, 1 AS current
    FROM json_each(@days) d
    CROSS JOIN reading_sessions rs ON rs.user_id = @user_id
        AND rs.started_at >= json_extract(d.value, '$.start')
        AND rs.started_at < json_extract(d.value, '$.end')
    JOIN visible_books b ON b.id = rs.book_id
    UNION ALL
    SELECT rs.seq, rs.book_id, rs.started_at, rs.active_seconds, rs.pages_turned,
           rs.start_percentage, rs.end_percentage,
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
           ROW_NUMBER() OVER (PARTITION BY book_id ORDER BY started_at, seq) AS first_position,
           ROW_NUMBER() OVER (PARTITION BY book_id ORDER BY started_at DESC, seq DESC) AS last_position
    FROM current_sessions s
), book_totals AS (
    SELECT book_id, SUM(active_seconds) AS active_seconds, COUNT(*) AS session_count,
           MAX(started_at) AS last_session_at, SUM(pages_turned) AS pages_turned
    FROM current_sessions GROUP BY book_id
), daily_groups AS (
    SELECT date, book_id, SUM(active_seconds) AS active_seconds, COUNT(*) AS session_count
    FROM current_sessions GROUP BY date, book_id
), day_totals AS (
    SELECT date, SUM(active_seconds) AS active_seconds
    FROM current_sessions GROUP BY date
), weekly_groups AS (
    SELECT date(date, 'weekday 0', '-6 days') AS week_start, book_id,
           SUM(active_seconds) AS active_seconds
    FROM current_sessions GROUP BY week_start, book_id
    HAVING SUM(active_seconds) > 0
), current_books AS (
    SELECT ub.book_id, b.title, b.cover_sha256,
           (SELECT MAX(rs.started_at) FROM reading_sessions rs
            WHERE rs.user_id = @user_id AND rs.book_id = ub.book_id) AS last_session_at,
           COALESCE((SELECT json_group_array(name) FROM (
               SELECT a.name FROM book_authors ba JOIN authors a ON a.id = ba.author_id
               WHERE ba.book_id = ub.book_id AND ba.role = 'author' ORDER BY ba.position, a.id
           )), json('[]')) AS authors
    FROM user_books ub JOIN visible_books b ON b.id = ub.book_id
    WHERE ub.user_id = @user_id AND ub.status IN ('reading', 'rereading')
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
), valid_completions AS (
    SELECT fe.*, ROW_NUMBER() OVER (
        PARTITION BY fe.book_id ORDER BY fe.ended_at DESC, fe.started_at DESC
    ) AS position
    FROM finished_events fe
    WHERE fe.started_at IS NOT NULL AND fe.started_at <= fe.ended_at
), latest_completions AS (
    SELECT v.book_id, b.title, v.started_at, v.ended_at,
           COALESCE((SELECT SUM(rs.active_seconds) FROM reading_sessions rs
                     WHERE rs.user_id = @user_id AND rs.book_id = v.book_id
                       AND rs.started_at >= v.started_at AND rs.started_at <= v.ended_at), 0) AS active_seconds
    FROM valid_completions v JOIN visible_books b ON b.id = v.book_id
    WHERE v.position = 1
), started_candidates AS (
    SELECT rc.book_id, rc.started_at AS at
    FROM reading_cycles rc JOIN visible_books b ON b.id = rc.book_id
    WHERE rc.user_id = @user_id AND rc.started_at >= @start AND rc.started_at < @end
    UNION ALL
    SELECT ub.book_id, ub.started_at
    FROM user_books ub JOIN visible_books b ON b.id = ub.book_id
    WHERE ub.user_id = @user_id AND ub.status = 'reading'
      AND ub.started_at >= @start AND ub.started_at < @end
    UNION ALL
    SELECT first_sessions.book_id, first_sessions.first_at
    FROM (
        SELECT book_id, MIN(started_at) AS first_at
        FROM reading_sessions WHERE user_id = @user_id GROUP BY book_id
    ) first_sessions JOIN visible_books b ON b.id = first_sessions.book_id
    WHERE first_sessions.first_at >= @start AND first_sessions.first_at < @end
), all_history_sessions AS (
    SELECT rs.seq, rs.book_id, rs.started_at,
           LAG(rs.started_at) OVER (PARTITION BY rs.book_id ORDER BY rs.started_at, rs.seq) AS previous_at
    FROM reading_sessions rs WHERE rs.user_id = @user_id
), return_candidates AS (
    SELECT h.book_id, b.title, h.started_at, h.previous_at
    FROM all_history_sessions h JOIN visible_books b ON b.id = h.book_id
    WHERE h.started_at >= @start AND h.started_at < @end AND h.previous_at IS NOT NULL
), history_percentages AS (
    SELECT rs.seq, rs.book_id, rs.started_at, rs.start_percentage, rs.end_percentage,
           LAG(rs.started_at) OVER (PARTITION BY rs.book_id ORDER BY rs.started_at, rs.seq) AS previous_at,
           LAG(rs.end_percentage) OVER (PARTITION BY rs.book_id ORDER BY rs.started_at, rs.seq) AS previous_end,
           LAG(rs.start_percentage) OVER (PARTITION BY rs.book_id ORDER BY rs.started_at, rs.seq) AS previous_start
    FROM reading_sessions rs WHERE rs.user_id = @user_id
), progress_candidates AS (
    SELECT h.book_id, b.title, h.started_at, h.start_percentage, h.end_percentage,
           h.previous_at, h.previous_end, h.previous_start
    FROM history_percentages h JOIN visible_books b ON b.id = h.book_id
    WHERE h.started_at >= @start AND h.started_at < @end
), book_rows AS (
    SELECT t.book_id, b.title, t.active_seconds, t.session_count, t.pages_turned,
           t.last_session_at,
           (SELECT r.date FROM ranked r WHERE r.book_id = t.book_id AND r.last_position = 1) AS last_read,
           (SELECT r.start_percentage FROM ranked r WHERE r.book_id = t.book_id AND r.first_position = 1) AS progress_start,
           (SELECT r.end_percentage FROM ranked r WHERE r.book_id = t.book_id AND r.last_position = 1) AS progress_end,
           COALESCE((SELECT rp.percentage FROM reading_progress rp
                     WHERE rp.user_id = @user_id AND rp.book_id = t.book_id),
                    (SELECT r.end_percentage FROM ranked r WHERE r.book_id = t.book_id AND r.last_position = 1)) AS latest_percentage,
           COALESCE((SELECT json_group_array(name) FROM (
               SELECT a.name FROM book_authors ba JOIN authors a ON a.id = ba.author_id
               WHERE ba.book_id = t.book_id AND ba.role = 'author' ORDER BY ba.position, a.id
           )), json('[]')) AS authors,
           CASE WHEN b.cover_sha256 IS NOT NULL THEN '/api/v1/books/' || t.book_id || '/cover' END AS cover_url
    FROM book_totals t JOIN visible_books b ON b.id = t.book_id
)
SELECT
    COALESCE((SELECT json_group_array(json_object(
        'book_id', r.book_id, 'title', r.title, 'authors', json(r.authors),
        'cover_url', r.cover_url, 'last_read', r.last_read,
        'last_session_at', r.last_session_at, 'active_seconds', r.active_seconds,
        'session_count', r.session_count, 'pages_turned', r.pages_turned,
        'progress_start', r.progress_start, 'progress_end', r.progress_end,
        'latest_percentage', r.latest_percentage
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
        'date', d.date, 'book_id', d.book_id, 'active_seconds', d.active_seconds,
        'session_count', d.session_count
    )) FROM (
        SELECT * FROM daily_groups ORDER BY date, active_seconds DESC, book_id
    ) d), json('[]')) AS daily,
    COALESCE((SELECT json_group_array(json_object(
        'book_id', c.book_id, 'title', c.title, 'authors', json(c.authors),
        'cover_url', CASE WHEN c.cover_sha256 IS NOT NULL THEN '/api/v1/books/' || c.book_id || '/cover' END,
        'last_session_at', c.last_session_at
    )) FROM (
        SELECT * FROM current_books
        ORDER BY last_session_at IS NULL, last_session_at DESC, book_id
    ) c), json('[]')) AS current,
    COALESCE((SELECT json_group_array(json_object(
        'book_id', book_id, 'title', title, 'started_at', started_at, 'ended_at', ended_at,
        'active_seconds', active_seconds
    )) FROM (SELECT * FROM latest_completions ORDER BY book_id) f), json('[]')) AS finished_events,
    COALESCE((SELECT json_group_array(json_object(
        'book_id', c.book_id, 'title', b.title, 'at', c.at
    )) FROM started_candidates c JOIN visible_books b ON b.id = c.book_id), json('[]')) AS started_events,
    COALESCE((SELECT json_group_array(json_object(
        'book_id', book_id, 'title', title, 'started_at', started_at, 'previous_at', previous_at
    )) FROM return_candidates), json('[]')) AS returned_events,
    COALESCE((SELECT json_group_array(json_object(
        'book_id', book_id, 'title', title, 'started_at', started_at,
        'start_percentage', start_percentage, 'end_percentage', end_percentage,
        'previous_at', previous_at, 'previous_end', previous_end, 'previous_start', previous_start
    )) FROM (SELECT * FROM progress_candidates ORDER BY book_id, started_at) pc), json('[]')) AS progress_events,
    json_object(
        'longest_session_seconds', COALESCE((SELECT MAX(active_seconds) FROM current_sessions), 0),
        'most_read_day', json((SELECT json_object('date', date, 'active_seconds', active_seconds)
                               FROM day_totals WHERE active_seconds > 0
                               ORDER BY active_seconds DESC, date LIMIT 1)),
        'focus_percent', (SELECT CASE WHEN SUM(active_seconds) > 0
            THEN 100.0 * MAX(active_seconds) / SUM(active_seconds) END
            FROM (SELECT SUM(active_seconds) AS active_seconds FROM current_sessions GROUP BY book_id)),
        'weekly', json(COALESCE((SELECT json_group_array(json_object(
            'week_start', week_start, 'book_id', book_id, 'active_seconds', active_seconds
        )) FROM (
            SELECT * FROM weekly_groups ORDER BY week_start, active_seconds DESC, book_id
        ) w), json('[]')))
    ) AS rhythm;
