-- Robotics club sample equipment, members, and loan history.
INSERT INTO equipment (name, category, tag) VALUES
    ('Bench Power Supply', 'Electronics', 'RBT-001'),
    ('USB Logic Analyzer', 'Diagnostics', 'RBT-002'),
    ('Servo Motor Kit', 'Motion', 'RBT-003'),
    ('Robot Chassis Kit', 'Mechanics', 'RBT-004'),
    ('LiPo Balance Charger', 'Power', 'RBT-005'),
    ('Ultrasonic Sensor Pack', 'Sensors', 'RBT-006');

INSERT INTO members (name, email) VALUES
    ('Mira Desai', 'mira@robotics-club.test'),
    ('Anders Kim', 'anders@robotics-club.test'),
    ('Laleh Green', 'laleh@robotics-club.test');

INSERT INTO loans (equipment_id, member_id, checked_out_on, due_on, returned_on)
SELECT equipment.id, members.id, CURRENT_DATE - sample.checkout_days,
    CURRENT_DATE + sample.due_offset, CURRENT_DATE - sample.return_days
FROM (VALUES
    ('RBT-004', 'anders@robotics-club.test', 3, 7, NULL::integer),
    ('RBT-005', 'laleh@robotics-club.test', 11, -4, NULL),
    ('RBT-001', 'mira@robotics-club.test', 14, -7, 8),
    ('RBT-003', 'mira@robotics-club.test', 2, 4, NULL)
) AS sample(tag, email, checkout_days, due_offset, return_days)
JOIN equipment ON equipment.tag = sample.tag
JOIN members ON members.email = sample.email;
