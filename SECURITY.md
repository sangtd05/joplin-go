# Security Policy

## Supported Versions

Only the latest released version of joplin-go receives security fixes.

| Version | Supported |
| ------- | --------- |
| latest  | yes       |
| older   | no        |

## Reporting a Vulnerability

Please report security issues privately, not in public issues or pull requests.

- Preferred: open a private vulnerability report through GitHub Security Advisories for this repository.
- Alternative: email sangtd@sangtd.net with a description, reproduction steps, and affected version.

Expect an initial reply within a few days. Once a fix is released, the advisory will be published and the reporter credited unless anonymity is requested.

## Scope

In scope: the Go server code in `cmd/` and `internal/`, the sync API, authentication and session handling, share access control, item serialization and content handling.

Out of scope: vulnerabilities in third-party dependencies that are already reported upstream, issues in the reference upstream Joplin Server code, and deployments that skip TLS or expose the service without a reverse proxy.

## Hardening Notes for Operators

- Run the server behind a TLS-terminating reverse proxy and set `APP_BASE_URL` to the public HTTPS URL.
- Do not expose MySQL to the internet.
- Keep the default admin password empty in production and create accounts with strong passwords.
- Back up the MySQL database regularly; notes and resources are stored in it.
