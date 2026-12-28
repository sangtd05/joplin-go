# Joplin Server (Go)

A rewrite of the Joplin Server backend in Go, supporting MySQL/MariaDB, PostgreSQL and SQLite.
It implements the Joplin sync protocol (API v1) so that official Joplin clients (desktop,
mobile, CLI) can sync against it, plus user management and notebook sharing.

Reference source used for the rewrite: `../joplin/packages/server` (upstream Joplin Server 3.8.1).

## Layout

```
cmd/joplin-server/        entry point: config, DB, routers, background tasks
internal/config/          environment configuration
internal/apperr/          API error type, HTTP helpers, error codes
internal/store/           database drivers (mysql, postgres, sqlite), schemas, SQL rewriting, transactions, Migrate
internal/joplin/          Joplin item serialization/unserialization, link extraction
internal/storage/         item content storage drivers: database, filesystem, S3
internal/model/           domain logic: users, sessions, items, shares, changes, locks, kv
internal/api/             sync REST API: router, handlers, request context
internal/contentutil/     safe content headers for untrusted resources (MIME allowlist, CSP)
```

## Requirements

- Go 1.22+
- One of:
  - MySQL 8.x (or MariaDB 11+) with a database and a user that has full rights on it
  - PostgreSQL 14+ with a database and a user that has full rights on it
  - SQLite (embedded, no server; the database file path and its directory must be writable)

## Configuration

Environment variables:

- `APP_PORT` (default `22300`)
- `APP_BASE_URL` (default `http://localhost:<port>`)
- `APP_NAME` (default `Joplin Server`)
- `APP_ENV` (`prod` by default, `dev` enables `POST /api/debug` and root deletion)
- `JOPLIN_DB` database URL, same style as the other OpenCloud apps. The scheme selects the backend:
  - `mysql://user:pass@host:3306/joplin` (default port 3306), for example
    `mysql://joplin:secret@db.example.com:3306/joplin`
  - `postgres://user:pass@host:5432/joplin` or `postgresql://...`, for example
    `postgres://joplin:secret@db.example.com:5432/joplin?sslmode=disable`
  - `sqlite:///var/lib/joplin/joplin.db` (absolute path), `sqlite://data/joplin.db` (relative path)
    or `sqlite:joplin.db`; `:memory:` is also accepted.
  Takes priority over the two options below.
- `JOPLIN_DB_DRIVER` database driver when `JOPLIN_DB_DSN` is used: `mysql` (default), `postgres` or `sqlite`.
  A `JOPLIN_DB_DSN` value that is a full `mysql://`, `postgres://`, `postgresql://` or `sqlite:` URL
  also selects the driver from its scheme.
- `JOPLIN_DB_DSN` raw driver DSN. MySQL example:
  `joplin:joplin@tcp(127.0.0.1:3306)/joplin?charset=utf8mb4&collation=utf8mb4_unicode_ci&multiStatements=true`;
  with `JOPLIN_DB_DRIVER=postgres` any pgx DSN or URL works; with `JOPLIN_DB_DRIVER=sqlite` a file path works.
  If not set, the MySQL DSN is built from:
  - `MYSQL_HOST` (default `127.0.0.1`)
  - `MYSQL_PORT` (default `3306`)
  - `MYSQL_USER` (default `joplin`)
  - `MYSQL_PASSWORD` (default `joplin`)
  - `MYSQL_DATABASE` (default `joplin`)
- `DEFAULT_ADMIN_PASSWORD` if set and the `users` table is empty, an admin account
  `admin@localhost` is created with this password on startup
- `API_EMAIL_LOGIN_ENABLED` (default `true`)
- `LOCAL_AUTH_ENABLED` (default `true`)
- `JOPLIN_STORAGE_TYPE` item content storage driver: `database` (default), `filesystem` or `s3`
  (filesystem: `JOPLIN_STORAGE_PATH=/var/lib/joplin`; s3: `JOPLIN_S3_BUCKET`, `JOPLIN_S3_REGION`,
  `JOPLIN_S3_ENDPOINT` optional for AWS, `JOPLIN_S3_ACCESS_KEY`, `JOPLIN_S3_SECRET_KEY`).
  Example for OCI Object Storage S3 compatibility API:
  `JOPLIN_STORAGE_TYPE=s3`, `JOPLIN_S3_BUCKET=joplin`, `JOPLIN_S3_REGION=eu-zurich-1`,
  `JOPLIN_S3_ENDPOINT=https://<namespace>.compat.objectstorage.eu-zurich-1.oci.customer-oci.com`,
  with a Customer Secret Key pair.
