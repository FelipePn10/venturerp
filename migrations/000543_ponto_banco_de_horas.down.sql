DROP TABLE IF EXISTS time_bank_closing_lines;
DROP TABLE IF EXISTS time_bank_closings;
DROP TABLE IF EXISTS time_punches;
DROP TABLE IF EXISTS time_clock_imports;
ALTER TABLE employees DROP CONSTRAINT IF EXISTS fk_employees_work_schedule;
ALTER TABLE employees DROP COLUMN IF EXISTS work_schedule_id;
DROP TABLE IF EXISTS work_schedules;
DROP TABLE IF EXISTS enterprise_time_bank_settings;
