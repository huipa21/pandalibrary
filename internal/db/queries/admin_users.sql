-- name: AdminListUsers :many
SELECT * FROM users
WHERE (CAST(sqlc.arg(after_id) AS INTEGER) = 0
   OR username > sqlc.arg(after_username) COLLATE NOCASE
   OR (username = sqlc.arg(after_username) COLLATE NOCASE AND id > sqlc.arg(after_id)))
  AND (CAST(sqlc.arg(search) AS TEXT) = ''
    OR ((CAST(sqlc.arg(category) AS TEXT) = 'all' OR sqlc.arg(category) = 'username') AND instr(lower(username), lower(sqlc.arg(search))) > 0)
    OR ((sqlc.arg(category) = 'all' OR sqlc.arg(category) = 'display_name') AND instr(lower(display_name), lower(sqlc.arg(search))) > 0)
    OR ((sqlc.arg(category) = 'all' OR sqlc.arg(category) = 'role') AND instr(lower(role), lower(sqlc.arg(search))) > 0)
    OR ((sqlc.arg(category) = 'all' OR sqlc.arg(category) = 'locale') AND instr(lower(locale), lower(sqlc.arg(search))) > 0))
ORDER BY username COLLATE NOCASE, id
LIMIT sqlc.arg(page_limit);

-- name: AdminCountEnabled :one
SELECT count(*) FROM users WHERE role = 'admin' AND disabled = 0;

-- name: AdminUpdateUser :one
UPDATE users
SET username = ?, display_name = ?, email = ?, role = ?, locale = ?, disabled = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: AdminDeleteUser :exec
DELETE FROM users WHERE id = ?;

-- name: AdminRevokeAppPasswords :exec
DELETE FROM app_passwords WHERE user_id = ?;

-- name: AdminOwnedPublicLibraries :many
SELECT l.id, l.name
FROM libraries l
JOIN library_access la ON la.library_id = l.id
WHERE la.user_id = sqlc.arg(user_id)
  AND la.role = 'owner'
  AND l.kind = 'public'
  AND l.deleted_at IS NULL
ORDER BY l.name COLLATE NOCASE, l.id;

-- name: AdminCountPrivateBooks :one
SELECT count(*) FROM books
WHERE owner_id = sqlc.arg(user_id) AND visibility = 'private';

-- name: AdminDeletePersonalLibraryBooks :exec
DELETE FROM books
WHERE library_id = (
    SELECT id FROM libraries
    WHERE personal_owner_id = sqlc.arg(user_id) AND kind = 'personal'
)
OR (owner_id = sqlc.arg(user_id) AND visibility = 'private');

-- name: AdminDeletePersonalLibrary :exec
DELETE FROM libraries
WHERE personal_owner_id = sqlc.arg(user_id) AND kind = 'personal';
