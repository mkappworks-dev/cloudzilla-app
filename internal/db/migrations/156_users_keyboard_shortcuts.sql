-- WCAG 2.1.4: single-key shortcuts must be possible to turn off, for speech input and keyboards that misfire.
ALTER TABLE users ADD COLUMN IF NOT EXISTS keyboard_shortcuts BOOLEAN NOT NULL DEFAULT TRUE;
