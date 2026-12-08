package dashboard

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrOrganisationNotFound = errors.New("dashboard organisation not found")

type PostgresStore struct {
	Pool *pgxpool.Pool
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{Pool: pool}
}

type metricQuery struct {
	key         string
	label       string
	methodology string
	drilldown   string
	query       string
	filters     []string
}

func (s *PostgresStore) Load(ctx context.Context, tenantID, organisationID string, filter Filter) (Snapshot, error) {
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return Snapshot{}, err
	}
	defer tx.Rollback(ctx)

	if _, err = tx.Exec(ctx, "SELECT set_config('app.tenant_id',$1,true)", tenantID); err != nil {
		return Snapshot{}, err
	}

	snapshot := Snapshot{
		GeneratedAt: time.Now().UTC(),
		From:        filter.From.Format("2006-01-02"),
		To:          filter.To.Format("2006-01-02"),
		Country:     filter.Country,
		Department:  filter.Department,
		Metrics:     make([]Metric, 0),
		Breakdowns:  make([]Breakdown, 0),
		Trends:      make([]Trend, 0),
		Methodology: []string{
			"Counts are read from persisted records for this tenant and organisation; no synthetic or forecast values are used.",
			"The selected date range applies to creation/event dates for activity metrics. Current-state queues and overdue work are evaluated at report generation time.",
			"Country and department filters are applied only where the source record stores that attribution. Each metric lists any filter it cannot apply.",
			"Potential applicability counts include only recorded assessments linked to a regulation; they are not legal determinations. Only approved, explicitly applicable assessments are counted as confirmed.",
			"Processing activities are counted only when represented by a data inventory asset whose asset_type is exactly 'processing_activity'. No separate processing-activities register exists.",
			"Exports contain aggregate values and methodology only; no personal, case, evidence, or vendor contact data is included.",
		},
	}

	err = tx.QueryRow(ctx, `
		SELECT o.id::text, o.display_name, COALESCE(o.country,''), o.jurisdiction_codes,
			(SELECT count(*) FROM branches b WHERE b.tenant_id=o.tenant_id AND b.organisation_id=o.id AND b.active),
			(SELECT count(*) FROM departments d WHERE d.tenant_id=o.tenant_id AND d.organisation_id=o.id AND d.active),
			(SELECT count(*) FROM employees e WHERE e.tenant_id=o.tenant_id AND e.organisation_id=o.id AND e.status='active')
		FROM organisations o
		WHERE o.tenant_id=$1 AND o.id=$2`,
		tenantID, organisationID,
	).Scan(
		&snapshot.Organisation.ID,
		&snapshot.Organisation.Name,
		&snapshot.Organisation.Country,
		&snapshot.Organisation.JurisdictionCodes,
		&snapshot.Organisation.Branches,
		&snapshot.Organisation.Departments,
		&snapshot.Organisation.Employees,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Snapshot{}, ErrOrganisationNotFound
	}
	if err != nil {
		return Snapshot{}, err
	}

	metrics := []metricQuery{
		{
			key: "data_assets", label: "Data inventory assets",
			methodology: "Current inventory assets recorded for the organisation; this is a current-state count.",
			drilldown:   "/inventory",
			query: `SELECT count(*) FROM data_inventory_assets
				WHERE tenant_id=$1 AND organisation_id=$2
				  AND ($5='' OR EXISTS (
				    SELECT 1 FROM unnest(data_inventory_assets.jurisdiction_codes) AS jurisdictions(jurisdiction)
				    WHERE jurisdiction=$5 OR left(jurisdiction,2)=left($5,2)))`,
			filters: []string{"date range", "department"},
		},
		{
			key: "processing_activities", label: "Processing activity records",
			methodology: "Current inventory assets with asset_type exactly 'processing_activity'; not a distinct processing-activity register.",
			drilldown:   "/inventory",
			query: `SELECT count(*) FROM data_inventory_assets
				WHERE tenant_id=$1 AND organisation_id=$2 AND lower(asset_type)='processing_activity'
				  AND ($5='' OR EXISTS (
				    SELECT 1 FROM unnest(data_inventory_assets.jurisdiction_codes) AS jurisdictions(jurisdiction)
				    WHERE jurisdiction=$5 OR left(jurisdiction,2)=left($5,2)))`,
			filters: []string{"date range", "department"},
		},
		{
			key: "consent_events", label: "Consent and preference events",
			methodology: "Persisted consent events whose occurred_at is in the selected period.",
			drilldown:   "/privacy",
			query: `SELECT count(*) FROM privacy_consent_events
				WHERE tenant_id=$1 AND organisation_id=$2 AND occurred_at >= $3 AND occurred_at < $4
				  AND ($5='' OR jurisdiction_code::text=left($5,2))`,
			filters: []string{"department"},
		},
		{
			key: "consent_grants", label: "Consent grants",
			methodology: "Consent events recorded as consent_granted during the selected period.",
			drilldown:   "/privacy",
			query: `SELECT count(*) FROM privacy_consent_events
				WHERE tenant_id=$1 AND organisation_id=$2 AND event_type='consent_granted'
				  AND occurred_at >= $3 AND occurred_at < $4
				  AND ($5='' OR jurisdiction_code::text=left($5,2))`,
			filters: []string{"department"},
		},
		{
			key: "consent_withdrawals", label: "Consent withdrawals",
			methodology: "Consent events recorded as consent_withdrawn during the selected period.",
			drilldown:   "/privacy",
			query: `SELECT count(*) FROM privacy_consent_events
				WHERE tenant_id=$1 AND organisation_id=$2 AND event_type='consent_withdrawn'
				  AND occurred_at >= $3 AND occurred_at < $4
				  AND ($5='' OR jurisdiction_code::text=left($5,2))`,
			filters: []string{"department"},
		},
		{
			key: "consent_expiries", label: "Consent expiries",
			methodology: "Consent events recorded as consent_expired during the selected period.",
			drilldown:   "/privacy",
			query: `SELECT count(*) FROM privacy_consent_events
				WHERE tenant_id=$1 AND organisation_id=$2 AND event_type='consent_expired'
				  AND occurred_at >= $3 AND occurred_at < $4
				  AND ($5='' OR jurisdiction_code::text=left($5,2))`,
			filters: []string{"department"},
		},
		{
			key: "rights_requests", label: "Privacy rights requests",
			methodology: "Requests received during the selected period; includes all workflow statuses.",
			drilldown:   "/rights",
			query: `SELECT count(*) FROM individual_rights_requests
				WHERE tenant_id=$1 AND organisation_id=$2 AND received_at >= $3 AND received_at < $4
				  AND ($5='' OR jurisdiction_code::text=$5 OR left(jurisdiction_code::text,2)=left($5,2))
				  AND ($6='' OR lower(trim(assigned_department))=lower(trim($6)))`,
		},
		{
			key: "security_incidents", label: "Security incidents",
			methodology: "Incidents registered during the selected period; incident records are not automatically equivalent to reportable personal data breaches.",
			query: `SELECT count(*) FROM security_incidents
				WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
				  AND ($6='' OR lower(trim(assigned_department))=lower(trim($6)))`,
			filters: []string{"country"},
		},
		{
			key: "reportable_incidents", label: "Incidents marked reportable",
			methodology: "Incident records with reportability='reportable' created during the selected period; this reflects recorded classification, not a legal conclusion.",
			query: `SELECT count(*) FROM security_incidents
				WHERE tenant_id=$1 AND organisation_id=$2 AND reportability='reportable'
				  AND created_at >= $3 AND created_at < $4
				  AND ($6='' OR lower(trim(assigned_department))=lower(trim($6)))`,
			filters: []string{"country"},
		},
		{
			key: "grievances", label: "Privacy grievances",
			methodology: "Complaints received during the selected period; includes all workflow statuses.",
			query: `SELECT count(*) FROM privacy_complaints
				WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
				  AND ($5='' OR jurisdiction_code::text=$5 OR left(jurisdiction_code::text,2)=left($5,2))
				  AND ($6='' OR lower(trim(assigned_department))=lower(trim($6)))`,
		},
		{
			key: "vendors", label: "Registered vendors",
			methodology: "Vendors registered during the selected period; country filter matches the vendor's registered country.",
			query: `SELECT count(*) FROM vendors
				WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
				  AND ($5='' OR country_code::text=left($5,2))`,
			filters: []string{"department"},
		},
		{
			key: "high_risk_vendors", label: "Current high/critical vendor assessments",
			methodology: "Latest assessment per vendor, regardless of assessment date, where recorded risk_level is high or critical.",
			query: `SELECT count(*) FROM (
				SELECT DISTINCT ON (a.vendor_id) a.vendor_id,a.risk_level
				FROM vendor_assessments a
				JOIN vendors v ON v.tenant_id=a.tenant_id AND v.organisation_id=a.organisation_id AND v.id=a.vendor_id
				WHERE a.tenant_id=$1 AND a.organisation_id=$2 AND ($5='' OR v.country_code::text=left($5,2))
				ORDER BY a.vendor_id,a.created_at DESC,a.id DESC
			) latest WHERE risk_level IN ('high','critical')`,
			filters: []string{"date range", "department"},
		},
		{
			key: "international_transfers", label: "International transfer cases",
			methodology: "Transfer cases created during the selected period where source and destination jurisdictions differ.",
			query: `SELECT count(*) FROM transfer_cases
				WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
				  AND source_jurisdiction <> destination_jurisdiction
				  AND ($5='' OR source_jurisdiction=$5 OR destination_jurisdiction=$5
				    OR left(source_jurisdiction,2)=left($5,2) OR left(destination_jurisdiction,2)=left($5,2))`,
			filters: []string{"department"},
		},
		{
			key: "retention_alerts", label: "Due retention records",
			methodology: "Current lifecycle records in 'due' or 'deletion_eligible' status; country matches the recorded jurisdiction. This is a current queue, not a count of alerts sent.",
			drilldown:   "/retention",
			query: `SELECT count(*) FROM retention_lifecycle
				WHERE tenant_id=$1 AND organisation_id=$2 AND status IN ('due','deletion_eligible')
				  AND ($5='' OR jurisdiction_code::text=$5 OR left(jurisdiction_code::text,2)=left($5,2))`,
			filters: []string{"date range", "department"},
		},
		{
			key: "audit_findings", label: "Audit findings",
			methodology: "Findings created during the selected period; includes accepted, rejected, and pending-review findings.",
			query: `SELECT count(*) FROM audit_findings
				WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4`,
			filters: []string{"country", "department"},
		},
		{
			key: "compliance_assessments", label: "Compliance assessment runs",
			methodology: "Persisted framework assessment runs whose assessed_at is in the selected period; repeated runs are counted separately.",
			query: `SELECT count(*) FROM compliance_assessments
				WHERE tenant_id=$1 AND organisation_id=$2 AND assessed_at >= $3 AND assessed_at < $4`,
			filters: []string{"country", "department"},
		},
		{
			key: "compliance_supported", label: "Supported control results",
			methodology: "Sum of supported_count across assessment runs in the selected period; repeated runs and obligations are not deduplicated.",
			query: `SELECT COALESCE(sum(supported_count),0) FROM compliance_assessments
				WHERE tenant_id=$1 AND organisation_id=$2 AND assessed_at >= $3 AND assessed_at < $4`,
			filters: []string{"country", "department"},
		},
		{
			key: "compliance_gaps", label: "Recorded control gaps",
			methodology: "Sum of gap_count across assessment runs in the selected period; this is a recorded finding count, not a compliance percentage.",
			query: `SELECT COALESCE(sum(gap_count),0) FROM compliance_assessments
				WHERE tenant_id=$1 AND organisation_id=$2 AND assessed_at >= $3 AND assessed_at < $4`,
			filters: []string{"country", "department"},
		},
		{
			key: "compliance_insufficient_evidence", label: "Insufficient-evidence results",
			methodology: "Sum of insufficient_evidence_count across assessment runs in the selected period.",
			query: `SELECT COALESCE(sum(insufficient_evidence_count),0) FROM compliance_assessments
				WHERE tenant_id=$1 AND organisation_id=$2 AND assessed_at >= $3 AND assessed_at < $4`,
			filters: []string{"country", "department"},
		},
		{
			key: "confirmed_applicable_regulations", label: "Confirmed applicable regulations",
			methodology: "Distinct regulation IDs linked to an approved applicability assessment explicitly marked applicable.",
			drilldown:   "/regulatory",
			query: `SELECT count(DISTINCT regulation_id) FROM tenant_applicability_assessments
				WHERE tenant_id=$1 AND (organisation_id=$2 OR organisation_id IS NULL)
				  AND created_at >= $3 AND created_at < $4 AND applicable IS TRUE AND review_status='approved'
				  AND regulation_id IS NOT NULL
				  AND ($5='' OR jurisdiction_code::text=$5 OR left(jurisdiction_code::text,2)=left($5,2))`,
			filters: []string{"department"},
		},
		{
			key: "potentially_applicable_regulations", label: "Potential / unresolved regulations",
			methodology: "Distinct linked regulations with an unapproved assessment or an approved assessment missing an applicability decision; unresolved, not confirmed applicable.",
			drilldown:   "/regulatory",
			query: `SELECT count(DISTINCT regulation_id) FROM tenant_applicability_assessments
				WHERE tenant_id=$1 AND (organisation_id=$2 OR organisation_id IS NULL)
				  AND created_at >= $3 AND created_at < $4 AND regulation_id IS NOT NULL
				  AND (review_status<>'approved' OR applicable IS NULL)
				  AND ($5='' OR jurisdiction_code::text=$5 OR left(jurisdiction_code::text,2)=left($5,2))`,
			filters: []string{"department"},
		},
		{
			key: "regulatory_change_alerts", label: "Regulatory change alerts",
			methodology: "Tenant alerts linked to regulatory changes, created during the selected period; global and organisation-specific tenant alerts are included.",
			drilldown:   "/regulatory",
			query: `SELECT count(*) FROM regulatory_change_alerts a
				JOIN regulatory_changes c ON c.id=a.change_id
				WHERE a.tenant_id=$1 AND (a.organisation_id=$2 OR a.organisation_id IS NULL)
				  AND a.created_at >= $3 AND a.created_at < $4
				  AND ($5='' OR c.jurisdiction_code::text=$5 OR left(c.jurisdiction_code::text,2)=left($5,2))`,
			filters: []string{"department"},
		},
		{
			key: "privacy_assessments", label: "PIA / DPIA records",
			methodology: "Impact assessments created during the selected period; does not imply that every assessment was legally mandatory or approved.",
			query: `SELECT count(*) FROM impact_assessments
				WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4`,
			filters: []string{"country", "department"},
		},
		{
			key: "overdue_tasks", label: "Overdue open work",
			methodology: "Current overdue rights requests, grievances, compliance remediation tasks, audit corrective actions, vendor remediation items, and regulatory tasks. Only non-completed workflow states with a due date before report generation are counted.",
			query: `SELECT
				(SELECT count(*) FROM individual_rights_requests
				 WHERE tenant_id=$1 AND organisation_id=$2 AND deadline_at < now()
				   AND status NOT IN ('resolved','rejected','withdrawn')
				   AND ($5='' OR jurisdiction_code::text=$5 OR left(jurisdiction_code::text,2)=left($5,2))
				   AND ($6='' OR lower(trim(assigned_department))=lower(trim($6))))
				+ (SELECT count(*) FROM privacy_complaints
				 WHERE tenant_id=$1 AND organisation_id=$2 AND deadline_at < now()
				   AND status NOT IN ('resolved','withdrawn')
				   AND ($5='' OR jurisdiction_code::text=$5 OR left(jurisdiction_code::text,2)=left($5,2))
				   AND ($6='' OR lower(trim(assigned_department))=lower(trim($6))))
				+ (SELECT count(*) FROM compliance_remediation_tasks
				 WHERE tenant_id=$1 AND organisation_id=$2 AND due_at < now()
				   AND status NOT IN ('completed','cancelled'))
				+ (SELECT count(*) FROM audit_corrective_actions
				 WHERE tenant_id=$1 AND organisation_id=$2 AND due_at < now()
				   AND status NOT IN ('resolved','verified','cancelled'))
				+ (SELECT count(*) FROM vendor_remediations
				 WHERE tenant_id=$1 AND organisation_id=$2 AND due_at < now()
				   AND status NOT IN ('resolved','closed'))
				+ (SELECT count(*) FROM regulatory_compliance_tasks
				 WHERE tenant_id=$1 AND (organisation_id=$2 OR organisation_id IS NULL)
				   AND due_date < CURRENT_DATE AND status NOT IN ('completed','closed','cancelled'))`,
			filters: []string{"date range", "partial attribution"},
		},
	}

	for _, metric := range metrics {
		var value int64
		query := `SELECT metric_value FROM (` + metric.query + `) dashboard_metric(metric_value)
			WHERE $3::timestamptz IS NOT NULL AND $4::timestamptz IS NOT NULL
			  AND $5::text IS NOT NULL AND $6::text IS NOT NULL`
		if err = tx.QueryRow(ctx, query, tenantID, organisationID,
			filter.From, filter.To.AddDate(0, 0, 1), filter.Country, filter.Department).Scan(&value); err != nil {
			return Snapshot{}, fmt.Errorf("load dashboard metric %s: %w", metric.key, err)
		}
		snapshot.Metrics = append(snapshot.Metrics, Metric{
			Key:         metric.key,
			Label:       metric.label,
			Value:       value,
			Methodology: metric.methodology,
			Drilldown:   metric.drilldown,
			FilterNotes: unsupportedFilters(metric.filters, filter),
		})
	}

	if err = loadBreakdowns(ctx, tx, tenantID, organisationID, filter, &snapshot); err != nil {
		return Snapshot{}, err
	}
	if err = loadTrends(ctx, tx, tenantID, organisationID, filter, &snapshot); err != nil {
		return Snapshot{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Snapshot{}, err
	}
	return snapshot, nil
}

