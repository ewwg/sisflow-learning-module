# Content Provider: headless browser connector

This change adds one generic AI tool, `browser_action`, assigned only to the
`content_provider` role. It uses a persistent headless Chromium profile and
supports `navigate`, `click`, `scroll`, `screenshot`, and `download`.

## Dependency and runtime

Add the Go dependency to the repository's existing `go.mod`:

```sh
go get github.com/playwright-community/playwright-go
```

Install the Playwright browser driver and Chromium using the installation
instructions for the selected playwright-go release, then ensure the server
process can execute the driver and Chromium. The browser profile is stored in
`data/ai/browser-profile`; downloaded files are stored in
`data/content-provider/downloads`.

Apply migration `20261231_07_content_provider_browser_connector.sql` after the
existing `20261231_06` migration.

## Important limits of this first implementation

- Browser actions are serialized through one persistent page/profile.
- `download` accepts a direct HTTP(S) file URL and reuses cookies from the
  browser session. It does not yet implement multi-file batch downloads.
- The first-login/user-consent UI is not included. Do not put passwords in AI
  prompts or chat. A separate secure session-provisioning flow is required
  before authenticated sites can be onboarded safely.
- CAPTCHA, paywalls, and access controls are not bypassed.
- URL checks reject private/local IP destinations for direct navigation and
  downloads. Production deployment must additionally enforce outbound network
  restrictions at the container/host firewall because page subresources and
  browser-initiated navigations need network-level SSRF protection too.
- Browser profile and download directory contain sensitive session/filesystem
  data; restrict OS permissions and backups accordingly.

The source archive used to prepare this patch did not include `go.mod` or
`go.sum`, so the dependency could not be pinned and this patch was not built or
run against the full repository. Run `gofmt`, `go test ./internal/ai ./cmd/server`,
and a real Tumblr smoke test in the Go 1.26 project checkout.
