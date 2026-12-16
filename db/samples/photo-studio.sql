-- Photo studio sample equipment, members, and loan history.
INSERT INTO equipment (name, category, tag) VALUES
    ('Mirrorless Camera', 'Camera', 'PHT-001'),
    ('85 mm Portrait Lens', 'Lens', 'PHT-002'),
    ('Carbon Tripod', 'Support', 'PHT-003'),
    ('Studio Strobe', 'Lighting', 'PHT-004'),
    ('Collapsible Backdrop', 'Backdrop', 'PHT-005'),
    ('Color Calibration Card', 'Accessory', 'PHT-006');

INSERT INTO members (name, email) VALUES
    ('Leila Moreno', 'leila@photo-studio.test'),
    ('Owen Park', 'owen@photo-studio.test'),
    ('Mina Novak', 'mina@photo-studio.test'),
    ('Theo Ellis', 'theo@photo-studio.test');

INSERT INTO loans (equipment_id, member_id, checked_out_on, due_on, returned_on)
SELECT equipment.id, members.id, CURRENT_DATE - sample.checkout_days,
    CURRENT_DATE + sample.due_offset, CURRENT_DATE - sample.return_days
FROM (VALUES
    ('PHT-001', 'leila@photo-studio.test', 2, 4, NULL::integer),
    ('PHT-004', 'owen@photo-studio.test', 8, -2, NULL),
    ('PHT-002', 'mina@photo-studio.test', 12, -5, 7),
    ('PHT-005', 'theo@photo-studio.test', 9, -3, 2)
) AS sample(tag, email, checkout_days, due_offset, return_days)
JOIN equipment ON equipment.tag = sample.tag
JOIN members ON members.email = sample.email;
