CREATE TABLE IF NOT EXISTS equipment (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 100),
    category TEXT NOT NULL CHECK (length(trim(category)) BETWEEN 1 AND 60),
    tag TEXT NOT NULL COLLATE NOCASE UNIQUE
        CHECK (length(trim(tag)) BETWEEN 1 AND 32)
);

CREATE TABLE IF NOT EXISTS members (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 100),
    email TEXT NOT NULL COLLATE NOCASE UNIQUE
        CHECK (length(trim(email)) BETWEEN 1 AND 254)
);

CREATE TABLE IF NOT EXISTS loans (
    id INTEGER PRIMARY KEY,
    equipment_id INTEGER NOT NULL REFERENCES equipment(id) ON DELETE RESTRICT,
    member_id INTEGER NOT NULL REFERENCES members(id) ON DELETE RESTRICT,
    checked_out_on TEXT NOT NULL DEFAULT (date('now', 'localtime'))
        CHECK (date(checked_out_on, '+0 days') IS checked_out_on),
    due_on TEXT NOT NULL
        CHECK (date(due_on, '+0 days') IS due_on AND due_on >= checked_out_on),
    returned_on TEXT
        CHECK (returned_on IS NULL OR
            (date(returned_on, '+0 days') IS returned_on AND returned_on >= checked_out_on))
);

CREATE UNIQUE INDEX IF NOT EXISTS one_active_loan_per_asset
    ON loans(equipment_id) WHERE returned_on IS NULL;
CREATE INDEX IF NOT EXISTS loans_by_equipment ON loans(equipment_id);
CREATE INDEX IF NOT EXISTS loans_by_member ON loans(member_id);
CREATE INDEX IF NOT EXISTS active_loans_by_due_date
    ON loans(due_on) WHERE returned_on IS NULL;
