CREATE TABLE game_settings (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    gear jsonb NOT NULL CHECK (jsonb_array_length(gear) = 5),
    winter boolean NOT NULL DEFAULT false
);
INSERT INTO game_settings(gear) VALUES ('[
    {"level":1,"title":"Путник","bonus":0},
    {"level":2,"title":"Медь","bonus":3},
    {"level":4,"title":"Серебро","bonus":7},
    {"level":7,"title":"Золото","bonus":13},
    {"level":11,"title":"Астрал","bonus":21}
]');
ALTER TABLE users ADD COLUMN scarf text NOT NULL DEFAULT '' CHECK (scarf IN ('', 'mint', 'pink', 'gold'));
