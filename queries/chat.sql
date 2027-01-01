-- name: GetOrCreateConversation :one
INSERT INTO conversations (project_id, recruiter_id)
VALUES ($1, $2)
ON CONFLICT (project_id, recruiter_id)
DO UPDATE SET project_id = EXCLUDED.project_id
RETURNING id, project_id, recruiter_id, created_at;

-- name: GetConversation :one
SELECT c.id, c.project_id, c.recruiter_id, c.created_at,
       p.title AS project_title, p.user_id AS owner_id,
       owner.name AS owner_name, recruiter.name AS recruiter_name
FROM conversations c
JOIN projects p ON p.id = c.project_id
JOIN users owner ON owner.id = p.user_id
JOIN users recruiter ON recruiter.id = c.recruiter_id
WHERE c.id = $1;

-- name: ListConversationsForUser :many
SELECT c.id, c.project_id, c.recruiter_id, p.title AS project_title, p.user_id AS owner_id,
       owner.name AS owner_name, recruiter.name AS recruiter_name,
       COALESCE(lm.body, '')::text AS last_message,
       COALESCE(lm.created_at, c.created_at)::timestamptz AS last_activity_at
FROM conversations c
JOIN projects p ON p.id = c.project_id
JOIN users owner ON owner.id = p.user_id
JOIN users recruiter ON recruiter.id = c.recruiter_id
LEFT JOIN LATERAL (
    SELECT body, created_at
    FROM messages
    WHERE conversation_id = c.id
    ORDER BY id DESC
    LIMIT 1
) lm ON true
WHERE c.recruiter_id = $1 OR p.user_id = $1
ORDER BY last_activity_at DESC, c.id DESC;

-- name: CreateMessage :one
INSERT INTO messages (conversation_id, sender_id, body)
VALUES ($1, $2, $3)
RETURNING id, conversation_id, sender_id, body, created_at;

-- name: ListMessages :many
SELECT m.id, m.conversation_id, m.sender_id, m.body, m.created_at,
       u.name AS sender_name
FROM messages m
JOIN users u ON u.id = m.sender_id
WHERE m.conversation_id = $1
ORDER BY m.created_at ASC, m.id ASC;
