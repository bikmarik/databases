-- Sports club sample equipment, members, and loan history.
INSERT INTO equipment (name, category, tag) VALUES
    ('Indoor Volleyball', 'Ball', 'SPT-001'),
    ('Portable Badminton Net', 'Court Equipment', 'SPT-002'),
    ('Basketball Scoreboard', 'Scoring', 'SPT-003'),
    ('Track Baton Set', 'Athletics', 'SPT-004'),
    ('Agility Ladder', 'Training', 'SPT-005');

INSERT INTO members (name, email) VALUES
    ('Keira Shah', 'keira@sports-club.test'),
    ('Mateo Wells', 'mateo@sports-club.test'),
    ('Ingrid Bako', 'ingrid@sports-club.test');

INSERT INTO loans (equipment_id, member_id, checked_out_on, due_on, returned_on)
SELECT equipment.id, members.id, CURRENT_DATE - sample.checkout_days,
    CURRENT_DATE + sample.due_offset, CURRENT_DATE - sample.return_days
FROM (VALUES
    ('SPT-002', 'mateo@sports-club.test', 1, 5, NULL::integer),
    ('SPT-005', 'keira@sports-club.test', 9, -4, NULL),
    ('SPT-003', 'ingrid@sports-club.test', 6, -1, 1)
) AS sample(tag, email, checkout_days, due_offset, return_days)
JOIN equipment ON equipment.tag = sample.tag
JOIN members ON members.email = sample.email;
