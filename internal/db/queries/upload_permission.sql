-- name: CatalogHasUploadRole :one
SELECT EXISTS (
    SELECT 1 FROM library_access la
    JOIN libraries l ON l.id = la.library_id
    WHERE la.user_id = sqlc.arg(user_id)
      AND la.role IN ('owner', 'editor')
      AND l.kind = 'public'
      AND l.deleted_at IS NULL
);
