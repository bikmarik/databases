INSERT INTO equipment (id, name, category, tag) VALUES
    (1, 'Sony α6400', 'Camera', 'CAM-001'),
    (2, 'RØDE Wireless GO II', 'Audio', 'AUD-002'),
    (3, 'Manfrotto Compact Tripod', 'Support', 'SUP-003'),
    (4, 'Aputure Amaran 60d', 'Lighting', 'LGT-004'),
    (5, 'Zoom H5 Recorder', 'Audio', 'AUD-005'),
    (6, 'Epson EB-FH06', 'Projection', 'PRJ-006');

INSERT INTO members (id, name, email) VALUES
    (1, 'Ava Patel', 'ava@example.test'),
    (2, 'Daniel Kim', 'daniel@example.test'),
    (3, 'Maya Johnson', 'maya@example.test');

INSERT INTO loans (equipment_id, member_id, checked_out_on, due_on, returned_on) VALUES
    (2, 1, date('now','localtime','-7 days'), date('now','localtime','-1 day'), NULL),
    (4, 2, date('now','localtime','-2 days'), date('now','localtime','+3 days'), NULL),
    (1, 3, date('now','localtime','-8 days'), date('now','localtime','-3 days'),
        date('now','localtime','-4 days'));
