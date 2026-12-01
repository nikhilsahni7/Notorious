# Tracing Bot admin

A separate Next.js application for managing the Telegram bot. It does not share the Knotorious web login or main application database. The private API runs inside the bot process on `127.0.0.1:8092`; the Next.js app proxies `/admin-api/` to it. Do not expose port 8092 publicly.

## Sign-in

Only Telegram IDs configured in the bot’s `ADMIN_IDS` can sign in. An administrator enters their numeric ID, then receives a one-time eight-digit code in their private chat with the bot. The code expires in five minutes, is single-use and has an attempt limit. Sign-in requests are rate-limited. Sessions last eight hours; cookies are HttpOnly for the session, SameSite Strict and Secure over HTTPS. State-changing requests require the exact configured Origin and a session-bound CSRF token. Sign-out revokes the server-side session. Admins must have sent `/start` to the bot first.

## Data and auditing

User, plan, payment, quota and search-history views use the bot database and existing payment rules. Review, approval, rejection, plan and account changes are transactional and audited; Telegram notifications are best effort and the UI reports delivery failures. Pending payment references and plan snapshots are checked again inside the transaction, so stale details cannot be approved. Replacing an active plan requires explicit confirmation and retains today’s usage.

Search inputs use the bot’s existing encrypted history key; history and result views are audited. Older search results cannot be reconstructed if they were already deleted. When the panel is enabled, results for new successful searches are encrypted and retained for seven days by default. Set `WEB_ADMIN_RESULT_RETENTION_DAYS` to `0` to disable the archive, or a number from `1` to `90`; expired records are cleaned on startup and hourly. The stored admin archive contains the fields actually displayed, with the same length bounds, not full raw records. Customer CSV access still expires at midnight IST. Retention applies only to future searches after the panel is enabled.

Telegram display names are saved when users next message the bot. Users may voluntarily add, update or remove contact details through **Contact details** or `/profile`. Phone and email are encrypted using the history key; exact-value lookup uses keyed hashes. These details are not identity-verified. A shared Telegram contact is accepted only when Telegram identifies it as the sender's own contact. The admin can search by name, Telegram ID, username, exact phone or exact email.

## Local testing

For an isolated all-in-one Docker setup, copy `telegram-bot/.env.test.example` to
`telegram-bot/.env.test`, fill in a separate test bot token and administrator ID,
and generate the requested test-only secrets. From `telegram-bot`, run
`docker compose --project-name notorious-local-test --env-file .env.test -f compose.local-test.yaml up -d --build`.
The database is separate, the panel is at `http://localhost:3002`, and the
required `LOCAL_TEST_USER_IDS` restriction must include every account used for
testing. Polling acknowledges and skips updates from other accounts. The dummy
UPI address must never be paid; the separate database uses the normal payment
workflow so the web panel can review test orders. Search needs an independently
configured local search service; without it searches are unavailable.

1. Use a separate **test bot token**. A Telegram token must not be polled locally while the production bot uses a webhook. Make sure your test administrator has sent `/start` to the test bot.
2. Set test credentials, test `ADMIN_IDS` and an alphanumeric `POSTGRES_PASSWORD` in `telegram-bot/.env`. The separate development database starts empty.
3. From `telegram-bot`, run `docker compose -f compose.web-dev.yaml up --build`. The test bot runs in polling mode; the bot admin API is loopback-only at `127.0.0.1:8092`. Full search testing also requires a local search backend listening on port 8081 and the matching search secret.
4. From `telegram-admin`, run `pnpm install` and `pnpm dev`, then visit `http://localhost:3002`. `WEB_ADMIN_ORIGIN` on the bot must exactly match the browser origin, including port; do not use `127.0.0.1` in the browser unless that is configured instead.
5. Enter a configured admin ID and the code delivered to that account. Do not use real payment references for a local test.

## Production preparation

Create DNS and a TLS certificate for a dedicated hostname, and adapt `nginx.example.conf`. Set the exact public origin in the bot’s private production environment as `WEB_ADMIN_ORIGIN=https://your-admin-hostname` and set `WEB_ADMIN_RESULT_RETENTION_DAYS` to the chosen policy. Restart the bot and verify its private listener; it is disabled when the origin is blank. Build and run `compose.production.yaml` on the same host; Next listens on `127.0.0.1:3002`. The Next build proxies to `127.0.0.1:8092`. Use a VPN or additional IP restriction where possible, back up the bot history encryption key and database separately, and never commit either. The current owner database credential previously exposed in chat should be rotated and replaced with a least-privilege application role before broader use.
