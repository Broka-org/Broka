# Contributing to Broka

Build with Go 1.26 and PostgreSQL 17 with pg_trgm. Run `make check build` and refresh the translation catalog with `python3 tools/catalog.py > docs/language-template.json` after changing interface strings.

Keep the initial database free of accounts and editorial content. Keep local configuration, credentials, generated reports, fixtures, screenshots and validation tools outside the application source. Verify changes in a disposable installation, including upgrades from the preceding version. Describe the expected outcome and how it was checked in the contribution.

Document new configuration in .env.example and the appropriate deployment guide. Explain migration and rollback implications. Verify Persian and English, both text directions, mobile layouts and keyboard access. Preserve the license and update third-party notices for new dependencies. Send sensitive findings privately as described in [SECURITY.md](SECURITY.md).

Review optional packages separately from the Go applications. Keep the package sources in a sibling broka-packages checkout. Submit the package descriptor, license, source and a description of its permissions and supported interfaces. No private key belongs in Git or in a contribution build. The maintainer reviews changes and signs a release outside the pull request workflow. See [distribution](docs/distribution.md), [media delivery](docs/media-storage.md) and [research consent](docs/lab.md).

Run `go run ./cmd/broka-sign -mode check -packages ../broka-packages` to validate the independent [package tree](https://github.com/Broka-org/Broka-Packages) against this checkout without signing anything. Run `python3 tools/catalog.py ../broka-packages` to include extension messages in a translation export. Core CI uses the core-only translation file. Keep query changes and their reviewed host contract changes in coordinated pull requests. Authors must account for ACLs, privacy filters, bind parameters and query cost before updating an allowlist.
