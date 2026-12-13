package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUpcomingReport(t *testing.T) {
	location := time.FixedZone("EST", -5*60*60)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, location)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/sonarr/api/v3/calendar" ||
			r.Header.Get("X-Api-Key") != "test-key" || query.Has("apikey") ||
			query.Get("includeSeries") != "true" || query.Get("start") != "2026-12-13T17:00:00Z" ||
			query.Get("end") != "2026-12-20T17:00:00Z" {
			t.Error("unexpected Sonarr calendar request")
		}
		fmt.Fprint(w, `[
			{"airDateUtc":"2026-12-19T02:00:00Z","seasonNumber":1,"episodeNumber":2,"title":"Second","series":{"title":"Example"}},
			{"airDateUtc":"2026-12-19T01:00:00Z","seasonNumber":2,"episodeNumber":4,"series":{"title":"Other Show"}},
			{"airDateUtc":"2026-12-18T23:00:00Z","seasonNumber":1,"episodeNumber":1,"series":{"title":"Example"}},
			{"airDateUtc":"2026-12-19T06:00:00Z","seasonNumber":1,"episodeNumber":3,"series":{"title":"Example"}},
			{"airDateUtc":"2026-12-20T17:00:00Z","title":"Next week"},
			{"airDateUtc":"2026-12-13T16:59:59Z","title":"Already aired"},
			{"airDateUtc":null,"title":"Unscheduled"},
			{"airDateUtc":"2026-12-13T17:00:00Z","seasonNumber":1,"episodeNumber":1,"title":"First","series":{"title":"Example"}}
		]`)
	}))
	defer server.Close()
	client, err := newSonarr(server.URL+"/sonarr/", "test-key")
	if err != nil {
		t.Fatal(err)
	}
	a := &app{sonarr: client, location: location, now: func() time.Time { return now }, labels: DefaultLabels()}
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/upcoming", nil))
	want := "📆 Shows airing next week\n" +
		"Sunday\n• Example S01E01\n" +
		"Friday\n• Example S01E01, S01E02\n• Other Show S02E04\n" +
		"Saturday\n• Example S01E03\n"
	if w.Code != http.StatusOK || w.Body.String() != want {
		t.Fatalf("got HTTP %d with body %q, want HTTP 200 with %q", w.Code, w.Body.String(), want)
	}
}

func TestUpcomingReportStates(t *testing.T) {
	for _, tc := range []struct {
		name        string
		configured  bool
		upstream    int
		status      int
		wantMessage string
	}{
		{"unconfigured", false, 0, http.StatusServiceUnavailable, "Configure SONARR_URL"},
		{"empty calendar", true, http.StatusOK, http.StatusOK, "No episodes are scheduled"},
		{"upstream failure", true, http.StatusUnauthorized, http.StatusBadGateway, "Could not query Sonarr"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &app{location: time.UTC, now: time.Now}
			if tc.configured {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(tc.upstream)
					fmt.Fprint(w, "[]")
				}))
				defer server.Close()
				client, err := newSonarr(server.URL, "test-key")
				if err != nil {
					t.Fatal(err)
				}
				a.sonarr = client
			}
			w := httptest.NewRecorder()
			a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/upcoming", nil))
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.wantMessage) {
				t.Fatalf("got HTTP %d with body %q, want HTTP %d containing %q", w.Code, w.Body.String(), tc.status, tc.wantMessage)
			}
		})
	}
}