- `STORAGE_DRIVER` legacy single-string form (default empty). When set, it wins over the split
  variables above: `Type=Database`, `Type=Filesystem;Path=/var/lib/joplin`, or
  `Type=S3;Bucket=...;Region=...;AccessKeyId=...;SecretAccessKeyId=...;Endpoint=...`.
- `JOPLIN_AUTH_MODE` `local` (default) or `opencloud` (verify passwords against OpenCloud instead of local password hashes)
- `OPENCLOUD_URL` internal OpenCloud base URL used when `JOPLIN_AUTH_MODE=opencloud` (for example `https://opencloud:9200`; note OpenCloud serves HTTPS on 9200, set `OPENCLOUD_TLS_INSECURE=true` for its self-signed internal cert)
- `OPENCLOUD_TLS_INSECURE` (default `false`) skip TLS verification when checking credentials against HTTPS OpenCloud with a self-signed cert
- `JOPLIN_ADMIN_EMAILS` comma separated usernames/emails that should get admin rights when auto-provisioned in opencloud mode

The schema is embedded per backend (`internal/store/schema_mysql.sql`,
`internal/store/schema_postgres.sql`, `internal/store/schema_sqlite.sql`) and created automatically
at startup. SQLite enables WAL and a 5 second busy timeout and limits the pool to one connection;
run a single joplin-go instance per SQLite database file. Schema auto-creation does not migrate
data between backends; switching backends requires a fresh database.

## Content storage

By default item content (note JSON and resource blobs) is stored in the `items.content`
column of the configured database. With `STORAGE_DRIVER` set to Filesystem or S3, new and updated items are written to the
external driver instead, keyed by the internal item UUID; the database keeps only metadata
(`content_storage_id = 2`, `content_size`, empty `content`). Existing rows with
`content_storage_id = 1` stay readable from the database, so you can switch drivers without
downtime. Deleted items are removed from the active external driver. There is no bulk
migration tool for old database-stored content; re-upload items or leave them in the database
until they are updated. When using S3, the bucket must already exist.

## Running behind OpenCloud (delegated auth)

Joplin sync clients only speak the Joplin Server protocol: they post credentials to
`POST /api/sessions` and then send the returned `X-API-AUTH` session token. They cannot use
OpenCloud browser sessions or HTTP Basic auth, so the proxy route must be unprotected and
authentication is delegated to OpenCloud:

- `JOPLIN_AUTH_MODE=opencloud` and `OPENCLOUD_URL` make the server verify the username/password
  from `POST /api/sessions` against OpenCloud with a WebDAV `PROPFIND` request
  (`/remote.php/dav/files/<username>/`, fallback `/webdav/`) using HTTP Basic auth. OpenCloud
  must have `PROXY_ENABLE_BASIC_AUTH=true`.
- On first successful login the matching Joplin user is created automatically (external account,
  random local password, no local login) and mapped in `key_values` under `ocUser::<username>`.
  Use the same identifier (username or email) that OpenCloud knows; different identifiers create
  different Joplin users. Accounts listed in `JOPLIN_ADMIN_EMAILS` become admin.
- Sessions are still Joplin session tokens (12 hour TTL). Password changes or disabling the user
  in OpenCloud take effect on the next login or session expiry.
- Disable local admin bootstrap (`DEFAULT_ADMIN_PASSWORD` is ignored in opencloud mode).
- Rate limiters follow upstream: 10 login requests per minute per IP, 10 distinct failed
  logins per hour per account (reset on success), 50 share invitations per hour per account
  (also counted by `GET /api/users/:id/public_key`), 3 email changes per hour per account,
  and 10 `login_with_code` requests per minute per IP plus 1000 invalid codes per hour globally.

