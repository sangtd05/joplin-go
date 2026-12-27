# Joplin Server (Go + MySQL)

A rewrite of the Joplin Server backend in Go, using MySQL instead of PostgreSQL/SQLite.
It implements the Joplin sync protocol (API v1) so that official Joplin clients (desktop,
mobile, CLI) can sync against it, plus user management and notebook sharing.

Reference source used for the rewrite: `../joplin/packages/server` (upstream Joplin Server 3.8.1).

## Layout

```
cmd/joplin-server/        entry point: config, DB, routers, background tasks
internal/config/          environment configuration
internal/apperr/          API error type, HTTP helpers, error codes
internal/store/           MySQL connection, embedded schema, transactions, Migrate
internal/joplin/          Joplin item serialization/unserialization, link extraction
internal/model/           domain logic: users, sessions, items, shares, changes, locks, kv
internal/api/             sync REST API: router, handlers, request context
internal/contentutil/     safe content headers for untrusted resources (MIME allowlist, CSP)
```

## Requirements

- Go 1.22+
- MySQL 8.x (or MariaDB 11+) with a database and a user that has full rights on it

## Configuration

Environment variables:

- `APP_PORT` (default `22300`)
- `APP_BASE_URL` (default `http://localhost:<port>`)
- `APP_NAME` (default `Joplin Server`)
- `APP_ENV` (`prod` by default, `dev` enables `POST /api/debug` and root deletion)
- `JOPLIN_DB_DSN` full MySQL DSN, for example
  `joplin:joplin@tcp(127.0.0.1:3306)/joplin?charset=utf8mb4&collation=utf8mb4_unicode_ci&multiStatements=true`
  If not set, the DSN is built from:
  - `MYSQL_HOST` (default `127.0.0.1`)
  - `MYSQL_PORT` (default `3306`)
  - `MYSQL_USER` (default `joplin`)
  - `MYSQL_PASSWORD` (default `joplin`)
  - `MYSQL_DATABASE` (default `joplin`)
- `DEFAULT_ADMIN_PASSWORD` if set and the `users` table is empty, an admin account
  `admin@localhost` is created with this password on startup
- `API_EMAIL_LOGIN_ENABLED` (default `true`)
- `LOCAL_AUTH_ENABLED` (default `true`)

The schema (`internal/store/schema.sql`) is embedded and created automatically at startup.

## Run

```sh
go build -o joplin-server ./cmd/joplin-server
DEFAULT_ADMIN_PASSWORD=adminpass ./joplin-server
```

Then in Joplin: Synchronisation target = Joplin Server, URL `http://localhost:22300`,
email `admin@localhost`, password `adminpass`.

## Container image

A container image is built on GitHub Actions and published to GitHub Container Registry
when a version tag is pushed:

```sh
git tag v0.1.0
git push origin v0.1.0
```

Image: `ghcr.io/sangtd05/joplin-go` (tags: `latest`, `0.1.0`, `0.1`, `0`, `sha-<commit>`; linux/amd64 and linux/arm64).

```sh
docker run -d --name joplin-server -p 22300:22300 \
  -e JOPLIN_DB_DSN='joplin:joplin@tcp(mysql:3306)/joplin?charset=utf8mb4&collation=utf8mb4_unicode_ci&multiStatements=true' \
  -e APP_BASE_URL=https://joplin.example.com \
  ghcr.io/sangtd05/joplin-go:latest
```

CI runs `go vet` and `go test` against a MySQL service container on pushes and pull
requests; CodeQL analyses Go on pushes, pull requests and weekly; Dependabot updates
Go modules, GitHub Actions and Docker base images.

## Tests

Tests use a real MySQL database. Create it once and grant access to the test user:

```sql
CREATE DATABASE joplin_test CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
GRANT ALL PRIVILEGES ON joplin_test.* TO 'joplin'@'%';
```

Run:

```sh
go test ./...
```

Override the test database with `TEST_DSN` if needed.

## Implemented

API endpoints:

- `GET /api/ping`
- `POST /api/sessions` (email/password and application credentials)
- `GET /api/login_with_code/:id`
- `GET /api/application_auth/:id`
- `GET /api/items/:id`, `DELETE /api/items/:id`
- `GET /api/items/:id/content`, `PUT /api/items/:id/content`
- `GET /api/items/:id/delta`
- `GET /api/items/:id/children`
- `PUT /api/batch_items`, `DELETE /api/batch_items`
- `POST /api/batch` (returns "Not enabled", same as upstream)
- `GET /api/locks`, `POST /api/locks`, `DELETE /api/locks/:id`
- `POST /api/events` (`syncStart` no-op)
- `GET /api/shares`, `POST /api/shares`, `GET /api/shares/:id`, `DELETE /api/shares/:id`
- `GET /api/shares/:id/users`, `POST /api/shares/:id/users`
- `GET /api/share_users`, `PATCH /api/share_users/:id`, `DELETE /api/share_users/:id`
- `GET /api/users`, `POST /api/users`, `GET /api/users/:id`, `PATCH /api/users/:id`, `DELETE /api/users/:id`
- `GET /api/users/:id/public_key`
- `POST /api/debug` (`clearKeyValues`, `clearDatabase`, dev only)

Behavior matched with upstream:

- Joplin item serialization/unserialization (notes, folders, resources, tags, note-tags, master keys, revisions)
- Item content stored in `items.content`; `share_id` and `jop_share_id` handling, linked resources (`item_resources`)
- Access model via `user_items`, shares (`Folder`, `Note`, `PublishedFolder`) and `share_users`
- Delta sync with `changes_2` (create/update/delete fan-out per share member, change compression, cursor, `has_more`, resync on invalid cursor)
- Locks stored per user in `key_values` (`locks::<user_id>`), sync/exclusive semantics with 3 minute TTL
- Batch upload/download responses and per-item error envelopes
- Passwords hashed with bcrypt; sessions with `X-API-AUTH` header
- Share propagation is done synchronously when items or shares change (instead of the upstream background `updateSharedItems3` task)
- Owner reassignment when an item is moved out of a share
- Background cleanup of expired sessions and SSO auth codes

## Not implemented

- Web UI, admin panel, signup, password reset, OAuth2 consent pages
- Published note/notebook HTML rendering (`/shares/:id`)
- Email sending and email confirmation requirement (`mailer.enabled` is always false)
- Stripe/billing, subscriptions, plans
- SAML, LDAP, TOTP MFA and recovery codes
- Transcribe proxy, notifications, tasks, user deletion workflow, API clients
- Rate limiters (login brute force, share invitations, email changes)
