-- Fase 1 revisi (#9): indeks untuk endpoint daftar audit_logs.
-- idx_audit_logs_created_at sudah dibuat pada migrasi 0001.

CREATE INDEX idx_audit_logs_user_id  ON audit_logs(user_id);
CREATE INDEX idx_audit_logs_action   ON audit_logs(action);
CREATE INDEX idx_audit_logs_entity   ON audit_logs(entity, entity_id);
