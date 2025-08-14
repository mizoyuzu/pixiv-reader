package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const searchAPIURLFormat = "https://www.pixiv.net/ajax/search/novels/%s?word=%s&order=date_d&mode=all&p=%d"

type novel struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	UserName  string `json:"userName"`
	WordCount int    `json:"wordCount"`
}

type searchAPIResponse struct {
	Error   bool           `json:"error"`
	Message *string        `json:"message"`
	Body    *searchAPIBody `json:"body"`
}

type searchAPIBody struct {
	Novel *searchAPINovel `json:"novel"`
}

type searchAPINovel struct {
	Data  *[]novel `json:"data"`
	Total *int     `json:"total"`
}

type searchPageData struct {
	Novels      []novel
	Query       string
	CurrentPage int
	HasNext     bool
	Total       int
	PrevURL     string
	NextURL     string
}

func handleSearch(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	query := params.Get("q")
	page := 1
	if raw := params.Get("p"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			page = n
		}
	}

	if query == "" {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	encoded := quoteQuery(query)
	apiURL := fmt.Sprintf(searchAPIURLFormat, encoded, encoded, page)

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, apiURL, nil)
	if err != nil {
		log.Println(err)
		renderError(w, fmt.Sprintf("検索中にエラーが発生しました: %s", err))
		return
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Println(err)
		renderError(w, fmt.Sprintf("検索中にエラーが発生しました: %s", err))
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		kind := "Client Error"
		if resp.StatusCode >= 500 {
			kind = "Server Error"
		}
		err := fmt.Errorf("%d %s: %s for url: %s", resp.StatusCode, kind, http.StatusText(resp.StatusCode), apiURL)
		log.Println(err)
		renderError(w, fmt.Sprintf("検索中にエラーが発生しました: %s", err))
		return
	}

	var data searchAPIResponse
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		log.Println(err)
		renderError(w, fmt.Sprintf("検索中にエラーが発生しました: %s", err))
		return
	}

	if data.Error {
		message := "不明なエラー"
		if data.Message != nil {
			message = *data.Message
		}
		renderError(w, "APIエラー: "+message)
		return
	}

	if data.Body == nil || data.Body.Novel == nil || data.Body.Novel.Data == nil || data.Body.Novel.Total == nil {
		err := errors.New("APIレスポンスの形式が不正です")
		log.Println(err)
		renderError(w, fmt.Sprintf("検索中にエラーが発生しました: %s", err))
		return
	}

	novels := *data.Body.Novel.Data
	total := *data.Body.Novel.Total

	renderPage(w, "search.html", searchPageData{
		Novels:      novels,
		Query:       query,
		CurrentPage: page,
		HasNext:     page*60 < total,
		Total:       total,
		PrevURL:     searchURL(query, page-1),
		NextURL:     searchURL(query, page+1),
	})
}

// quoteQuery mirrors Python's urllib.parse.quote, whose default safe character is "/".
func quoteQuery(s string) string {
	quoted := url.QueryEscape(s)
	quoted = strings.ReplaceAll(quoted, "+", "%20")
	return strings.ReplaceAll(quoted, "%2F", "/")
}

// searchURL mirrors Flask's url_for('search', q=query, p=page).
func searchURL(query string, page int) string {
	return "/search?q=" + url.QueryEscape(query) + "&p=" + strconv.Itoa(page)
}
