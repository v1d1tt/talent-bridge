-- Slice 9: athlete profiles, discoverable and guardian consent (ADR 0005).
-- A profile has two parts that never mix: the public card a coach may see
-- (display name, age band, region, handedness, bio, chosen key frames) and
-- the contact details the athlete shares only after accepting a contact
-- request (slice 10). Coach-facing code reads the public part only.

-- +goose Up

-- The age bands the owner approved on 2026-11-29. The split at 18 decides
-- guardian consent (under_18). A band, not a birth date (ADR 0005).
CREATE TABLE age_bands (
    code       text     PRIMARY KEY CHECK (code ~ '^[a-z0-9_]{2,20}$'),
    name       text     NOT NULL,
    under_18   boolean  NOT NULL,
    sort_order smallint NOT NULL UNIQUE
);

INSERT INTO age_bands (code, name, under_18, sort_order) VALUES
    ('13_15',   '13-15', true,  10),
    ('16_17',   '16-17', true,  20),
    ('18_22',   '18-22', false, 30),
    ('23_plus', '23+',   false, 40);

-- The region list the owner approved on 2026-11-29: the 28 states and 8
-- union territories of India, plus one entry for everyone else.
CREATE TYPE region_kind AS ENUM ('state', 'union_territory', 'outside_india');

CREATE TABLE regions (
    code       text        PRIMARY KEY CHECK (code ~ '^[a-z][a-z_]{1,59}$'),
    name       text        NOT NULL,
    kind       region_kind NOT NULL,
    sort_order smallint    NOT NULL UNIQUE
);

INSERT INTO regions (code, name, kind, sort_order) VALUES
    ('andhra_pradesh',    'Andhra Pradesh',    'state', 10),
    ('arunachal_pradesh', 'Arunachal Pradesh', 'state', 20),
    ('assam',             'Assam',             'state', 30),
    ('bihar',             'Bihar',             'state', 40),
    ('chhattisgarh',      'Chhattisgarh',      'state', 50),
    ('goa',               'Goa',               'state', 60),
    ('gujarat',           'Gujarat',           'state', 70),
    ('haryana',           'Haryana',           'state', 80),
    ('himachal_pradesh',  'Himachal Pradesh',  'state', 90),
    ('jharkhand',         'Jharkhand',         'state', 100),
    ('karnataka',         'Karnataka',         'state', 110),
    ('kerala',            'Kerala',            'state', 120),
    ('madhya_pradesh',    'Madhya Pradesh',    'state', 130),
    ('maharashtra',       'Maharashtra',       'state', 140),
    ('manipur',           'Manipur',           'state', 150),
    ('meghalaya',         'Meghalaya',         'state', 160),
    ('mizoram',           'Mizoram',           'state', 170),
    ('nagaland',          'Nagaland',          'state', 180),
    ('odisha',            'Odisha',            'state', 190),
    ('punjab',            'Punjab',            'state', 200),
    ('rajasthan',         'Rajasthan',         'state', 210),
    ('sikkim',            'Sikkim',            'state', 220),
    ('tamil_nadu',        'Tamil Nadu',        'state', 230),
    ('telangana',         'Telangana',         'state', 240),
    ('tripura',           'Tripura',           'state', 250),
    ('uttar_pradesh',     'Uttar Pradesh',     'state', 260),
    ('uttarakhand',       'Uttarakhand',       'state', 270),
    ('west_bengal',       'West Bengal',       'state', 280),
    ('andaman_and_nicobar_islands', 'Andaman and Nicobar Islands', 'union_territory', 310),
    ('chandigarh',        'Chandigarh',        'union_territory', 320),
    ('dadra_nagar_haveli_daman_diu', 'Dadra and Nagar Haveli and Daman and Diu', 'union_territory', 330),
    ('delhi',             'Delhi',             'union_territory', 340),
    ('jammu_and_kashmir', 'Jammu and Kashmir', 'union_territory', 350),
    ('ladakh',            'Ladakh',            'union_territory', 360),
    ('lakshadweep',       'Lakshadweep',       'union_territory', 370),
    ('puducherry',        'Puducherry',        'union_territory', 380),
    ('outside_india',     'Outside India',     'outside_india',   900);

-- One row per athlete who saved a profile. The contact_* columns are the
-- private part: shared only after an accepted contact request.
CREATE TABLE profiles (
    user_id       uuid        PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    display_name  text        NOT NULL CHECK (char_length(display_name) BETWEEN 1 AND 40),
    age_band      text        REFERENCES age_bands (code),
    region        text        REFERENCES regions (code),
    handedness    handedness,
    bio           text        NOT NULL DEFAULT '' CHECK (char_length(bio) <= 500),
    discoverable  boolean     NOT NULL DEFAULT false, -- off until the athlete turns it on
    hidden_at     timestamptz,                        -- set by the admin (slice 11)
    contact_email text        CHECK (char_length(contact_email) BETWEEN 3 AND 254),
    contact_phone text        CHECK (contact_phone ~ '^\+?[0-9]{8,15}$'), -- stored without spaces or dashes
    contact_note  text        CHECK (char_length(contact_note) BETWEEN 1 AND 200),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    -- Discoverable needs a known age band (it decides guardian consent) and a
    -- phone, so an accepted coach can always reach the athlete (owner, 2026-11-29).
    -- Guardian consent lives in its own table; the server checks it in the
    -- same transaction, with the profile row locked.
    CHECK (NOT discoverable OR (age_band IS NOT NULL AND contact_phone IS NOT NULL))
);

-- For the scouting list (slice 10).
CREATE INDEX profiles_discoverable_idx ON profiles (user_id) WHERE discoverable AND hidden_at IS NULL;

-- The key frames the athlete chose for the profile card, in order. A key
-- frame that is deleted leaves the card with it.
CREATE TABLE profile_key_frames (
    user_id      uuid     NOT NULL REFERENCES profiles (user_id) ON DELETE CASCADE,
    key_frame_id uuid     NOT NULL REFERENCES key_frames (id) ON DELETE CASCADE,
    position     smallint NOT NULL CHECK (position BETWEEN 0 AND 5), -- up to 6
    PRIMARY KEY (user_id, key_frame_id),
    UNIQUE (user_id, position)
);

-- Guardian consent: a tick, the guardian's email and the time. Needed before
-- an athlete under 18 turns discoverable on. Self-declared; not verified by
-- email in v2 (ADR 0005). Withdrawing it deletes the row.
CREATE TABLE guardian_consents (
    user_id        uuid        PRIMARY KEY REFERENCES profiles (user_id) ON DELETE CASCADE,
    guardian_email text        NOT NULL CHECK (char_length(guardian_email) BETWEEN 3 AND 254),
    consented_at   timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE guardian_consents;
DROP TABLE profile_key_frames;
DROP TABLE profiles;
DROP TABLE regions;
DROP TYPE region_kind;
DROP TABLE age_bands;
