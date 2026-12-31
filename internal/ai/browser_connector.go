package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mxschmitt/playwright-go"
)

// BrowserConnector owns one persistent headless Chromium context. It is a
// trusted server-side capability exposed only to roles assigned browser_action.
type BrowserConnector struct {
	mu      sync.Mutex
	pw      *playwright.Playwright
	ctx     playwright.BrowserContext
	page    playwright.Page
	profile string
	files   string
}

type browserActionArgs struct {
	Action   string `json:"action"`
	URL      string `json:"url,omitempty"`
	Selector string `json:"selector,omitempty"`
	Pixels   int    `json:"pixels,omitempty"`
	Filename string `json:"filename,omitempty"`
}

func NewBrowserConnector(profileDir, downloadDir string) *BrowserConnector {
	return &BrowserConnector{profile: profileDir, files: downloadDir}
}

func (b *BrowserConnector) Handler(ctx context.Context, _ Role, raw json.RawMessage) (any, error) {
	var args browserActionArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, fmt.Errorf("decode browser action: %w", err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.ensureStarted(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch strings.ToLower(strings.TrimSpace(args.Action)) {
	case "navigate":
		if err := validatePublicHTTPURL(ctx, args.URL); err != nil {
			return nil, err
		}
		resp, err := b.page.Goto(args.URL, playwright.PageGotoOptions{WaitUntil: playwright.WaitUntilStateDomcontentloaded, Timeout: playwright.Float(45000)})
		if err != nil {
			return nil, fmt.Errorf("navigate: %w", err)
		}
		status := 0
		if resp != nil {
			status = resp.Status()
		}
		state := b.pageState("navigate")
		state["http_status"] = status
		return state, nil
	case "click":
		if strings.TrimSpace(args.Selector) == "" {
			return nil, errors.New("selector is required for click")
		}
		if err := b.page.Locator(args.Selector).Click(playwright.LocatorClickOptions{Timeout: playwright.Float(15000)}); err != nil {
			return nil, fmt.Errorf("click %q: %w", args.Selector, err)
		}
		return b.pageState("click"), nil
	case "scroll":
		pixels := args.Pixels
		if pixels == 0 {
			pixels = 700
		}
		if pixels > 5000 {
			pixels = 5000
		}
		if pixels < -5000 {
			pixels = -5000
		}
		if _, err := b.page.Evaluate("pixels => window.scrollBy(0, pixels)", pixels); err != nil {
			return nil, fmt.Errorf("scroll: %w", err)
		}
		return b.pageState("scroll"), nil
	case "screenshot":
		if err := os.MkdirAll(b.files, 0700); err != nil {
			return nil, err
		}
		name := safeFilename(args.Filename, "browser-page.png")
		path := filepath.Join(b.files, name)
		if _, err := b.page.Screenshot(playwright.PageScreenshotOptions{Path: playwright.String(path), FullPage: playwright.Bool(true)}); err != nil {
			return nil, fmt.Errorf("screenshot: %w", err)
		}
		return map[string]any{"action": "screenshot", "path": path}, nil
	case "download":
		if err := validatePublicHTTPURL(ctx, args.URL); err != nil {
			return nil, err
		}
		return b.download(ctx, args.URL, args.Filename)
	default:
		return nil, fmt.Errorf("unsupported browser action %q", args.Action)
	}
}

func (b *BrowserConnector) ensureStarted() error {
	if b.page != nil {
		return nil
	}
	if err := os.MkdirAll(b.profile, 0700); err != nil {
		return err
	}
	if err := os.MkdirAll(b.files, 0700); err != nil {
		return err
	}
	pw, err := playwright.Run()
	if err != nil {
		return fmt.Errorf("start Playwright driver (install browser with playwright install chromium): %w", err)
	}
	browserContext, err := pw.Chromium.LaunchPersistentContext(b.profile, playwright.BrowserTypeLaunchPersistentContextOptions{Headless: playwright.Bool(true), AcceptDownloads: playwright.Bool(true), Args: []string{"--disable-dev-shm-usage"}})
	if err != nil {
		_ = pw.Stop()
		return fmt.Errorf("launch headless Chromium: %w", err)
	}
	pages := browserContext.Pages()
	var page playwright.Page
	if len(pages) > 0 {
		page = pages[0]
	} else {
		page, err = browserContext.NewPage()
		if err != nil {
			_ = browserContext.Close()
			_ = pw.Stop()
			return err
		}
	}
	b.pw, b.ctx, b.page = pw, browserContext, page
	return nil
}

func (b *BrowserConnector) pageState(action string) map[string]any {
	title, _ := b.page.Title()
	text, _ := b.page.Locator("body").InnerText(playwright.LocatorInnerTextOptions{Timeout: playwright.Float(5000)})
	if len(text) > 20000 {
		text = text[:20000]
	}
	links, _ := b.page.Evaluate(`() => Array.from(document.querySelectorAll('a[href]')).slice(0,100).map(a => ({text:(a.innerText||a.getAttribute('aria-label')||'').trim().slice(0,300), url:a.href}))`)
	images, _ := b.page.Evaluate(`() => Array.from(document.images).slice(0,100).map(i => ({alt:i.alt||'', url:i.currentSrc||i.src, width:i.naturalWidth, height:i.naturalHeight}))`)
	return map[string]any{"action": action, "url": b.page.URL(), "title": title, "page_text": text, "links": links, "images": images}
}

func (b *BrowserConnector) download(ctx context.Context, rawURL, filename string) (any, error) {
	cookies, err := b.ctx.Cookies(rawURL)
	if err != nil {
		return nil, fmt.Errorf("read browser session cookies: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	for _, c := range cookies {
		req.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value, Path: c.Path, Domain: c.Domain, Secure: c.Secure, HttpOnly: c.HttpOnly})
	}
	client := &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		return validatePublicHTTPURL(ctx, req.URL.String())
	}}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("download returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > 50<<20 {
		return nil, errors.New("download exceeds 50 MiB limit")
	}
	if err := os.MkdirAll(b.files, 0700); err != nil {
		return nil, err
	}
	name := safeFilename(filename, filepath.Base(resp.Request.URL.Path))
	if name == "." || name == "/" || name == "" {
		name = "download.bin"
	}
	path := filepath.Join(b.files, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, (50<<20)+1))
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(path)
		return nil, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(path)
		return nil, closeErr
	}
	if n > 50<<20 {
		_ = os.Remove(path)
		return nil, errors.New("download exceeds 50 MiB limit")
	}
	return map[string]any{"action": "download", "path": path, "filename": name, "size_bytes": n, "content_type": resp.Header.Get("Content-Type"), "source_url": rawURL}, nil
}

