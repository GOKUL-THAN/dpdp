DROP TRIGGER IF EXISTS assistant_document_review_guard ON assistant_documents;
DROP TRIGGER IF EXISTS assistant_draft_review_guard ON assistant_drafts;
DROP TRIGGER IF EXISTS assistant_document_chunks_append_only ON assistant_document_chunks;
DROP TRIGGER IF EXISTS assistant_document_reviews_append_only ON assistant_document_reviews;
DROP TRIGGER IF EXISTS assistant_answer_reviews_append_only ON assistant_answer_reviews;
DROP TRIGGER IF EXISTS assistant_access_events_append_only ON assistant_access_events;

DROP FUNCTION IF EXISTS guard_assistant_document_review();
DROP FUNCTION IF EXISTS guard_assistant_draft_review();
DROP FUNCTION IF EXISTS prevent_assistant_audit_mutation();

DROP TABLE IF EXISTS assistant_access_events;
DROP TABLE IF EXISTS assistant_answer_reviews;
DROP TABLE IF EXISTS assistant_drafts;
DROP TABLE IF EXISTS assistant_document_reviews;
DROP TABLE IF EXISTS assistant_document_chunks;
DROP TABLE IF EXISTS assistant_documents;
