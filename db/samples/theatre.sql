-- Theatre sample equipment, members, and loan history.
INSERT INTO equipment (name, category, tag) VALUES
    ('LED Fresnel', 'Lighting', 'THT-001'),
    ('DMX Controller', 'Lighting Control', 'THT-002'),
    ('Stage Intercom Beltpack', 'Communications', 'THT-003'),
    ('Portable Costume Rack', 'Wardrobe', 'THT-004'),
    ('Garment Steamer', 'Wardrobe', 'THT-005'),
    ('Scenic Paint Sprayer', 'Workshop', 'THT-006'),
    ('Collapsible Rehearsal Mirror', 'Rehearsal', 'THT-007'),
    ('Lavalier Transmitter', 'Audio', 'THT-008'),
    ('Prop Storage Trunk', 'Storage', 'THT-009');

INSERT INTO members (name, email) VALUES
    ('Juno Bell', 'juno@theatre.test'),
    ('Elias Moreau', 'elias@theatre.test'),
    ('Lena Okafor', 'lena@theatre.test'),
    ('Amara Voss', 'amara@theatre.test'),
    ('Remy Patel', 'remy@theatre.test');

INSERT INTO loans (equipment_id, member_id, checked_out_on, due_on, returned_on)
SELECT equipment.id, members.id, CURRENT_DATE - sample.checkout_days,
    CURRENT_DATE + sample.due_offset, CURRENT_DATE - sample.return_days
FROM (VALUES
    ('THT-001', 'elias@theatre.test', 4, 11, NULL::integer),
    ('THT-006', 'lena@theatre.test', 14, -2, NULL),
    ('THT-005', 'amara@theatre.test', 11, -3, 6),
    ('THT-008', 'juno@theatre.test', 2, 6, NULL),
    ('THT-004', 'remy@theatre.test', 18, -4, 3),
    ('THT-002', 'elias@theatre.test', 9, -5, 6)
) AS sample(tag, email, checkout_days, due_offset, return_days)
JOIN equipment ON equipment.tag = sample.tag
JOIN members ON members.email = sample.email;
