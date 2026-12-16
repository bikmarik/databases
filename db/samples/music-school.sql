-- Music school sample equipment, members, and loan history.
INSERT INTO equipment (name, category, tag) VALUES
    ('Student Viola', 'Strings', 'MUS-001'),
    ('Digital Metronome', 'Practice', 'MUS-002'),
    ('Folding Music Stand', 'Rehearsal', 'MUS-003'),
    ('Alto Saxophone', 'Woodwind', 'MUS-004'),
    ('Portable Keyboard', 'Keys', 'MUS-005'),
    ('Classical Guitar', 'Strings', 'MUS-006');

INSERT INTO members (name, email) VALUES
    ('Alina Becker', 'alina@music-school.test'),
    ('Rowan Silva', 'rowan@music-school.test'),
    ('Tariq Chen', 'tariq@music-school.test');

INSERT INTO loans (equipment_id, member_id, checked_out_on, due_on, returned_on)
SELECT equipment.id, members.id, CURRENT_DATE - sample.checkout_days,
    CURRENT_DATE + sample.due_offset, CURRENT_DATE - sample.return_days
FROM (VALUES
    ('MUS-004', 'tariq@music-school.test', 4, 9, NULL::integer),
    ('MUS-006', 'rowan@music-school.test', 15, -4, NULL),
    ('MUS-001', 'alina@music-school.test', 18, -9, 11),
    ('MUS-003', 'tariq@music-school.test', 7, -2, 1)
) AS sample(tag, email, checkout_days, due_offset, return_days)
JOIN equipment ON equipment.tag = sample.tag
JOIN members ON members.email = sample.email;
