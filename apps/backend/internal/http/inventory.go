package http

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	nethttp "net/http"
	"strings"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/inventory"
)

func (s Server) inventoryAssets(w nethttp.ResponseWriter, r *nethttp.Request) {
	if s.Inventory == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "inventory_store_not_configured")
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	claims, _ := auth.Principal(r.Context())
	switch r.Method {
	case nethttp.MethodGet:
		query := r.URL.Query()
		if query.Get("organisation_id") == "" {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		if len(query.Get("q")) > 200 {
			writeProblem(w, nethttp.StatusBadRequest, "search_query_too_long")
			return
		}
		assets, err := s.Inventory.List(r.Context(), tenantID, inventory.AssetFilter{
			OrganisationID: query.Get("organisation_id"),
			Query:          strings.TrimSpace(query.Get("q")),
			Sensitivity:    query.Get("sensitivity"),
			Category:       query.Get("category"),
			Jurisdiction:   strings.ToUpper(query.Get("jurisdiction")),
			Status:         query.Get("status"),
		})
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "inventory_asset_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"assets": assets})
	case nethttp.MethodPost:
		var asset inventory.Asset
		if err := decodeInventoryJSON(w, r, &asset); err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_inventory_asset")
			return
		}
		asset.TenantID = tenantID
		asset.CreatedBy = claims.Subject
		asset.UpdatedBy = claims.Subject
		if err := inventory.ValidateAsset(asset); err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_inventory_asset_fields")
			return
		}
		created, err := s.Inventory.Create(r.Context(), asset)
		if err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "inventory_asset_create_failed")
			return
		}
		writeJSON(w, nethttp.StatusCreated, map[string]any{"asset": created})
	default:
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func (s Server) inventoryAssetItem(w nethttp.ResponseWriter, r *nethttp.Request) {
	if s.Inventory == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "inventory_store_not_configured")
		return
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/inventory/assets/"), "/"), "/")
	if len(parts) == 0 || parts[0] == "" || len(parts) > 2 {
		writeProblem(w, nethttp.StatusNotFound, "inventory_route_not_found")
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	claims, _ := auth.Principal(r.Context())
	organisationID := r.URL.Query().Get("organisation_id")
	if organisationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	if len(parts) == 2 && parts[1] == "history" {
		if r.Method != nethttp.MethodGet {
			writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
			return
		}
		if _, err := s.Inventory.Get(r.Context(), tenantID, organisationID, parts[0]); err != nil {
			writeProblem(w, nethttp.StatusNotFound, "inventory_asset_not_found")
			return
		}
		history, err := s.Inventory.History(r.Context(), tenantID, parts[0])
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "classification_history_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"history": history})
		return
	}
	if len(parts) == 2 && parts[1] == "classification" {
		if r.Method != nethttp.MethodPatch {
			writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
			return
		}
		var change inventory.ClassificationChange
		if err := decodeInventoryJSON(w, r, &change); err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_classification_update")
			return
		}
		if err := inventory.ValidateClassification(change); err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_classification_fields")
			return
		}
		asset, err := s.Inventory.UpdateClassification(r.Context(), tenantID, organisationID, parts[0], claims.Subject, change)
		if err != nil {
			writeProblem(w, nethttp.StatusBadRequest, "classification_update_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"asset": asset})
		return
	}
	if len(parts) != 1 || r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	asset, err := s.Inventory.Get(r.Context(), tenantID, organisationID, parts[0])
	if err != nil {
		writeProblem(w, nethttp.StatusNotFound, "inventory_asset_not_found")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"asset": asset})
}

func (s Server) inventorySummary(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if s.Inventory == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "inventory_store_not_configured")
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if organisationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	result, err := s.Inventory.Summary(r.Context(), tenantIDFromContext(r.Context()), organisationID)
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "inventory_summary_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, result)
}

func (s Server) inventoryCategories(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if s.Inventory == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "inventory_store_not_configured")
		return
	}
	categories, err := s.Inventory.Categories(r.Context())
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "inventory_categories_failed")
		return
	}
	writeJSON(w, nethttp.StatusOK, map[string]any{"categories": categories})
}

func (s Server) inventoryClassificationSchemes(w nethttp.ResponseWriter, r *nethttp.Request) {
	if s.Inventory == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "inventory_store_not_configured")
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	if r.Method == nethttp.MethodGet {
		organisationID := r.URL.Query().Get("organisation_id")
		if organisationID == "" {
			writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
			return
		}
		schemes, err := s.Inventory.ListClassificationSchemes(r.Context(), tenantID, organisationID)
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "classification_scheme_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"schemes": schemes})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var scheme inventory.ClassificationScheme
	if err := decodeInventoryJSON(w, r, &scheme); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_classification_scheme")
		return
	}
	if err := inventory.ValidateClassificationScheme(scheme); err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_classification_scheme_fields")
		return
	}
	claims, _ := auth.Principal(r.Context())
	scheme.CreatedBy = claims.Subject
	created, err := s.Inventory.CreateClassificationScheme(r.Context(), tenantID, scheme)
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "classification_scheme_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"scheme": created})
}