func safeFilename(input, fallback string) string {
	name := strings.TrimSpace(input)
	if name == "" {
		name = strings.TrimSpace(fallback)
	}
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\\|?*`, r) {
			return '-'
		}
		return r
	}, name)
	if name == "" || name == "." {
		return "download.bin"
	}
	return name
}

// Reject non-public destinations before navigation/download. Production
// deployment must additionally enforce outbound network policy at the host/container.
func validatePublicHTTPURL(ctx context.Context, raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("only http/https URLs are allowed")
	}
	if u.User != nil || u.Hostname() == "" {
		return errors.New("URL credentials and empty hosts are not allowed")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || host == "metadata.google.internal" {
		return errors.New("private and local destinations are blocked")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return fmt.Errorf("resolve destination host: %w", err)
	}
	if len(ips) == 0 {
		return errors.New("destination host has no IP addresses")
	}
	for _, ip := range ips {
		if ip.IP.IsPrivate() || ip.IP.IsLoopback() || ip.IP.IsLinkLocalUnicast() || ip.IP.IsLinkLocalMulticast() || ip.IP.IsUnspecified() {
			return errors.New("private and local destinations are blocked")
		}
	}
	return nil
}

func (b *BrowserConnector) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	var first error
	if b.ctx != nil {
		if err := b.ctx.Close(); err != nil {
			first = err
		}
	}
	if b.pw != nil {
		if err := b.pw.Stop(); err != nil && first == nil {
			first = err
		}
	}
	b.ctx, b.pw, b.page = nil, nil, nil
	return first
}
