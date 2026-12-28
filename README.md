# Taskboard

A multi-tenant task board built with Gin, Inertia (Gonertia), React, Vite and
SQLite.

- Accounts with email and password
- Workspaces with owner, admin and member roles, and invitation links
- A task board with priorities, due dates, assignees, search and drag and drop
- Free plan limits, with a Pro plan billed through Stripe

## Run locally

Needs Go 1.26+ and Node.js.

```powershell
npm.cmd install
npm.cmd run build
go run .
```

Open http://localhost:8080 and create an account. The database is created at
`data/app.db`.

While working on the frontend, run `npm.cmd run watch` in a second terminal and
reload the page after each change. Restart the Go server to pick up a new asset
version.

## Checks

```powershell
npm.cmd run typecheck
npm.cmd run build
go test ./...
```

The Go tests need the frontend build and are skipped without it.

## Configuration

Set through environment variables.

| Variable | Default | Purpose |
| --- | --- | --- |
| `ADDR` | `:8080` | Listen address |
| `APP_URL` | `http://localhost:8080` | Public address, used in links. Cookies are marked Secure when it starts with `https://` |
| `DATABASE_PATH` | `data/app.db` | SQLite file |
| `STRIPE_SECRET_KEY` | | Stripe API key |
| `STRIPE_PRICE_ID` | | Recurring price for the Pro plan, charged per workspace |
| `STRIPE_WEBHOOK_SECRET` | | Signing secret of the webhook endpoint |

Set all three Stripe variables or none. Without them, upgrades are disabled.

### Stripe

1. Create a product with a recurring price and copy the price ID.
2. Turn on the customer portal in the Stripe dashboard.
3. Add a webhook endpoint at `<APP_URL>/webhooks/stripe` for
   `checkout.session.completed` and `customer.subscription.created`,
   `.updated` and `.deleted`. Locally, use
   `stripe listen --forward-to localhost:8080/webhooks/stripe`.

## Layout

| File | Contents |
| --- | --- |
| `app.go` | Routes, access control, rendering |
| `store.go` | Schema, migrations, queries, plan limits |
| `auth.go`, `workspaces.go`, `tasks.go`, `billing.go` | Handlers |
| `resources/js` | React pages and components |

## Not included yet

- Email: invitation links are copied by hand, addresses are not verified, and
  there is no password reset.
- Deleting accounts or workspaces, and transferring ownership.
- Running several server instances: SQLite and the login throttle are local to
  one process. Behind a reverse proxy, also set the trusted proxies in `app.go`,
  or every visitor will share one IP address.