OpenCloud proxy (`config/opencloud/proxy.yaml`):

```yaml
      - endpoint: /joplin/
        backend: http://joplin:22300
        unprotected: true
```

Compose service (`docker-compose.yml`), on the `opencloud-net` network without published ports:

```yaml
  joplin:
    image: ${JOPLIN_IMAGE:-ghcr.io/sangtd05/joplin-go:latest}
    restart: unless-stopped
    environment:
      JOPLIN_DB: ${JOPLIN_DB}
      STORAGE_DRIVER: ${JOPLIN_STORAGE_DRIVER:-}
      JOPLIN_AUTH_MODE: opencloud
      OPENCLOUD_URL: https://opencloud:9200
      OPENCLOUD_TLS_INSECURE: "true"
      JOPLIN_ADMIN_EMAILS: ${JOPLIN_ADMIN_EMAILS:-}
      APP_BASE_URL: ${OC_URL}/joplin
    networks:
      - opencloud-net
```

In Joplin, set sync target Joplin Server with URL `<OC_URL>/joplin` and the OpenCloud
username/password. The server strips the `APP_BASE_URL` path prefix, so both proxied requests
(with prefix) and stripped upstream requests work. Create the `joplin` database and grant the
`ocrss` user rights on it before first start, like the other OpenCloud app databases.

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

CI runs `go vet`, `go test` against MySQL, PostgreSQL and SQLite, and `go build` on pushes and
pull requests; CodeQL analyses Go on pushes, pull requests and weekly; Dependabot updates
Go modules, GitHub Actions and Docker base images.

## Tests

Tests use a real database selected by `TEST_DB`:

```sh
TEST_DB='mysql://joplin:joplin@127.0.0.1:3306/joplin_test' go test ./...
TEST_DB='postgres://joplin:joplin@127.0.0.1:5432/joplin_test?sslmode=disable' go test ./...
TEST_DB='sqlite:///tmp/joplin_test.db' go test ./...
```

Without `TEST_DB` tests default to the local MySQL database
`joplin:joplin@tcp(127.0.0.1:3306)/joplin_test`; a raw MySQL DSN can still be passed with the legacy
`TEST_DSN` variable. For MySQL create the database once and grant access to the test user:

```sql
CREATE DATABASE joplin_test CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
GRANT ALL PRIVILEGES ON joplin_test.* TO 'joplin'@'%';
```

For PostgreSQL create a `joplin_test` database owned by the test user, for example:

```sh
podman run -d --name joplin-pg -p 5433:5432 -e POSTGRES_USER=joplin -e POSTGRES_PASSWORD=joplin -e POSTGRES_DB=joplin_test postgres:17-alpine
```

SQLite tests create a temporary database file per test process and remove it afterwards.

The S3 driver test runs when
`TEST_S3_ENDPOINT`, `TEST_S3_ACCESS_KEY`, `TEST_S3_SECRET_KEY` (and optionally `TEST_S3_REGION`,
`TEST_S3_BUCKET`) are set, against any S3-compatible endpoint such as MinIO, Moto or R2:

```sh
TEST_S3_ENDPOINT=http://127.0.0.1:9000 TEST_S3_ACCESS_KEY=... TEST_S3_SECRET_KEY=... go test ./internal/storage -run TestS3Crud
```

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
- Background jobs: expired session and SSO auth code cleanup (30s), change log compression
  (180 days), hourly `updateTotalSizes` (keeps `users.total_item_size` current for total size
  quotas), daily `processOrphanedItems` (restores `user_items` for items whose owner exists,
  deletes items whose owner is gone, including their storage blobs)

## Not implemented

- Web UI, admin panel, signup, password reset, OAuth2 consent pages
- Published note/notebook HTML rendering (`/shares/:id`)
- Email sending and email confirmation requirement (`mailer.enabled` is always false)
- Stripe/billing, subscriptions, plans
- SAML, LDAP, TOTP MFA and recovery codes
- Transcribe proxy, notifications, tasks, user deletion workflow, API clients
- Rate limiters for signup, password reset and account brute force endpoints (not implemented endpoints)

## License

Apache-2.0. See `LICENSE`.
