-- Library sample equipment, members, and loan history.
INSERT INTO equipment (name, category, tag) VALUES
    ('Large-Print E-Reader', 'Reading', 'LIB-001'),
    ('USB Document Scanner', 'Digitization', 'LIB-002'),
    ('Portable CD Player', 'Media', 'LIB-003'),
    ('Book Stand', 'Accessibility', 'LIB-004'),
    ('Over-Ear Listening Headphones', 'Audio', 'LIB-005');

INSERT INTO members (name, email) VALUES
    ('Noor Baran', 'noor@library.test'),
    ('Elliot Rose', 'elliot@library.test'),
    ('Celine Tan', 'celine@library.test');

INSERT INTO loans (equipment_id, member_id, checked_out_on, due_on, returned_on)
SELECT equipment.id, members.id, CURRENT_DATE - sample.checkout_days,
    CURRENT_DATE + sample.due_offset, CURRENT_DATE - sample.return_days
FROM (VALUES
    ('LIB-001', 'noor@library.test', 3, 4, NULL::integer),
    ('LIB-002', 'elliot@library.test', 12, -5, NULL),
    ('LIB-005', 'celine@library.test', 8, -3, 4)
) AS sample(tag, email, checkout_days, due_offset, return_days)
JOIN equipment ON equipment.tag = sample.tag
JOIN members ON members.email = sample.email;
