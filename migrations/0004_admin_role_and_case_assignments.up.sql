-- Fase 1 revisi (#8): role ADMIN dan riwayat penugasan kasus.
-- Keputusan: R2 (self-assign Satgas dihapus; penugasan oleh admin).
--
-- reports.assigned_to tetap menjadi penunjuk PJ saat ini agar seluruh query
-- lama tidak berubah. case_assignments hanya menyimpan riwayat penugasan.

ALTER TABLE users DROP CONSTRAINT users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check
  CHECK (role IN ('SATGAS','PEJABAT','ADMIN'));

CREATE TABLE case_assignments (
  id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  case_id     BIGINT NOT NULL REFERENCES reports(id) ON DELETE CASCADE,
  assigned_to BIGINT NOT NULL REFERENCES users(id),
  assigned_by BIGINT NOT NULL REFERENCES users(id),
  note        TEXT,
  assigned_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_case_assignments_case
  ON case_assignments(case_id, assigned_at DESC);

-- Backfill riwayat dari penugasan lama (self-take historis, R2).
INSERT INTO case_assignments (case_id, assigned_to, assigned_by, assigned_at, note)
SELECT id, assigned_to, assigned_to, COALESCE(updated_at, created_at),
       'self-take (historis)'
FROM reports
WHERE assigned_to IS NOT NULL;
