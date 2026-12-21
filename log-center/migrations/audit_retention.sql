-- Apply before deploying time-based audit list routing.
CREATE TABLE IF NOT EXISTS public.audit_retention (
    singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (singleton),
    retained_from TIMESTAMPTZ NOT NULL
);
