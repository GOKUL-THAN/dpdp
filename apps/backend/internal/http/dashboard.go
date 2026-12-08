package http

import (
	"encoding/csv"
	"errors"
	"fmt"
	"log/slog"
	nethttp "net/http"
	"regexp"
	"strings"
	"time"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/dashboard"
)

var dashboardJurisdictionPattern = regexp.MustCompile(`^[A-Z]{2}(-[A-Z0-9]{2,12})?$`)

func dashboardFilter(r *nethttp.Request, now time.Time) (dashboard.Filter, error) {
	query := r.URL.Query()
	fromText, toText := query.Get("from"), query.Get("to")
	from := now.UTC().AddDate(0, 0, -364)
	to := now.UTC()
	if fromText != "" {
		parsed, err := time.Parse("2006-01-02", fromText)
		if err != nil {
			return dashboard.Filter{}, errors.New("invalid from date")
		}
		from = parsed.UTC()
	}
	if toText != "" {
		parsed, err := time.Parse("2006-01-02", toText)
		if err != nil {
			return dashboard.Filter{}, errors.New("invalid to date")
		}
		to = parsed.UTC()
	}
	from = time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	to = time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
	if from.After(to) || to.Sub(from) > 730*24*time.Hour {
		return dashboard.Filter{}, errors.New("date range must be ordered and no longer than 731 days")
	}

	country := strings.ToUpper(strings.TrimSpace(query.Get("country")))
	if country != "" && !dashboardJurisdictionPattern.MatchString(country) {
		return dashboard.Filter{}, errors.New("invalid country or jurisdiction")
	}
	department := strings.TrimSpace(query.Get("department"))
	if len(department) > 100 || strings.ContainsAny(department, "\r\n") {
		return dashboard.Filter{}, errors.New("invalid department filter")
	}

	return dashboard.Filter{From: from, To: to, Country: country, Department: department}, nil
}

func (s Server) executiveDashboard(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	claims, ok := auth.Principal(r.Context())
	if !ok {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return
	}
	if !grievanceHasRole(claims, "executive-reader", "privacy-admin") {
		writeProblem(w, nethttp.StatusForbidden, "executive_dashboard_role_required")
		return
	}
	if s.Dashboard == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "dashboard_store_not_configured")
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if !validUUID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	filter, err := dashboardFilter(r, time.Now())
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_dashboard_filter")
		return
	}
	snapshot, err := s.Dashboard.Load(r.Context(), tenantIDFromContext(r.Context()), organisationID, filter)
	if errors.Is(err, dashboard.ErrOrganisationNotFound) {
		writeProblem(w, nethttp.StatusNotFound, "dashboard_organisation_not_found")
		return
	}
	if err != nil {
		slog.Error("executive dashboard query failed", "error", err)
		writeProblem(w, nethttp.StatusBadGateway, "executive_dashboard_query_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, snapshot)
}

func (s Server) executiveDashboardExport(w nethttp.ResponseWriter, r *nethttp.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	claims, ok := auth.Principal(r.Context())
	if !ok {
		writeProblem(w, nethttp.StatusUnauthorized, "invalid_auth_context")
		return
	}
	if !grievanceHasRole(claims, "executive-reader", "privacy-admin") {
		writeProblem(w, nethttp.StatusForbidden, "executive_dashboard_role_required")
		return
	}
	if s.Dashboard == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "dashboard_store_not_configured")
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if !validUUID(organisationID) {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	filter, err := dashboardFilter(r, time.Now())
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_dashboard_filter")
		return
	}
	snapshot, err := s.Dashboard.Load(r.Context(), tenantIDFromContext(r.Context()), organisationID, filter)
	if errors.Is(err, dashboard.ErrOrganisationNotFound) {
		writeProblem(w, nethttp.StatusNotFound, "dashboard_organisation_not_found")
		return
	}
	if err != nil {
		slog.Error("executive dashboard export query failed", "error", err)
		writeProblem(w, nethttp.StatusBadGateway, "executive_dashboard_export_failed")
		return
	}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="executive-compliance-dashboard.csv"`)
	writer := csv.NewWriter(w)
	writeRows := [][]string{
		{"metric", "value", "methodology"},
		{"Report period", snapshot.From + " through " + snapshot.To, ""},
		{"Country filter", safeDashboardCSVCell(snapshot.Country), ""},
		{"Department filter", safeDashboardCSVCell(snapshot.Department), ""},
	}
	for _, metric := range snapshot.Metrics {
		writeRows = append(writeRows, []string{metric.Label, fmt.Sprintf("%d", metric.Value), metric.Methodology})
	}

	for _, methodology := range snapshot.Methodology {
		writeRows = append(writeRows, []string{"Report methodology", "", methodology})
	}
	for _, row := range writeRows {
		if err := writer.Write(row); err != nil {
			slog.Error("executive dashboard CSV write failed", "error", err)
			return
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		slog.Error("executive dashboard CSV flush failed", "error", err)
	}
}

func safeDashboardCSVCell(value string) string {
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if trimmed == "" {
		return value
	}
	switch trimmed[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	default:
		return value
	}
}
