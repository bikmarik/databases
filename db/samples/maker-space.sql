-- Maker space sample equipment, members, and loan history.
INSERT INTO equipment (name, category, tag) VALUES
    ('Temperature-Controlled Soldering Iron', 'Electronics', 'MKR-001'),
    ('Digital Caliper', 'Measurement', 'MKR-002'),
    ('Rotary Tool Kit', 'Power Tool', 'MKR-003'),
    ('Heat Gun', 'Power Tool', 'MKR-004'),
    ('Wire Crimper', 'Hand Tool', 'MKR-005'),
    ('Pocket Multimeter', 'Electronics', 'MKR-006'),
    ('Precision Screwdriver Set', 'Hand Tool', 'MKR-007');

INSERT INTO members (name, email) VALUES
    ('Samira Holt', 'samira@maker-space.test'),
    ('Felix Ibarra', 'felix@maker-space.test'),
    ('Ema Kwon', 'ema@maker-space.test'),
    ('Niko Jensen', 'niko@maker-space.test');

INSERT INTO loans (equipment_id, member_id, checked_out_on, due_on, returned_on)
SELECT equipment.id, members.id, CURRENT_DATE - sample.checkout_days,
    CURRENT_DATE + sample.due_offset, CURRENT_DATE - sample.return_days
FROM (VALUES
    ('MKR-001', 'samira@maker-space.test', 2, 2, NULL::integer),
    ('MKR-003', 'felix@maker-space.test', 6, -2, NULL),
    ('MKR-005', 'ema@maker-space.test', 10, -3, 4),
    ('MKR-006', 'niko@maker-space.test', 3, 6, NULL),
    ('MKR-001', 'felix@maker-space.test', 15, -8, 9)
) AS sample(tag, email, checkout_days, due_offset, return_days)
JOIN equipment ON equipment.tag = sample.tag
JOIN members ON members.email = sample.email;
