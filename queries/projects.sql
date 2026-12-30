-- name: CreateProject :one
INSERT INTO projects (user_id, title, description)
VALUES ($1, $2, $3)
RETURNING id, user_id, title, description, created_at, updated_at;

-- name: GetProject :one
SELECT p.id, p.user_id, p.title, p.description, p.created_at, p.updated_at,
       u.name AS author_name, u.email AS author_email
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
SELECT p.id, p.title, p.description, p.created_at, u.name AS author_name,
       COALESCE(m.id, 0)::bigint AS media_id,
       COALESCE(m.kind, '')::text AS media_kind
FROM projects p
JOIN users u ON u.id = p.user_id
LEFT JOIN LATERAL (
    SELECT id, kind
    FROM media
    WHERE project_id = p.id
    ORDER BY position ASC, id ASC
    LIMIT 1
) m ON true
WHERE sqlc.arg(query)::text = ''
   OR p.title ILIKE '%' || sqlc.arg(query)::text || '%'
   OR p.description ILIKE '%' || sqlc.arg(query)::text || '%'
   OR u.name ILIKE '%' || sqlc.arg(query)::text || '%'
ORDER BY p.created_at DESC, p.id DESC
LIMIT sqlc.arg(limit_count)::bigint;
