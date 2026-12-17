-- Bind the equipment names, category, tag prefix, and generated borrower names.
-- Use the returned IDs so this works with any current identity counter.
WITH items AS (
    INSERT INTO equipment (name, category, tag)
    SELECT item, $2, $3 || '-' || lpad(position::text, 3, '0')
    FROM unnest($1::text[]) WITH ORDINALITY AS inventory(item, position)
    RETURNING id
), people AS (
    INSERT INTO members (name, email)
    SELECT person, lower(replace(person, ' ', '.')) || '@example.test'
    FROM unnest($4::text[]) AS borrowers(person)
    RETURNING id
), shuffled_items AS (
    SELECT id, row_number() OVER (ORDER BY random()) AS slot FROM items
), shuffled_people AS (
    SELECT id, row_number() OVER (ORDER BY random()) AS slot FROM people
)
-- One current loan, one overdue loan, and one return. Other items remain available.
INSERT INTO loans (equipment_id, member_id, checked_out_on, due_on, returned_on)
SELECT item.id, person.id, CURRENT_DATE - dates.checkout_days,
       CURRENT_DATE + dates.due_offset, CURRENT_DATE - dates.return_days
FROM shuffled_items AS item
JOIN shuffled_people AS person USING (slot)
JOIN (VALUES (1, 2, 4, NULL::integer), (2, 8, -2, NULL), (3, 10, -3, 4))
    AS dates(slot, checkout_days, due_offset, return_days) USING (slot);
