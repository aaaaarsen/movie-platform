INSERT INTO movies (title, director, year, rating) VALUES
    ('Inception',        'Christopher Nolan', 2010, 8.8),
    ('The Matrix',       'Wachowski Sisters', 1999, 8.7),
    ('Interstellar',     'Christopher Nolan', 2014, 8.7)
ON CONFLICT DO NOTHING;
