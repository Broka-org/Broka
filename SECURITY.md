# Security

Before making a repository public, its owner should enable private vulnerability reporting or publish a monitored private contact. This distribution has no hosted disclosure inbox. Report sensitive issues directly to the operator of the affected installation over a private channel. Include the revision, deployment topology, observed impact and a minimal reproduction on a disposable instance. Redact secrets and user data. Avoid public issue trackers for unpatched issues.

## Deployment checklist

* Give each deployment an independent database role and secret set. Test restoration before migration. The conversations plugin shares the Broka account and data boundary.
* Use public HTTPS URLs and verified database TLS off host. Restrict inbound ports to your proxy. Rate limits use the immediate peer by default. Set BROKA_TRUSTED_PROXIES only to narrow CIDR ranges for reverse proxies that always overwrite X-Real-IP. Never accept client-supplied headers unchanged. Apply per-client limits at a trusted edge, including connection counts, SSE and upload sizes. Configure proxy streaming for live chat.
* Avoid logging tokens, invite URLs, request bodies, TURN credentials or private staging exports. Keep the installer on loopback. Restrict PostgreSQL and S3 to service accounts.
* Keep uploads, backups, SMTP queues, chat and audit logs under an explicit retention policy. A hidden post or removed chat line can still exist in storage. Test restore and read permissions.
* Run dependency checks, a current vulnerability scan, a backup recovery exercise and workload-specific validation in an isolated environment before production rollout.

## Access control

The [staff desk](internal/forum/desk.go) checks the rights of both the acting member and report recipient. See the [schema](internal/store/024.sql) for primary account protection and audience checks. Use member accounts with delegated rights for scoped responsibilities. Moderators have global report access. File managers are trusted to inspect private files. Anonymous submissions retain the authenticated author in PostgreSQL for abuse control.

The [migration tool](internal/transfer/transfer.go) stores source records containing personal data. Apply the same retention and access controls to these rows, staged exports, old databases and backups. New categories start restricted. Keep the instance offline until access rules have been reviewed.

## Encrypted conversations

* Use HTTPS with trusted client code, a separate strong passphrase and manual fingerprint verification via another channel. First contact relies on trust on first use. A malicious code publisher, browser extension or compromised endpoint can read plaintext. The protocol has no independent cryptographic audit, forward secrecy or post-compromise recovery.
* Message text from the supplied client is encrypted before transmission. The service sees participant IDs, group titles, timestamps, routing and size. Pre-upgrade plaintext history and backups persist. Set a separate retention policy for them. Avoid logging bodies or using third-party analytics on these pages.
* An authenticated user may download their encrypted key backup. If the backup is exposed, its protection depends on passphrase strength. There is no administrator reset of message keys. Opting into browser storage keeps unlocked keys beyond sign-out. Lock and forget keys on every origin before surrendering a device.
* On encrypted pages, the signed engine serves the browser code. Optional assets must match a reviewed SHA-384 allowlist. An origin compromise can still expose keys and drafts. Treat all scripts on this origin as trusted code, including any extensions on other pages with access to persistent browser storage.
* Calls use WebRTC. The server sees game state, invitations when rooms are used, and signaling metadata. A direct connection can expose network addresses to peers. Use an operator-controlled TURN REST relay to require relay-only transport. Room membership is based on possession of an invite and a valid account. Never publish private invites.

## Verifiable boundaries for the distribution

