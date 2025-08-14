package main

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/chromedp/chromedp"
)

const (
	novelPageURLFormat     = "https://www.pixiv.net/novel/show.php?id=%s"
	mainSelector           = "main.sc-8d5ac044-7"
	nextButtonSelector     = `div[direction="next"] button`
	elementWaitTimeout     = 10 * time.Second
	novelNavigationTimeout = 30 * time.Second
	pageTurnDelay          = 1500 * time.Millisecond
)

type novelPageData struct {
	Title    string
	UserName string
	Content  template.HTML
}

type novelScraper struct {
	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
}

var scraper = &novelScraper{}

func handleNovel(w http.ResponseWriter, r *http.Request) {
	novelID := r.PathValue("novelID")
	title, userName, content, err := scraper.fetch(novelID)
	if err != nil {
		log.Println(err)
		renderError(w, fmt.Sprintf("ページの解析に失敗しました: %s", err))
		return
	}
	renderPage(w, "novel.html", novelPageData{
		Title:    title,
		UserName: userName,
		Content:  template.HTML(content),
	})
}

func (s *novelScraper) fetch(novelID string) (string, string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ctx, err := s.browserContext()
	if err != nil {
		return "", "", "", err
	}
	if err := chromedp.Do(ctx); err != nil {
		return "", "", "", err
	}

	pageURL := fmt.Sprintf(novelPageURLFormat, url.PathEscape(novelID))
	fmt.Printf("Fetching novel ID: %s\n", novelID)

	if err := runSteps(ctx, novelNavigationTimeout, chromedp.Navigate(pageURL)); err != nil {
		return "", "", "", err
	}
	if err := waitForJS(ctx, "!!document.querySelector('title')", elementWaitTimeout); err != nil {
		return "", "", "", err
	}

	pageTitle, err := runAction(ctx, elementWaitTimeout, chromedp.Title())
	if err != nil {
		return "", "", "", err
	}
	title, userName := parsePageTitle(pageTitle)

	var content strings.Builder
	pageCount := 1
	for {
		fmt.Printf("Processing page %d...\n", pageCount)

		mainExpr := fmt.Sprintf("!!document.querySelector(%q)", mainSelector)
		if err := waitForJS(ctx, mainExpr, elementWaitTimeout); err != nil {
			return "", "", "", err
		}

		pageHTML, err := runAction(ctx, elementWaitTimeout, chromedp.OuterHTML(chromedp.CSS("html")))
		if err != nil {
			return "", "", "", err
		}

		doc, err := goquery.NewDocumentFromReader(strings.NewReader(pageHTML))
		if err != nil {
			return "", "", "", err
		}

		main := doc.Find(mainSelector).First()
		if main.Length() > 0 {
			if pageCount > 1 {
				fmt.Fprintf(&content, `<hr style="margin: 2em 0; border-top: 1px dashed #ccc;"><p style="text-align:center; color:#888;">- %d -</p>`, pageCount)
			}
			content.WriteString(extractTags(main))
		}

		next := doc.Find(nextButtonSelector).First()
		if next.Length() == 0 {
			fmt.Println("Next button not found. Reached the last page.")
			break
		}
		if _, disabled := next.Attr("disabled"); disabled {
			fmt.Println("Next button is disabled. Reached the last page.")
			break
		}
		if err := runSteps(ctx, elementWaitTimeout, chromedp.Click(chromedp.CSS(nextButtonSelector))); err != nil {
			return "", "", "", err
		}
		pageCount++
		time.Sleep(pageTurnDelay)
	}

	result := content.String()
	if strings.TrimSpace(result) == "" {
		return "", "", "", errors.New("本文コンテンツの取得に失敗しました。")
	}
	return title, userName, result, nil
}

// extractTags mirrors BeautifulSoup's unwrap of span.text-count followed by
// str(tag) for every h2 and p inside the novel body container.
func extractTags(main *goquery.Selection) string {
	var out strings.Builder
	main.Find("h2, p").Each(func(_ int, tag *goquery.Selection) {
		tag.Find("span.text-count").Each(func(_ int, span *goquery.Selection) {
			if inner, err := span.Html(); err == nil {
				span.ReplaceWithHtml(inner)
			}
		})
		if tagHTML, err := goquery.OuterHtml(tag); err == nil {
			out.WriteString(tagHTML)
		}
	})
	return out.String()
}

func (s *novelScraper) browserContext() (context.Context, error) {
	if s.ctx != nil {
		return s.ctx, nil
	}

	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.WindowSize(1920, 1080),
		chromedp.UserAgent(userAgent),
	)
	if path := findChrome(); path != "" {
		opts = append(opts, chromedp.ExecPath(path))
	}

	allocCtx, allocCancel := chromedp.NewExecAllocator(context.Background(), opts...)
	ctx, cancel := chromedp.NewContext(allocCtx)
	s.ctx = ctx
	s.cancel = func() {
		cancel()
		allocCancel()
	}
	return ctx, nil
}

func (s *novelScraper) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
		s.ctx = nil
	}
}

// findChrome supports an explicit CHROME_PATH before falling back to common
// system browser names; chromedp's own lookup handles anything still missing.
func findChrome() string {
	if path := os.Getenv("CHROME_PATH"); path != "" {
		return path
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	return ""
}

func waitForJS(ctx context.Context, expression string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		ok, err := runAction(ctx, 2*time.Second, chromedp.Evaluate[bool](expression))
		if err == nil && ok {
			return nil
		}
		if time.Now().After(deadline) {
			if err != nil {
				return err
			}
			return fmt.Errorf("要素の待機がタイムアウトしました: %s", expression)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func runSteps(ctx context.Context, timeout time.Duration, steps ...chromedp.Action[chromedp.Void]) error {
	timeoutCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return chromedp.Do(timeoutCtx, steps...)
}

func runAction[T any](ctx context.Context, timeout time.Duration, action chromedp.Action[T]) (T, error) {
	timeoutCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return chromedp.Run(timeoutCtx, action)
}

func parsePageTitle(pageTitle string) (string, string) {
	titleString := strings.ReplaceAll(pageTitle, " - pixiv", "")
	parts := strings.Split(titleString, " - ")
	title := strings.TrimSpace(parts[0])
	userName := "不明"
	if len(parts) > 1 {
		userName = strings.TrimSpace(strings.ReplaceAll(parts[1], "の小説", ""))
	}
	return title, userName
}
