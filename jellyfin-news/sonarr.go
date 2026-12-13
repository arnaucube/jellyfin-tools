package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

type sonarrClient struct {
	calendarURL, apiKey string
	http                *http.Client
}

type sonarrEpisode struct {
	AirDate       time.Time `json:"airDateUtc"`
	SeasonNumber  int       `json:"seasonNumber"`
	EpisodeNumber int       `json:"episodeNumber"`
	Series        struct {
		Title string `json:"title"`
	} `json:"series"`
}

// newSonarr accepts base URLs with a path prefix and keeps the key server-side.
func newSonarr(baseURL, apiKey string) (*sonarrClient, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("invalid SONARR_URL")
	}
	if apiKey == "" {
		return nil, fmt.Errorf("SONARR_API_KEY is required when SONARR_URL is set")
	}
	return &sonarrClient{
		calendarURL: strings.TrimRight(u.String(), "/") + "/api/v3/calendar",
		apiKey:      apiKey,
		http: &http.Client{
			Timeout:       30 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// calendar fetches Sonarr's monitored episodes and applies the report's exact boundaries.
func (c *sonarrClient) calendar(ctx context.Context, start, end time.Time) ([]sonarrEpisode, error) {
	params := url.Values{
		"start":         {start.UTC().Format(time.RFC3339Nano)},
		"end":           {end.UTC().Format(time.RFC3339Nano)},
		"includeSeries": {"true"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.calendarURL+"?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("could not create Sonarr request")
	}
	req.Header.Set("X-Api-Key", c.apiKey)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Sonarr request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Sonarr returned HTTP %d", resp.StatusCode)
	}
	var episodes []sonarrEpisode
	if err := json.NewDecoder(resp.Body).Decode(&episodes); err != nil || episodes == nil {
		return nil, fmt.Errorf("invalid Sonarr calendar response")
	}
	upcoming := episodes[:0]
	for _, episode := range episodes {
		if !episode.AirDate.IsZero() && !episode.AirDate.Before(start) && episode.AirDate.Before(end) {
			upcoming = append(upcoming, episode)
		}
	}
	sort.SliceStable(upcoming, func(i, j int) bool {
		return upcoming[i].AirDate.Before(upcoming[j].AirDate)
	})
	return upcoming, nil
}

// upcoming renders a copyable episode schedule starting at the current local time.
func (a *app) upcoming(w http.ResponseWriter, r *http.Request) {
	if a.sonarr == nil {
		http.Error(w, "Configure SONARR_URL and SONARR_API_KEY to use upcoming show reports.", http.StatusServiceUnavailable)
		return
	}
	start := a.now().In(a.location)
	episodes, err := a.sonarr.calendar(r.Context(), start, start.AddDate(0, 0, 7))
	if err != nil {
		log.Printf("Sonarr calendar query failed: %v", err)
		http.Error(w, "Could not query Sonarr. Check the server logs.", http.StatusBadGateway)
		return
	}
	var report strings.Builder
	fmt.Fprintln(&report, "📆 Shows airing next week")
	if len(episodes) == 0 {
		fmt.Fprintln(&report, "\nNo episodes are scheduled in the next 7 days.")
	}
	for len(episodes) > 0 {
		episodes = a.writeUpcomingDay(&report, episodes)
	}
	writeText(w, report.String())
}

// writeUpcomingDay groups the first local day's episodes in first-airing order.
func (a *app) writeUpcomingDay(report *strings.Builder, episodes []sonarrEpisode) []sonarrEpisode {
	day := episodes[0].AirDate.In(a.location)
	date := day.Format(time.DateOnly)
	var shows []string
	codesByShow := make(map[string][]string)
	for len(episodes) > 0 && episodes[0].AirDate.In(a.location).Format(time.DateOnly) == date {
		episode := episodes[0]
		episodes = episodes[1:]
		show := episode.Series.Title
		if show == "" {
			show = a.labels.UnknownShow
		}
		if _, exists := codesByShow[show]; !exists {
			shows = append(shows, show)
		}
		codesByShow[show] = append(codesByShow[show], fmt.Sprintf("S%02dE%02d", episode.SeasonNumber, episode.EpisodeNumber))
	}
	fmt.Fprintln(report, day.Weekday())
	for _, show := range shows {
		fmt.Fprintf(report, "• %s %s\n", show, strings.Join(codesByShow[show], ", "))
	}
	return episodes
}
