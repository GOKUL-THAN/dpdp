DO $$
DECLARE table_name TEXT;
BEGIN
    FOREACH table_name IN ARRAY ARRAY[
        'privacy_notice_notifications',
        'privacy_notice_acknowledgements',
        'privacy_notice_reviews',
        'privacy_notice_translations',
        'privacy_notice_processing_activities',
        'privacy_notice_purposes',
        'privacy_notice_templates'
    ]
    LOOP
        EXECUTE format('DROP TABLE IF EXISTS %I', table_name);
    END LOOP;
END $$;

DROP FUNCTION IF EXISTS protect_notice_localization();
DROP FUNCTION IF EXISTS reject_privacy_notice_evidence_mutation();
DROP FUNCTION IF EXISTS protect_approved_notice_template();
DROP FUNCTION IF EXISTS protect_notice_association();
DROP FUNCTION IF EXISTS protect_privacy_notice_review_workflow();

ALTER TABLE privacy_notices
    DROP CONSTRAINT IF EXISTS privacy_notice_published_requires_approval,
    DROP CONSTRAINT IF EXISTS fk_privacy_notice_template,
    DROP COLUMN IF EXISTS review_notes,
    DROP COLUMN IF EXISTS reviewed_at,
    DROP COLUMN IF EXISTS reviewed_by,
    DROP COLUMN IF EXISTS review_status,
    DROP COLUMN IF EXISTS template_id,
    DROP COLUMN IF EXISTS language_code;
