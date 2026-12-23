# Sightline dashboard

## Local development

From `application/app`, run

```sh
bun install
bun run dev
```

## Deploy to Cloudflare Workers

Use `application/app` as the project root. Set `VITE_RELAY_API_URL` in the build variables to your relay's public HTTPS endpoint, for example `https://api.example.com`. Leave it unset when the dashboard and API share an origin.

Build with `bun run build`. The `sightline` worker serves the generated `dist` directory using the settings in [wrangler.jsonc](wrangler.jsonc).

## Site and contact settings

The dashboard runs at the current origin by default. To serve the marketing pages on a separate domain, set `VITE_MARKETING_HOST` to its bare hostname and `VITE_DASHBOARD_URL` to the dashboard's full origin. The marketing host and its `www` subdomain send sign-in links to that origin.

Set `VITE_WHATSAPP_NUMBER` with a country code or `VITE_CONTACT_EMAIL` for contact requests. WhatsApp takes precedence when both are present. Without a destination, the site disables submission.

Set `VITE_SOURCE_URL` to the public source for the exact build before serving it to remote users. The login page, settings and site footer display this link alongside the credits and license notices. These variables are public and take effect at build time.
