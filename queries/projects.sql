-- name: CreateProject :one
INSERT INTO projects (user_id, title, description)
VALUES ($1, $2, $3)
RETURNING id, user_id, title, description, created_at, updated_at;

-- name: GetProject :one
SELECT p.id, p.user_id, p.title, p.description, p.created_at, p.updated_at, u.name AS author_name
FROM projects p
JOIN users u ON u.id = p.user_id
WHERE p.id = $1;

-- name: UpdateProject :one
UPDATE projects
SET title = $2, description = $3, updated_at = now()
WHERE id = $1 AND user_id = $4
RETURNING id, user_id, title, description, created_at, updated_at;

-- name: DeleteProject :exec
DELETE FROM projects
WHERE id = $1 AND user_id = $2;

-- name: ListProjects :many
SELECT p.id, p.title, p.description, p.created_at, u.name AS author_name
FROM projects p
JOIN users u ON u.id = p.user_id
ORDER BY p.created_at DESC, p.id DESC;
