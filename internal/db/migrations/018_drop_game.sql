DROP TABLE IF EXISTS game_settings;
DROP TABLE IF EXISTS character_credits;
DROP FUNCTION IF EXISTS character_credit(uuid, text);
ALTER TABLE users DROP COLUMN IF EXISTS character_data;
ALTER TABLE users DROP COLUMN IF EXISTS scarf;