func unsupportedFilters(filters []string, filter Filter) []string {
	result := make([]string, 0, len(filters))
	for _, name := range filters {
		switch name {
		case "date range":
			if !filter.From.IsZero() || !filter.To.IsZero() {
				result = append(result, "Date range not applied; this is a current-state metric.")
			}
		case "country":
			if filter.Country != "" {
				result = append(result, "Country filter not applied; source records do not store jurisdiction.")
			}
		case "department":
			if filter.Department != "" {
				result = append(result, "Department filter not applied; source records do not store an attributable department.")
			}
		case "partial attribution":
			if filter.Country != "" || filter.Department != "" {
				result = append(result, "Country and department filters apply only to rights-request and grievance contributors; other task sources lack compatible attribution.")
			}
		}
	}
	return result
}

func loadBreakdowns(ctx context.Context, tx pgx.Tx, tenantID, organisationID string, filter Filter, snapshot *Snapshot) error {
	rows, err := tx.Query(ctx, `
		SELECT dimension,category,metric,value FROM (
			SELECT 'country'::text AS dimension,location.country AS category,
				'organisation_locations'::text AS metric,count(*)::bigint AS value
			FROM (
				SELECT COALESCE(country::text,'Unspecified') AS country
				FROM organisations WHERE tenant_id=$1 AND id=$2
				  AND ($5='' OR country::text=$5 OR left(country::text,2)=left($5,2))
				UNION ALL
				SELECT COALESCE(country::text,'Unspecified')
				FROM branches WHERE tenant_id=$1 AND organisation_id=$2 AND active
				  AND ($5='' OR country::text=$5 OR left(country::text,2)=left($5,2))
			) location
			GROUP BY location.country
			UNION ALL
			SELECT 'country'::text AS dimension,jurisdiction AS category,'data_assets'::text AS metric,count(DISTINCT a.id)::bigint AS value
			FROM data_inventory_assets a CROSS JOIN LATERAL unnest(a.jurisdiction_codes) AS jurisdictions(jurisdiction)
			WHERE a.tenant_id=$1 AND a.organisation_id=$2 AND a.created_at >= $3 AND a.created_at < $4
			  AND ($5='' OR jurisdiction=$5 OR left(jurisdiction,2)=left($5,2))
			GROUP BY jurisdiction
			UNION ALL
			SELECT 'country',jurisdiction_code,'consent_events',count(*)::bigint
			FROM privacy_consent_events
			WHERE tenant_id=$1 AND organisation_id=$2 AND occurred_at >= $3 AND occurred_at < $4
			  AND ($5='' OR jurisdiction_code::text=left($5,2))
			GROUP BY jurisdiction_code
			UNION ALL
			SELECT 'country',jurisdiction_code,'rights_requests',count(*)::bigint
			FROM individual_rights_requests
			WHERE tenant_id=$1 AND organisation_id=$2 AND received_at >= $3 AND received_at < $4
			  AND ($5='' OR jurisdiction_code::text=$5 OR left(jurisdiction_code::text,2)=left($5,2))
			GROUP BY jurisdiction_code
			UNION ALL
			SELECT 'country',source_jurisdiction,'transfer_source',count(*)::bigint
			FROM transfer_cases
			WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
			  AND ($5='' OR source_jurisdiction=$5 OR left(source_jurisdiction,2)=left($5,2))
			GROUP BY source_jurisdiction
			UNION ALL
			SELECT 'country',destination_jurisdiction,'transfer_destination',count(*)::bigint
			FROM transfer_cases
			WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
			  AND ($5='' OR destination_jurisdiction=$5 OR left(destination_jurisdiction,2)=left($5,2))
			GROUP BY destination_jurisdiction
			UNION ALL
			SELECT 'department',COALESCE(NULLIF(trim(assigned_department),''),'Unassigned'),'rights_requests',count(*)::bigint
			FROM individual_rights_requests
			WHERE tenant_id=$1 AND organisation_id=$2 AND received_at >= $3 AND received_at < $4
			  AND ($6='' OR lower(trim(assigned_department))=lower(trim($6)))
			GROUP BY 2
			UNION ALL
			SELECT 'department',COALESCE(NULLIF(trim(assigned_department),''),'Unassigned'),'security_incidents',count(*)::bigint
			FROM security_incidents
			WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
			  AND ($6='' OR lower(trim(assigned_department))=lower(trim($6)))
			GROUP BY 2
			UNION ALL
			SELECT 'department',COALESCE(NULLIF(trim(assigned_department),''),'Unassigned'),'grievances',count(*)::bigint
			FROM privacy_complaints
			WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
			  AND ($5='' OR jurisdiction_code::text=$5 OR left(jurisdiction_code::text,2)=left($5,2))
			  AND ($6='' OR lower(trim(assigned_department))=lower(trim($6)))
			GROUP BY 2
			UNION ALL
			SELECT 'detail','Sensitivity: '||sensitivity,'data_assets',count(*)::bigint
			FROM data_inventory_assets
			WHERE tenant_id=$1 AND organisation_id=$2
			  AND ($5='' OR EXISTS (
			    SELECT 1 FROM unnest(data_inventory_assets.jurisdiction_codes) AS jurisdictions(jurisdiction)
			    WHERE jurisdiction=$5 OR left(jurisdiction,2)=left($5,2)))
			GROUP BY sensitivity
			UNION ALL
			SELECT 'detail','Event: '||event_type,'consent_events',count(*)::bigint
			FROM privacy_consent_events
			WHERE tenant_id=$1 AND organisation_id=$2 AND occurred_at >= $3 AND occurred_at < $4
			  AND ($5='' OR jurisdiction_code::text=left($5,2))
			GROUP BY event_type
			UNION ALL
			SELECT 'detail','Status: '||status,'rights_requests',count(*)::bigint
			FROM individual_rights_requests
			WHERE tenant_id=$1 AND organisation_id=$2 AND received_at >= $3 AND received_at < $4
			  AND ($5='' OR jurisdiction_code::text=$5 OR left(jurisdiction_code::text,2)=left($5,2))
			  AND ($6='' OR lower(trim(assigned_department))=lower(trim($6)))
			GROUP BY status
			UNION ALL
			SELECT 'detail','Severity: '||severity,'security_incidents',count(*)::bigint
			FROM security_incidents
			WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
			  AND ($6='' OR lower(trim(assigned_department))=lower(trim($6)))
			GROUP BY severity
			UNION ALL
			SELECT 'detail','Reportability: '||reportability,'security_incidents',count(*)::bigint
			FROM security_incidents
			WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
			  AND ($6='' OR lower(trim(assigned_department))=lower(trim($6)))
			GROUP BY reportability
			UNION ALL
			SELECT 'detail','Status: '||status,'grievances',count(*)::bigint
			FROM privacy_complaints
			WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
			  AND ($5='' OR jurisdiction_code::text=$5 OR left(jurisdiction_code::text,2)=left($5,2))
			  AND ($6='' OR lower(trim(assigned_department))=lower(trim($6)))
			GROUP BY status
			UNION ALL
			SELECT 'detail','Status: '||status,'vendors',count(*)::bigint
			FROM vendors
			WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
			  AND ($5='' OR country_code::text=left($5,2))
			GROUP BY status
			UNION ALL
			SELECT 'detail','Risk: '||risk_level,'high_risk_vendors',count(*)::bigint
			FROM (
				SELECT DISTINCT ON (a.vendor_id) a.vendor_id,a.risk_level
				FROM vendor_assessments a
				JOIN vendors v ON v.tenant_id=a.tenant_id AND v.organisation_id=a.organisation_id AND v.id=a.vendor_id
				WHERE a.tenant_id=$1 AND a.organisation_id=$2 AND ($5='' OR v.country_code::text=left($5,2))
				ORDER BY a.vendor_id,a.created_at DESC,a.id DESC
			) latest_assessments
			GROUP BY risk_level
			UNION ALL
			SELECT 'detail','Status: '||status,'international_transfers',count(*)::bigint
			FROM transfer_cases
			WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
			  AND source_jurisdiction <> destination_jurisdiction
			  AND ($5='' OR source_jurisdiction=$5 OR destination_jurisdiction=$5
			    OR left(source_jurisdiction,2)=left($5,2) OR left(destination_jurisdiction,2)=left($5,2))
			GROUP BY status
			UNION ALL
			SELECT 'detail','Status: '||status,'retention_alerts',count(*)::bigint
			FROM retention_lifecycle
			WHERE tenant_id=$1 AND organisation_id=$2 AND status IN ('due','deletion_eligible')
			  AND ($5='' OR jurisdiction_code::text=$5 OR left(jurisdiction_code::text,2)=left($5,2))
			GROUP BY status
			UNION ALL
			SELECT 'detail','Severity: '||severity,'audit_findings',count(*)::bigint
			FROM audit_findings
			WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
			GROUP BY severity
			UNION ALL
			SELECT 'detail','Status: '||status,'audit_findings',count(*)::bigint
			FROM audit_findings
			WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
			GROUP BY status
			UNION ALL
			SELECT 'detail','Framework: '||framework_code,'compliance_assessments',count(*)::bigint
			FROM compliance_assessments
			WHERE tenant_id=$1 AND organisation_id=$2 AND assessed_at >= $3 AND assessed_at < $4
			GROUP BY framework_code
			UNION ALL
			SELECT 'detail','Severity: '||a.severity,'regulatory_change_alerts',count(*)::bigint
			FROM regulatory_change_alerts a
			JOIN regulatory_changes c ON c.id=a.change_id
			WHERE a.tenant_id=$1 AND (a.organisation_id=$2 OR a.organisation_id IS NULL)
			  AND a.created_at >= $3 AND a.created_at < $4
			  AND ($5='' OR c.jurisdiction_code::text=$5 OR left(c.jurisdiction_code::text,2)=left($5,2))
			GROUP BY a.severity
			UNION ALL
			SELECT 'detail','Type: '||assessment_type,'privacy_assessments',count(*)::bigint
			FROM impact_assessments
			WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
			GROUP BY assessment_type
			UNION ALL
			SELECT 'detail','Status: '||status,'privacy_assessments',count(*)::bigint
			FROM impact_assessments
			WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
			GROUP BY status
			UNION ALL
			SELECT 'detail','Overdue: rights requests','overdue_tasks',count(*)::bigint
			FROM individual_rights_requests
			WHERE tenant_id=$1 AND organisation_id=$2 AND deadline_at < now()
			  AND status NOT IN ('resolved','rejected','withdrawn')
			  AND ($5='' OR jurisdiction_code::text=$5 OR left(jurisdiction_code::text,2)=left($5,2))
			  AND ($6='' OR lower(trim(assigned_department))=lower(trim($6)))
			UNION ALL
			SELECT 'detail','Overdue: grievances','overdue_tasks',count(*)::bigint
			FROM privacy_complaints
			WHERE tenant_id=$1 AND organisation_id=$2 AND deadline_at < now()
			  AND status NOT IN ('resolved','withdrawn')
			  AND ($5='' OR jurisdiction_code::text=$5 OR left(jurisdiction_code::text,2)=left($5,2))
			  AND ($6='' OR lower(trim(assigned_department))=lower(trim($6)))
			UNION ALL
			SELECT 'detail','Overdue: compliance remediation','overdue_tasks',count(*)::bigint
			FROM compliance_remediation_tasks
			WHERE tenant_id=$1 AND organisation_id=$2 AND due_at < now()
			  AND status NOT IN ('completed','cancelled')
			UNION ALL
			SELECT 'detail','Overdue: audit corrective actions','overdue_tasks',count(*)::bigint
			FROM audit_corrective_actions
			WHERE tenant_id=$1 AND organisation_id=$2 AND due_at < now()
			  AND status NOT IN ('resolved','verified','cancelled')
			UNION ALL
			SELECT 'detail','Overdue: vendor remediation','overdue_tasks',count(*)::bigint
			FROM vendor_remediations
			WHERE tenant_id=$1 AND organisation_id=$2 AND due_at < now()
			  AND status NOT IN ('resolved','closed')
			UNION ALL
			SELECT 'detail','Overdue: regulatory tasks','overdue_tasks',count(*)::bigint
			FROM regulatory_compliance_tasks
			WHERE tenant_id=$1 AND (organisation_id=$2 OR organisation_id IS NULL)
			  AND due_date < CURRENT_DATE AND status NOT IN ('completed','closed','cancelled')
		) b ORDER BY dimension,metric,value DESC,category LIMIT 500`,
		tenantID, organisationID, filter.From, filter.To.AddDate(0, 0, 1), filter.Country, filter.Department)
	if err != nil {
		return fmt.Errorf("load dashboard comparisons: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var item Breakdown
		if err = rows.Scan(&item.Dimension, &item.Category, &item.Metric, &item.Value); err != nil {
			return err
		}
		snapshot.Breakdowns = append(snapshot.Breakdowns, item)
	}
	return rows.Err()
}

func loadTrends(ctx context.Context, tx pgx.Tx, tenantID, organisationID string, filter Filter, snapshot *Snapshot) error {
	rows, err := tx.Query(ctx, `
		SELECT month,metric,value FROM (
			SELECT date_trunc('month',occurred_at AT TIME ZONE 'UTC')::date AS month,'consent_events'::text AS metric,count(*)::bigint AS value
			FROM privacy_consent_events
			WHERE tenant_id=$1 AND organisation_id=$2 AND occurred_at >= $3 AND occurred_at < $4
			  AND ($5='' OR jurisdiction_code::text=left($5,2))
			GROUP BY 1
			UNION ALL
			SELECT date_trunc('month',received_at AT TIME ZONE 'UTC')::date,'rights_requests',count(*)::bigint
			FROM individual_rights_requests
			WHERE tenant_id=$1 AND organisation_id=$2 AND received_at >= $3 AND received_at < $4
			  AND ($5='' OR jurisdiction_code::text=$5 OR left(jurisdiction_code::text,2)=left($5,2))
			  AND ($6='' OR lower(trim(assigned_department))=lower(trim($6)))
			GROUP BY 1
			UNION ALL
			SELECT date_trunc('month',created_at AT TIME ZONE 'UTC')::date,'security_incidents',count(*)::bigint
			FROM security_incidents
			WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
			  AND ($6='' OR lower(trim(assigned_department))=lower(trim($6)))
			GROUP BY 1
			UNION ALL
			SELECT date_trunc('month',created_at AT TIME ZONE 'UTC')::date,'grievances',count(*)::bigint
			FROM privacy_complaints
			WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
			  AND ($5='' OR jurisdiction_code::text=$5 OR left(jurisdiction_code::text,2)=left($5,2))
			  AND ($6='' OR lower(trim(assigned_department))=lower(trim($6)))
			GROUP BY 1
			UNION ALL
			SELECT date_trunc('month',created_at AT TIME ZONE 'UTC')::date,'international_transfers',count(*)::bigint
			FROM transfer_cases
			WHERE tenant_id=$1 AND organisation_id=$2 AND created_at >= $3 AND created_at < $4
			  AND source_jurisdiction <> destination_jurisdiction
			  AND ($5='' OR source_jurisdiction=$5 OR destination_jurisdiction=$5
			    OR left(source_jurisdiction,2)=left($5,2) OR left(destination_jurisdiction,2)=left($5,2))
			GROUP BY 1
			UNION ALL
			SELECT date_trunc('month',assessed_at AT TIME ZONE 'UTC')::date,'compliance_assessments',count(*)::bigint
			FROM compliance_assessments
			WHERE tenant_id=$1 AND organisation_id=$2 AND assessed_at >= $3 AND assessed_at < $4
			GROUP BY 1
		) t ORDER BY month,metric`,
		tenantID, organisationID, filter.From, filter.To.AddDate(0, 0, 1), filter.Country, filter.Department)
	if err != nil {
		return fmt.Errorf("load dashboard trends: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var item Trend
		var month time.Time
		if err = rows.Scan(&month, &item.Metric, &item.Value); err != nil {
			return err
		}
		item.Month = month.Format("2006-01")
		snapshot.Trends = append(snapshot.Trends, item)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	return nil
}
