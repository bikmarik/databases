-- Campus events sample equipment, members, and loan history.
INSERT INTO equipment (name, category, tag) VALUES
    ('Lectern Microphone', 'Audio', 'EVT-001'),
    ('Portable PA Speaker', 'Audio', 'EVT-002'),
    ('HDMI Switcher', 'Video', 'EVT-003'),
    ('Folding Projection Screen', 'Projection', 'EVT-004'),
    ('Wireless Slide Remote', 'Presentation', 'EVT-005'),
    ('Stage Cable Ramp', 'Cable Management', 'EVT-006'),
    ('Digital Signage Player', 'Video', 'EVT-007');

INSERT INTO members (name, email) VALUES
    ('Elise Varga', 'elise@campus-events.test'),
    ('Benji Lane', 'benji@campus-events.test'),
    ('Priya Cruz', 'priya@campus-events.test'),
    ('Lucas Haddad', 'lucas@campus-events.test');

INSERT INTO loans (equipment_id, member_id, checked_out_on, due_on, returned_on)
SELECT equipment.id, members.id, CURRENT_DATE - sample.checkout_days,
    CURRENT_DATE + sample.due_offset, CURRENT_DATE - sample.return_days
FROM (VALUES
    ('EVT-002', 'lucas@campus-events.test', 1, 4, NULL::integer),
    ('EVT-004', 'priya@campus-events.test', 5, -1, NULL),
    ('EVT-005', 'elise@campus-events.test', 12, -5, 6),
    ('EVT-003', 'benji@campus-events.test', 2, 7, NULL)
) AS sample(tag, email, checkout_days, due_offset, return_days)
JOIN equipment ON equipment.tag = sample.tag
JOIN members ON members.email = sample.email;
