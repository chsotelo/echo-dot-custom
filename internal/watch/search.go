package watch

import (
	"context"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Item is something that can be put on.
type Item struct {
	Site   string `json:"site"`
	ID     string `json:"id"`
	Title  string `json:"title"`
	Length string `json:"length,omitempty"`
}

func (i Item) url() string {
	if i.Site == YouTube {
		return "https://www.youtube.com/watch?v=" + i.ID
	}
	return "https://www.netflix.com/watch/" + i.ID
}

const agent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/140 Safari/537.36"

func get(ctx context.Context, u string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept-Language", "es")
	req.Header.Set("Cookie", "SOCS=CAI") // skips YouTube's consent page in Europe
	return http.DefaultClient.Do(req)
}

func searchYouTube(ctx context.Context, q, country string) ([]Item, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	v := url.Values{"hl": {"es-419"}, "search_query": {q}}
	if country != "" {
		v.Set("gl", strings.ToUpper(country))
	}
	resp, err := get(ctx, "https://www.youtube.com/results?"+v.Encode())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	return parseYouTube(string(b)), nil
}

// parseYouTube reads the videos out of a results page, in the order they are shown.
func parseYouTube(page string) []Item {
	const mark = `"videoRenderer":`
	var out []Item
	seen := map[string]bool{}
	for len(out) < 8 {
		i := strings.Index(page, mark)
		if i < 0 {
			break
		}
		page = page[i+len(mark):]
		var v struct {
			ID    string `json:"videoId"`
			Title struct {
				Runs []struct {
					Text string `json:"text"`
				} `json:"runs"`
			} `json:"title"`
			Length struct {
				Text string `json:"simpleText"`
			} `json:"lengthText"`
		}
		if json.NewDecoder(strings.NewReader(page)).Decode(&v) != nil || v.ID == "" || seen[v.ID] {
			continue
		}
		seen[v.ID] = true
		it := Item{Site: YouTube, ID: v.ID, Length: v.Length.Text}
		for _, r := range v.Title.Runs {
			it.Title += r.Text
		}
		if it.Length == "" {
			it.Length = "en vivo"
		}
		out = append(out, it)
	}
	return out
}

var (
	reOG      = regexp.MustCompile(`<meta[^>]*property="og:description"[^>]*>`)
	reContent = regexp.MustCompile(`content="([^"]*)"`)
)

// fetchSynopsis reads a title's own synopsis from its public page, only as far as needed.
func fetchSynopsis(ctx context.Context, id, country string) string {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	path := "/title/"
	if country != "" {
		path = "/" + strings.ToLower(country) + path
	}
	resp, err := get(ctx, "https://www.netflix.com"+path+url.PathEscape(id))
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	return readSynopsis(resp.Body)
}

func readSynopsis(r io.Reader) string {
	var page []byte
	buf := make([]byte, 8<<10)
	for len(page) < 2<<20 {
		n, err := r.Read(buf)
		page = append(page, buf[:n]...)
		if tag := reOG.Find(page); tag != nil {
			if m := reContent.FindSubmatch(tag); m != nil {
				return strings.TrimSpace(html.UnescapeString(string(m[1])))
			}
			return ""
		}
		if err != nil {
			break
		}
	}
	return ""
}
