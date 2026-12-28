-- name: CreateUser :one
INSERT INTO users (email, password_hash, name, role)
VALUES ($1, $2, $3, $4)
RETURNING id, email, name, role;

-- name: GetUserByEmail :one
SELECT id, email, password_hash, name, role
FROM users
WHERE email = $1;
