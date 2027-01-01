# Server plugins in Broka 13

A signed bundle can add an HTTP page, JSON endpoints, form actions, an optional site widget and publication rules while the Go service is running. Installation, updates and removal use the same verified catalog as themes. Upgrade the host before upgrading packages from v12. The [package repository](https://github.com/Broka-org/Broka-Packages) contains working implementations.

| Bundle | Access | Data and behavior |
|---|---|---|
| [notebook](https://github.com/Broka-org/Broka-Packages/tree/main/plugins/notebook) | Member | Private notes in three sections per user, clearable through the form |
| [bulletin](https://github.com/Broka-org/Broka-Packages/tree/main/plugins/bulletin) | Public, administrator writes | Bilingual announcement, read-only widget and `/x/bulletin/feed` JSON endpoint |
| [editorial-policy](https://github.com/Broka-org/Broka-Packages/tree/main/plugins/editorial-policy) | Publication hook | Checks minimum body length in bytes for non-admin topics and published articles |

## Build and install

1. Place `package.json`, `server.lua` and any templates in `plugins/<id>/` in the package repository. Set the kind to `plugin`, use `forum` as the stable wire target for Broka and list every file. Increment `Revision` on every change.
2. Run `go run ./cmd/broka-sign -mode check -packages ../broka-packages` in the host checkout. Review the implementation, rights, retention and dependencies before [offline signing](distribution.md).
3. Publish a higher signed package catalog version. Refresh the extension list in Brokaver or the product's administration screen. Install the selected revision. A database epoch invalidates each host's in-memory snapshot on subsequent requests. Existing requests can finish on their old snapshot.
4. Remove dependents before providers. Removal disables routes, assets, widgets and hooks. Stored plugin data survives removal for reinstalls. Clear sensitive data first. Account deletion cascades to per-user rows. Account exports include those rows even when the plugin is inactive.

## Contract

The entry point is a Lua chunk. Return a table with string maps `meta`, `view` and an optional replacement `save`. No global functions or standard libraries are loaded. Each invocation has fresh globals.

| Input | Meaning |
|---|---|
| `request.event` | `describe`, `page`, `widget`, `beforeTopic`, `beforeReply`, `beforeArticle` or a host adapter operation |
| `request.role` | `guest`, `member` or `admin` |
| `request.product`, `request.uid`, `request.lang` | Host product, decimal user ID and current language for pages and widgets |
| `request.method`, `request.path` | Page method and suffix after `/x/<id>/` |
| `request.view` | Widget surface on `feed`, `thread`, `home` or `article` |
| `form` | Page query or POST parameters, excluding CSRF and return URL. Publication hooks get only the selected fields supplied by the host. |
| `state` | Package-specific string map. Pages default to signed-in user storage. Site storage is shared. |

Return `meta.api="1"` on `describe`. To add a page, provide `page.html` and set `meta.access` to `public`, `member` or `admin`. Set `meta.storage="site"` for shared state. Only administrators can write shared state. Set `meta.widget="on"` with site storage for a read-only widget. A widget uses the same template with `.Widget` set to true and receives no CSRF token. Widget failures omit the widget. Use `meta.beforeTopic="on"`, `meta.beforeReply="on"` or `meta.beforeArticle="on"` to subscribe to publication checks.

On subsequent calls set `meta.decision` to `allow`, `reject` (422), `forbid` (403) or `missing` (404). An invalid program result cannot authorize a request. Native checks still apply. Returning `meta.format="json"` on a page sends only `view` as a JSON object with private, no-store caching. HTML uses Go contextual escaping. The page template receives `.View`, `.Language`, `.Base`, `.Widget`, `.Revision` and `.CSRF`. POST forms must include `csrf` and `revision`. Successful HTML writes redirect to the page root.

Writes replace one JSONB object inside a transaction with a row lock and catalog epoch check. Return no `save` for reads. Form payloads have up to 48 fields and 16 KiB of field data. State maps have at most 256 keys and 64 KiB of serialized data. The 48 KiB source cap and per-call budget of 200,000 VM CPU units, 2 MiB of VM memory and 100 ms limit interpreter work. At most 32 invocations run concurrently per process. These are interpreter limits, not whole-process resource guarantees.

## Trust boundaries

Only the signing authority can approve packages. No arbitrary SQL, OS, file or network bindings are exposed to Lua. Signed client scripts have the application's origin privileges. Treat templates and scripts as trusted code. Keep signing keys offline. Scope access at the host and avoid secrets in plugin state. Site state may be public and personal state is visible to database operators.

Legacy routes, SQL contracts, payments and adapter jobs are maintained in [Broka Plugins](https://github.com/Broka-org/Broka-Plugins/tree/main/backend). The publisher builds separate Linux amd64 processes from the reviewed SDK and plugin controllers. Engine packages have `Engine: true` in the signed index. Each product shares one native process across enabled native packages. The process handles regular product requests while enabled, including the applicable authentication and access checks. The host retains package management, static files and a health endpoint. A signed native process has the same privileges as the application. Review code and key ownership accordingly. New platform capabilities that change the underlying protocol or shared database schema can still require an SDK or database migration.
