BEGIN;

-- New settings use the FSRS-6 defaults. The Go scheduler falls back to these
-- defaults when it reads legacy weights, including from already cached bundles.
-- Existing card states, due dates, settings and review logs are preserved.
ALTER TABLE public.user_settings ALTER COLUMN fsrs_weights SET DEFAULT ARRAY[
    0.212, 1.2931, 2.3065, 8.2956, 6.4133, 0.8334, 3.0194, 0.001,
    1.8722, 0.1666, 0.796, 1.4835, 0.0614, 0.2629, 1.6483, 0.6014,
    1.8729, 0.5425, 0.0912, 0.0658, 0.1542
]::DOUBLE PRECISION[];

COMMIT;
