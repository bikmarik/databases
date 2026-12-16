-- Field lab sample equipment, members, and loan history.
INSERT INTO equipment (name, category, tag) VALUES
    ('Water Quality Meter', 'Sampling', 'FLD-001'),
    ('Handheld GPS', 'Navigation', 'FLD-002'),
    ('Soil Probe', 'Sampling', 'FLD-003'),
    ('Wildlife Trail Camera', 'Observation', 'FLD-004'),
    ('Weather Logger', 'Monitoring', 'FLD-005'),
    ('Sample Cooler', 'Storage', 'FLD-006'),
    ('Waterproof Binoculars', 'Observation', 'FLD-007'),
    ('Chest Waders', 'Protective Gear', 'FLD-008');

INSERT INTO members (name, email) VALUES
    ('Imani Keller', 'imani@field-lab.test'),
    ('Jonas Costa', 'jonas@field-lab.test'),
    ('Sora Mendes', 'sora@field-lab.test'),
    ('Daria Quinn', 'daria@field-lab.test'),
    ('Kaito Reed', 'kaito@field-lab.test');

INSERT INTO loans (equipment_id, member_id, checked_out_on, due_on, returned_on)
SELECT equipment.id, members.id, CURRENT_DATE - sample.checkout_days,
    CURRENT_DATE + sample.due_offset, CURRENT_DATE - sample.return_days
FROM (VALUES
    ('FLD-004', 'imani@field-lab.test', 5, 6, NULL::integer),
    ('FLD-003', 'jonas@field-lab.test', 9, -1, NULL),
    ('FLD-008', 'sora@field-lab.test', 21, -10, 14),
    ('FLD-001', 'daria@field-lab.test', 3, 4, NULL),
    ('FLD-006', 'kaito@field-lab.test', 15, -2, 1),
    ('FLD-002', 'imani@field-lab.test', 6, -3, 3)
) AS sample(tag, email, checkout_days, due_offset, return_days)
JOIN equipment ON equipment.tag = sample.tag
JOIN members ON members.email = sample.email;
