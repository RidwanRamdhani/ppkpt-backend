ALTER TABLE incidents DROP COLUMN IF EXISTS time_info;
ALTER TABLE parties DROP COLUMN IF EXISTS birth_info;
ALTER TABLE reporters
  DROP COLUMN IF EXISTS relation_to_victim,
  DROP COLUMN IF EXISTS birth_info;
