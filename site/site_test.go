package site

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func findHTML(t *testing.T) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".html") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk site: %v", err)
	}
	if len(files) == 0 {
		t.Fatalf("no html files found in site")
	}
	return files
}

var (
	hrefPattern   = regexp.MustCompile(`(?:href|src)="([^"]+)"`)
	linkPattern   = regexp.MustCompile(`<link rel="stylesheet" href="([^"]+)">`)
	codePattern   = regexp.MustCompile(`<div class="code" data-lang="[^"]+"><span class="lang">[^<]+</span><button class="copy">copy</button><pre>`)
	anchorPattern = regexp.MustCompile(`href="#([^"]+)"`)
	idPattern     = regexp.MustCompile(`id="([^"]+)"`)
)

func TestInternalLinksResolve(t *testing.T) {
	for _, file := range findHTML(t) {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		html := string(data)
		base := filepath.Dir(file)
		for _, match := range hrefPattern.FindAllStringSubmatch(html, -1) {
			target := match[1]
			if strings.HasPrefix(target, "http") || strings.HasPrefix(target, "#") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			clean := strings.Split(target, "#")[0]
			if clean == "" {
				continue
			}
			candidate := filepath.Join(base, filepath.FromSlash(clean))
			if strings.HasSuffix(clean, "/") {
				candidate = filepath.Join(candidate, "index.html")
			}
			if _, err := os.Stat(candidate); err != nil {
				t.Errorf("%s: unresolved link %q: %v", file, target, err)
			}
		}
	}
}

func TestStylesheetLink(t *testing.T) {
	for _, file := range findHTML(t) {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		matches := linkPattern.FindStringSubmatch(string(data))
		if matches == nil {
			t.Errorf("%s: no stylesheet link found", file)
			continue
		}
		base := filepath.Dir(file)
		candidate := filepath.Join(base, filepath.FromSlash(matches[1]))
		if _, err := os.Stat(candidate); err != nil {
			t.Errorf("%s: stylesheet not found at %q: %v", file, matches[1], err)
		}
	}
}

func TestAnchorsResolve(t *testing.T) {
	for _, file := range findHTML(t) {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		html := string(data)
		ids := make(map[string]bool)
		for _, match := range idPattern.FindAllStringSubmatch(html, -1) {
			ids[match[1]] = true
		}
		for _, match := range anchorPattern.FindAllStringSubmatch(html, -1) {
			if !ids[match[1]] {
				t.Errorf("%s: unresolved anchor #%s", file, match[1])
			}
		}
	}
}

func TestCodeBlocksHaveCopyButtons(t *testing.T) {
	for _, file := range findHTML(t) {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		html := string(data)
		blocks := strings.Count(html, `class="code"`)
		if blocks == 0 {
			continue
		}
		matched := len(codePattern.FindAllString(html, -1))
		if matched != blocks {
			t.Errorf("%s: %d of %d code blocks are missing a language label, copy button, or pre body", file, blocks-matched, blocks)
		}
	}
}

var siblingSiteLinks = []string{
	"brickbay.github.io/bricks-css",
	"brickbay.github.io/bricks-html",
	"brickbay.github.io/bricks-js",
	"brickbay.github.io/bricks-react",
}

func TestSharedSiteChrome(t *testing.T) {
	for _, file := range findHTML(t) {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		html := string(data)
		if !strings.Contains(html, "https://github.com/brickbay/bricks-go") {
			t.Errorf("%s: missing bricks-go GitHub link", file)
		}
		for _, link := range siblingSiteLinks {
			if strings.Contains(html, link) {
				t.Errorf("%s: should not link to sibling site %s", file, link)
			}
		}
		if !strings.Contains(html, `id="theme-toggle"`) {
			t.Errorf("%s: missing light/dark theme toggle", file)
		}
		if !strings.Contains(html, `localStorage.getItem("bb-theme")`) {
			t.Errorf("%s: missing pre-paint theme script", file)
		}
		if !strings.Contains(html, `data-bb-theme`) {
			t.Errorf("%s: missing data-bb-theme handling", file)
		}
	}
}

func TestThemeStylesheetAndScript(t *testing.T) {
	css, err := os.ReadFile(filepath.Join("assets", "site.css"))
	if err != nil {
		t.Fatalf("read site.css: %v", err)
	}
	for _, marker := range []string{
		`[data-bb-theme="dark"]`,
		`prefers-color-scheme: dark`,
		`data-bb-theme="light"`,
	} {
		if !strings.Contains(string(css), marker) {
			t.Errorf("site.css: missing theme marker %q", marker)
		}
	}
	js, err := os.ReadFile(filepath.Join("assets", "docs.js"))
	if err != nil {
		t.Fatalf("read docs.js: %v", err)
	}
	for _, marker := range []string{`bb-theme`, `theme-toggle`, `data-bb-theme`} {
		if !strings.Contains(string(js), marker) {
			t.Errorf("docs.js: missing theme marker %q", marker)
		}
	}
}

func TestBrickbayLogoAssets(t *testing.T) {
	rootLogo, err := os.ReadFile(filepath.Join("..", "assets", "logo.svg"))
	if err != nil {
		t.Fatalf("read repo logo: %v", err)
	}
	for _, asset := range []string{
		filepath.Join("assets", "logo.svg"),
		filepath.Join("assets", "mark.svg"),
	} {
		got, err := os.ReadFile(asset)
		if err != nil {
			t.Fatalf("read %s: %v", asset, err)
		}
		if string(got) != string(rootLogo) {
			t.Errorf("%s: should match the shared Brickbay logo", asset)
		}
	}
	home, err := os.ReadFile("index.html")
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	if !strings.Contains(string(home), `src="assets/logo.svg"`) {
		t.Errorf("index.html: missing shared Brickbay hero mark")
	}
}
