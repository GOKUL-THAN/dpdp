package http

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestDashboardFilterDefaultsAndNormalizes(t *testing.T) {
	now := time.Date(2026, 3, 10, 15, 30, 0, 0, time.FixedZone("local", 3600))
	request := httptest.NewRequest("GET", "/?country=eu-de&department=Legal", nil)
	filter, err := dashboardFilter(request, now)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := filter.From.Format("2006-01-02"), "2025-03-11"; got != want {
		t.Fatalf("default from = %s, want %s", got, want)
	}
	if got, want := filter.To.Format("2006-01-02"), "2026-03-10"; got != want {
		t.Fatalf("default to = %s, want %s", got, want)
	}
	if filter.Country != "EU-DE" || filter.Department != "Legal" {
		t.Fatalf("unexpected normalized filters: %#v", filter)
	}
}

func TestDashboardFilterRejectsInvalidRangesAndDimensions(t *testing.T) {
	now := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		url  string
	}{
		{name: "invalid date", url: "/?from=not-a-date"},
		{name: "reversed dates", url: "/?from=2026-03-11&to=2026-03-10"},
		{name: "range too long", url: "/?from=2023-01-01&to=2026-03-10"},
		{name: "invalid country", url: "/?country=USA"},
		{name: "department line break", url: "/?department=Legal%0AAdmin"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := dashboardFilter(httptest.NewRequest("GET", test.url, nil), now); err == nil {
				t.Fatal("expected invalid filter error")
			}
		})
	}
}

func TestExecutiveDashboardRoutesRequireAuthentication(t *testing.T) {
	for _, path := range []string{
		"/api/v1/dashboard/executive?organisation_id=00000000-0000-4000-8000-000000000001",
		"/api/v1/dashboard/executive/export.csv?organisation_id=00000000-0000-4000-8000-000000000001",
	} {
		recorder := httptest.NewRecorder()
		Server{}.Routes().ServeHTTP(recorder, httptest.NewRequest("GET", path, nil))
		if recorder.Code != 401 {
			t.Errorf("%s returned %d, want 401", path, recorder.Code)
		}
	}
}

func TestSafeDashboardCSVCellPreventsFormulaExecution(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{input: "=1+1", want: "'=1+1"},
		{input: "+SUM(A1:A2)", want: "'+SUM(A1:A2)"},
		{input: "  =1+1", want: "'  =1+1"},
		{input: "Legal department", want: "Legal department"},
		{input: "", want: ""},
	}
	for _, test := range tests {
		if got := safeDashboardCSVCell(test.input); got != test.want {
			t.Errorf("safeDashboardCSVCell(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}
