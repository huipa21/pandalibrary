-- name: AuthCountUsers :one
SELECT count(*) FROM users;

-- name: AuthGetUserByUsername :one
SELECT id, username, display_name, password_hash, role, locale, disabled, created_at, updated_at, email, must_change_password
FROM users
WHERE username = ? COLLATE NOCASE;

-- name: AuthGetUserByID :one
SELECT id, username, display_name, password_hash, role, locale, disabled, created_at, updated_at, email, must_change_password
FROM users
WHERE id = ?;

-- name: AuthCreateUser :one
INSERT INTO users (username, display_name, email, password_hash, role, locale, created_at, updated_at, must_change_password)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, username, display_name, password_hash, role, locale, disabled, created_at, updated_at, email, must_change_password;

-- name: AuthUpdatePassword :exec
UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?;

-- name: AuthSetPasswordState :exec
UPDATE users SET password_hash = ?, must_change_password = ?, updated_at = ? WHERE id = ?;

-- name: AuthChangeOwnPassword :execrows
UPDATE users
SET password_hash = sqlc.arg(new_password_hash), must_change_password = 0, updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id) AND password_hash = sqlc.arg(current_password_hash);

-- name: AuthUpdateProfile :exec
UPDATE users SET display_name = ?, email = ?, locale = ?, updated_at = ? WHERE id = ?;

-- name: AuthSetUserDisabled :exec
UPDATE users SET disabled = ?, updated_at = ? WHERE id = ?;

-- name: AuthCreateSession :exec
INSERT INTO sessions (token_hash, user_id, created_at, expires_at, last_seen_at, user_agent, ip)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: AuthGetSession :one
SELECT users.id, users.username, users.display_name, users.email, users.role, users.locale, users.disabled,
       users.must_change_password, sessions.expires_at, sessions.last_seen_at,
       sessions.private_shelf_unlocked
FROM sessions
JOIN users ON users.id = sessions.user_id
WHERE sessions.token_hash = ?;

-- name: AuthSetSessionPrivateShelfUnlocked :exec
UPDATE sessions
SET private_shelf_unlocked = sqlc.arg(private_shelf_unlocked)
WHERE token_hash = sqlc.arg(token_hash);

-- name: AuthLockUserSessions :exec
UPDATE sessions SET private_shelf_unlocked = 0 WHERE user_id = ?;

-- name: AuthTouchSession :exec
UPDATE sessions
SET last_seen_at = ?, expires_at = ?
WHERE token_hash = ? AND last_seen_at <= ?;

-- name: AuthDeleteSession :exec
DELETE FROM sessions WHERE token_hash = ?;

-- name: AuthRevokeUserSessions :exec
DELETE FROM sessions WHERE user_id = ?;

-- name: AuthListAppPasswords :many
SELECT id, user_id, kind, label, created_at, last_used_at
FROM app_passwords
WHERE user_id = ?
ORDER BY created_at DESC, id DESC;

-- name: AuthCreateAppPassword :one
INSERT INTO app_passwords (user_id, kind, label, secret_hash, created_at)
VALUES (?, ?, ?, ?, ?)
RETURNING id, user_id, kind, label, created_at, last_used_at;

-- name: AuthGetAppPasswordByID :one
SELECT id, user_id, kind, label, secret_hash, created_at, last_used_at
FROM app_passwords
WHERE id = ? AND user_id = ?;

-- name: AuthDeleteAppPassword :exec
DELETE FROM app_passwords WHERE id = ? AND user_id = ?;

-- name: AuthGetAppPasswordByHash :one
SELECT app_passwords.id, app_passwords.user_id, app_passwords.kind, app_passwords.label,
       users.username, users.role, users.disabled, users.must_change_password
FROM app_passwords
JOIN users ON users.id = app_passwords.user_id
WHERE app_passwords.secret_hash = ? AND app_passwords.kind = ?;

-- name: AuthTouchAppPassword :exec
UPDATE app_passwords SET last_used_at = ? WHERE id = ?;
