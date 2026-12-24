# Security policy

Budgestify holds financial data, so security reports are very welcome.

## Reporting a vulnerability

Please **do not open a public issue**. Report it privately through a
[GitHub security advisory](https://github.com/Rombond/budgestify/security/advisories/new). Include the version or
commit, the steps to reproduce, and the impact you expect.

You will get an answer within a week. Fixes are released as soon as possible, and you will be credited in the release
notes unless you prefer otherwise.

## Supported versions

Budgestify is in alpha: only the latest `develop` build is supported.

## Scope

In scope: the server, the web app, the Docker image built from this repository, and the iOS and Android apps.
Out of scope: your reverse proxy, your identity provider, and third-party services such as Plaid.

## Hardening notes for self-hosters

- Run it behind HTTPS and set `BUDGESTIFY_TRUST_PROXY=true`; the proxy must keep the public `Host` header.
- Keep registration closed (the default) and invite people.
- Back up consistent copies of the database (`BUDGESTIFY_BACKUP_DIR` or `budgestify backup`, see `docs/self-hosting.md`), not the live
  file, and keep `budgestify.key` in another place: the two together open the bank tokens.
