INSERT INTO equipment (name, category, tag) VALUES
    ('Sony α6400', 'Camera', 'CAM-001'),
    ('RØDE Wireless GO II', 'Audio', 'AUD-002'),
    ('Manfrotto Compact Tripod', 'Support', 'SUP-003'),
    ('Aputure Amaran 60d', 'Lighting', 'LGT-004'),
    ('Zoom H5 Recorder', 'Audio', 'AUD-005'),
    ('Epson EB-FH06', 'Projection', 'PRJ-006');

INSERT INTO members (name, email) VALUES
    ('Ava Patel', 'ava@example.test'),
    ('Daniel Kim', 'daniel@example.test'),
    ('Maya Johnson', 'maya@example.test');

INSERT INTO loans (equipment_id, member_id, checked_out_on, due_on, returned_on)
SELECT equipment.id, members.id, CURRENT_DATE - sample.checkout_days,
    CURRENT_DATE + sample.due_offset, CURRENT_DATE - sample.return_days
FROM (VALUES
    ('AUD-002', 'ava@example.test', 7, -1, NULL::integer),
    ('LGT-004', 'daniel@example.test', 2, 3, NULL),
    ('CAM-001', 'maya@example.test', 8, -3, 4)
) AS sample(tag, email, checkout_days, due_offset, return_days)
JOIN equipment ON equipment.tag = sample.tag
JOIN members ON members.email = sample.email;
