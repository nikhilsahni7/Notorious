# Bot admin design

## Product

- The dashboard helps a bot administrator spot pending payments and manage user access.
- The primary task is reviewing a payment against an independently verified bank receipt.
- Access is limited to configured Telegram administrator IDs, authenticated with a short-lived one-time code.
- Real data comes from the bot database. Empty, error, loading and expired-result states are explicit.
- Plan edits preserve existing payment snapshots and users' assigned allowances.
- Destructive or access-changing actions show a confirmation and are audited.

## Reference

- Reference: [66qrcode admin payments overview](https://66qrcode.com/) — compact sidebar, scan-friendly payment rows, status labels and a clear top action. The app uses its own neutral surfaces, type scale and accent.

## Layout

- Desktop: 240px sidebar, 64px header, 32px content inset, 4-column summary.
- Small screens: off-canvas navigation, 16px inset, 2-column summary, horizontally scrollable tables.
- One accent for navigation and actions; semantic status colors; 12/14/16px typography.
