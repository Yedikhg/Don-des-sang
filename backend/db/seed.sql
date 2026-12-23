-- ============================================================
-- Urgence-Sang — seed.sql
-- À exécuter UNE FOIS après migrations.sql sur Supabase
-- ============================================================

-- ── 1. Groupes sanguins (table de référence médicale) ────────────────────────
INSERT INTO blood_types (code, label, is_universal_donor, is_universal_recipient) VALUES
    ('O-',  'O Rhésus Négatif',  true,  false),
    ('O+',  'O Rhésus Positif',  false, false),
    ('A-',  'A Rhésus Négatif',  false, false),
    ('A+',  'A Rhésus Positif',  false, false),
    ('B-',  'B Rhésus Négatif',  false, false),
    ('B+',  'B Rhésus Positif',  false, false),
    ('AB-', 'AB Rhésus Négatif', false, false),
    ('AB+', 'AB Rhésus Positif', false, true)
ON CONFLICT (code) DO NOTHING;

-- No default user, credential, or administrator is seeded.
