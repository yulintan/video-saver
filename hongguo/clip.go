package hongguo

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var Share = regexp.MustCompile(`https://novelquickapp\.com/s/[a-zA-Z0-9_-]+/?`)

func Allowed(u *url.URL) bool {
	return u.Scheme == "https" && u.User == nil && hongguoCDN.MatchString(u.Host) && u.Path != "" && u.Fragment == ""
}

var hongguoSeries = regexp.MustCompile(`"series_data"\s*:\s*`)
var hongguoCDN = regexp.MustCompile(`^v[0-9]+-share\.qznovel\.com$`)

func Clip(page string) (string, error) {
	text := html.UnescapeString(page)
	for _, loc := range hongguoSeries.FindAllStringIndex(text, 8) {
		var item struct {
			PlayURL string `json:"play_url"`
		}
		if json.NewDecoder(strings.NewReader(text[loc[1]:])).Decode(&item) != nil {
			continue
		}
		u, err := url.Parse(item.PlayURL)
		if err == nil && Allowed(u) {
			return u.String(), nil
		}
	}
	return "", errors.New("No supported public clip on this Hongguo page. App-only episodes are unavailable.")
}

func Resolve(ctx context.Context, client *http.Client, link string) (string, error) {
	// Only the public landing page redirects. Keep the media client's no-redirect policy.
	c := *client
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) > 3 || r.URL.Scheme != "https" || r.URL.Host != "novelquickapp.com" || r.URL.User != nil || !strings.HasPrefix(r.URL.Path, "/hongguo/") {
			return http.ErrUseLastResponse
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return "", errors.New("invalid Hongguo share link")
	}
	res, err := c.Do(req)
	if err != nil {
		return "", errors.New("Hongguo share page request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", errors.New("Hongguo share page unavailable")
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return "", errors.New("invalid Hongguo share page")
	}
	return Clip(string(data))
}