func (s Server) inventoryLineage(w nethttp.ResponseWriter, r *nethttp.Request) {
	if s.Inventory == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "inventory_store_not_configured")
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	claims, _ := auth.Principal(r.Context())
	organisationID := r.URL.Query().Get("organisation_id")
	if organisationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	if r.Method == nethttp.MethodGet {
		items, err := s.Inventory.ListLineage(r.Context(), tenantID, organisationID, r.URL.Query().Get("asset_id"))
		if err != nil {
			writeProblem(w, nethttp.StatusBadGateway, "inventory_lineage_list_failed")
			return
		}
		writeJSON(w, nethttp.StatusOK, map[string]any{"lineage": items})
		return
	}
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var request struct {
		FromAssetID  string `json:"from_asset_id"`
		ToAssetID    string `json:"to_asset_id"`
		Relationship string `json:"relationship"`
		Description  string `json:"description"`
	}
	if err := decodeInventoryJSON(w, r, &request); err != nil ||
		request.FromAssetID == "" || request.ToAssetID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_inventory_lineage")
		return
	}
	item, err := s.Inventory.AddLineage(r.Context(), tenantID, organisationID, request.FromAssetID,
		request.ToAssetID, request.Relationship, request.Description, claims.Subject)
	if err != nil {
		writeProblem(w, nethttp.StatusBadRequest, "inventory_lineage_create_failed")
		return
	}
	writeJSON(w, nethttp.StatusCreated, map[string]any{"lineage": item})
}

func (s Server) inventoryExport(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodGet {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if s.Inventory == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "inventory_store_not_configured")
		return
	}
	organisationID := r.URL.Query().Get("organisation_id")
	if organisationID == "" {
		writeProblem(w, nethttp.StatusBadRequest, "organisation_id_required")
		return
	}
	if len(r.URL.Query().Get("q")) > 200 {
		writeProblem(w, nethttp.StatusBadRequest, "search_query_too_long")
		return
	}
	assets, err := s.Inventory.List(r.Context(), tenantIDFromContext(r.Context()), inventory.AssetFilter{
		OrganisationID: organisationID,
		Query:          r.URL.Query().Get("q"),
		Sensitivity:    r.URL.Query().Get("sensitivity"),
		Category:       r.URL.Query().Get("category"),
		Jurisdiction:   strings.ToUpper(r.URL.Query().Get("jurisdiction")),
		Status:         r.URL.Query().Get("status"),
	})
	if err != nil {
		writeProblem(w, nethttp.StatusBadGateway, "inventory_export_failed")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="data-inventory.csv"`)
	writer := csv.NewWriter(w)
	if err = writer.Write([]string{"id", "name", "description", "asset_type", "owner", "source_system",
		"storage_location", "storage_region", "purpose", "legal_basis", "categories", "sensitivity",
		"jurisdictions", "retention_days", "status"}); err != nil {
		return
	}
	for _, asset := range assets {
		retention := ""
		if asset.RetentionPeriodDays != nil {
			retention = fmt.Sprint(*asset.RetentionPeriodDays)
		}
		row := []string{asset.ID, asset.Name, asset.Description, asset.AssetType, asset.DataOwnerSubject,
			asset.SourceSystem, asset.StorageLocation, asset.StorageRegion, asset.ProcessingPurpose,
			asset.LegalBasis, strings.Join(asset.CategoryCodes, "|"), asset.Sensitivity,
			strings.Join(asset.JurisdictionCodes, "|"), retention, asset.Status}
		for i := range row {
			row[i] = safeCSVCell(row[i])
		}
		if err = writer.Write(row); err != nil {
			return
		}
	}
	writer.Flush()
	if err = writer.Error(); err != nil {
		return
	}
}

func (s Server) inventoryDiscoveryImport(w nethttp.ResponseWriter, r *nethttp.Request) {
	if r.Method != nethttp.MethodPost {
		writeProblem(w, nethttp.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if s.Inventory == nil {
		writeProblem(w, nethttp.StatusServiceUnavailable, "inventory_store_not_configured")
		return
	}
	var request struct {
		OrganisationID string            `json:"organisation_id"`
		SourceSystem   string            `json:"source_system"`
		Assets         []inventory.Asset `json:"assets"`
	}
	if err := decodeInventoryJSON(w, r, &request); err != nil || request.OrganisationID == "" ||
		strings.TrimSpace(request.SourceSystem) == "" || len(request.Assets) == 0 || len(request.Assets) > 1000 {
		writeProblem(w, nethttp.StatusBadRequest, "invalid_discovery_import")
		return
	}
	tenantID := tenantIDFromContext(r.Context())
	claims, _ := auth.Principal(r.Context())
	for index := range request.Assets {
		request.Assets[index].TenantID = tenantID
		request.Assets[index].OrganisationID = request.OrganisationID
		request.Assets[index].SourceSystem = request.SourceSystem
		request.Assets[index].SourceType = "discovery"
		request.Assets[index].CreatedBy = claims.Subject
		request.Assets[index].UpdatedBy = claims.Subject
		if request.Assets[index].DiscoveredAt == nil || inventory.ValidateAsset(request.Assets[index]) != nil {
			writeProblem(w, nethttp.StatusBadRequest, "invalid_discovered_asset")
			return
		}
	}
	created := make([]inventory.Asset, 0, len(request.Assets))
	failures := make([]map[string]any, 0)
	for index, asset := range request.Assets {
		item, err := s.Inventory.Create(r.Context(), asset)
		if err != nil {
			failures = append(failures, map[string]any{"index": index, "code": "asset_import_failed"})
			continue
		}
		created = append(created, item)
	}
	status := nethttp.StatusCreated
	if len(failures) > 0 {
		status = nethttp.StatusMultiStatus
	}
	writeJSON(w, status, map[string]any{"created": created, "failures": failures})
}

func decodeInventoryJSON(w nethttp.ResponseWriter, r *nethttp.Request, target any) error {
	decoder := json.NewDecoder(nethttp.MaxBytesReader(w, r.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra interface{}
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return err
		}
		return fmt.Errorf("multiple JSON values are not allowed")
	}
	return nil
}

func safeCSVCell(value string) string {
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) {
		return "'" + value
	}
	return value
}
