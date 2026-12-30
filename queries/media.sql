-- name: CreateMedia :one
INSERT INTO media (project_id, kind, storage_key, content_type, size_bytes, position)
VALUES ($1, $2, $3, $4, $5, (SELECT COALESCE(MAX(position) + 1, 0) FROM media WHERE project_id = $1))
RETURNING id, project_id, kind, storage_key, content_type, size_bytes, position, created_at;

-- name: ListMediaByProject :many
SELECT id, project_id, kind, storage_key, content_type, size_bytes, position, created_at
FROM media
WHERE project_id = $1
ORDER BY position, id;

-- name: GetMedia :one
SELECT id, project_id, kind, storage_key, content_type, size_bytes, position, created_at
FROM media
WHERE id = $1;

-- name: DeleteMedia :exec
DELETE FROM media
WHERE id = $1 AND project_id = $2;
