-- Bike co-op sample equipment, members, and loan history.
INSERT INTO equipment (name, category, tag) VALUES
    ('Bicycle Repair Stand', 'Workshop', 'BIK-001'),
    ('Floor Pump', 'Inflation', 'BIK-002'),
    ('Chain Wear Gauge', 'Measurement', 'BIK-003'),
    ('Cable Cutter', 'Hand Tool', 'BIK-004'),
    ('Torque Wrench', 'Hand Tool', 'BIK-005'),
    ('Chain Whip', 'Drivetrain', 'BIK-006'),
    ('Bottom Bracket Tool', 'Drivetrain', 'BIK-007');

INSERT INTO members (name, email) VALUES
    ('Ada Ortiz', 'ada@bike-coop.test'),
    ('Soren Meyers', 'soren@bike-coop.test'),
    ('Jun Mercer', 'jun@bike-coop.test'),
    ('Mari Coletti', 'mari@bike-coop.test');

INSERT INTO loans (equipment_id, member_id, checked_out_on, due_on, returned_on)
SELECT equipment.id, members.id, CURRENT_DATE - sample.checkout_days,
    CURRENT_DATE + sample.due_offset, CURRENT_DATE - sample.return_days
FROM (VALUES
    ('BIK-001', 'ada@bike-coop.test', 2, 4, NULL::integer),
    ('BIK-004', 'soren@bike-coop.test', 8, -3, NULL),
    ('BIK-005', 'jun@bike-coop.test', 12, -6, 7),
    ('BIK-007', 'mari@bike-coop.test', 1, 3, NULL),
    ('BIK-003', 'soren@bike-coop.test', 9, -1, 1)
) AS sample(tag, email, checkout_days, due_offset, return_days)
JOIN equipment ON equipment.tag = sample.tag
JOIN members ON members.email = sample.email;