| Boundary | Enforcement in source | Residual risk |
|---|---|---|
| Package origin | [Catalog](internal/catalog/catalog.go) verifies an Ed25519 signature, constrained names, size and SHA-256. [Setup](cmd/broka-setup/main.go) rejects a non-increasing service version, stores the receipt and verifies the binary at startup. | First installer authenticity and protection of the signing seed are operator responsibilities. A new empty installation has no previous high-water mark. There is no automated key rotation or transparency log. |
| Extensions | [Panel](internal/library/library.go) requires administrative rights and an approved package type. The [runtime](internal/library/packages.go) verifies signatures, revision pins, target compatibility, dependency closure and content hashes on install. It verifies stored receipts when loading a snapshot after a restart or database epoch change. The [Lua host](internal/library/runtime.go) provides fresh globals, bounded resources, user or site storage and no network, package loader or OS bindings. Host SQL and ACLs remain authoritative. Only [approved query digests](https://github.com/Broka-org/Broka-Plugins/blob/main/backend/overlay/internal/library/contracts.go) can supply parameterized reads. | The interpreter shares the Go process. These quotas cannot replace package review or OS isolation. Signed JavaScript runs with origin privileges. Administrators must trust the publisher. A cached verified snapshot can outlive a disk change until its epoch changes or the process restarts. Review the publisher, release pipeline and code. Do not delegate signing to unreviewed contributors. A compromised web server can change what browsers receive. |
| Community | [Request middleware](internal/forum/app.go), [audience checks](internal/store/024.sql), [file access](internal/forum/assets.go) and [moderation](internal/forum/desk.go) | Server operators can access stored posts and account metadata. |
| Conversations | [Browser code](https://github.com/Broka-org/Broka-Plugins/blob/main/backend/overlay/web/static/conversations.js), [envelope verification](https://github.com/Broka-org/Broka-Plugins/blob/main/backend/overlay/internal/sealed/envelope.go) and [operations](docs/release-19.md) | Metadata, historical plaintext, key custody and the browser origin remain in scope. |
| Lab | The separately deployed research service separates studies, uses authenticated encryption and requires explicit consent. Invitation and session tokens are hashed. | Model weights can reveal vocabulary. Server compromise, client compromise and backups are outside the online deletion guarantee. Never repurpose an enrollment for another study. |
| Object storage | [Local and cloud playback](internal/library/library.go), [offload](internal/library/offload.go), [edge authentication](edge/worker.mjs) and [CDN signing](internal/library/cdn.go) enforce visibility before issuing short-lived access. | Previously issued links may work for up to 90 seconds. An external media host sees network metadata and sets its own access policy. Restrict logs and use private buckets. |

Build with the documented Go toolchain and compare SHA-256 against a trusted release manifest. Run go mod verify and go vet through make check. Use a current govulncheck database for source and binary scanning. Evaluate account recovery, object access, multi-user permissions, expiration, withdrawal and disaster recovery in a separate staging environment before processing sensitive data. These are implementation checks and operational assumptions. They do not establish a formal proof of security.

## Native extension trust

The [dispatch layer](internal/engine/dispatch.go) verifies a signed catalog and executable digest before launching a per-product process. The [installer](internal/library/packages.go) stores the signed receipt and binary in the package transaction. A native engine is trusted with product credentials, network access, and incoming requests. Review the [engine sources](https://github.com/Broka-org/Broka-Plugins/tree/main/backend), reproduce the build and protect the offline signing key. The Lua quota and API restrictions do not apply to a native process. Keep the signing key offline. GitHub only receives the signed catalog, checksums and assets.

## Independent database merges

Import only trusted, administrator-controlled snapshots. The archive key authenticates the manifest and must arrive over a separate trusted channel. Confidentiality and integrity depend on keeping that key private. Confirm the original digest independently. Never share an archive, its key, an MFA key or extracted COPY files in a public issue.

Use the [merge checklist](docs/release-20.md). A preview runs a real transaction and rolls back. Lock writers, verify a restorable full backup and rehearse on a disposable copy. A source database controls its content, password hashes and MFA enrollment. A merge creates separate accounts, strips imported staff privileges, expires operational authority by leaving sessions and grants in the archive, and resets AI consent. Application authorization uses destination IDs. Original numeric IDs are retained for signed message validation and vault access. A release signature authenticates the software only. Independently verify snapshot provenance.
