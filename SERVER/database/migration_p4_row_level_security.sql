-- Phase P4-1: PostgreSQL Multi-Site Row-Level Security (RLS) Migration
-- Enforces strict site_id tenant isolation at the database engine layer.
-- Fail-closed: queries without `SET LOCAL app.current_site_id = '<site>'`
-- (or explicit admin `SET LOCAL app.bypass_rls = 'true'`) return 0 rows.

DO $$
DECLARE
    tbl TEXT;
    target_tables TEXT[] := ARRAY[
        'fleet_incidents',
        'fleet_devices',
        'fleet_printers',
        'chat_sessions',
        'ai_approval_logs'
    ];
BEGIN
    FOREACH tbl IN ARRAY target_tables LOOP
        IF EXISTS (
            SELECT 1 FROM information_schema.columns
            WHERE table_schema = 'public'
              AND table_name = tbl
              AND column_name = 'site_id'
        ) THEN
            EXECUTE format('ALTER TABLE public.%I ENABLE ROW LEVEL SECURITY;', tbl);
            EXECUTE format('ALTER TABLE public.%I FORCE ROW LEVEL SECURITY;', tbl);

            EXECUTE format('DROP POLICY IF EXISTS p4_site_isolation_policy ON public.%I;', tbl);
            EXECUTE format(
                'CREATE POLICY p4_site_isolation_policy ON public.%I ' ||
                'USING (' ||
                '  COALESCE(current_setting(''app.bypass_rls'', true), '''') = ''true'' ' ||
                '  OR (COALESCE(current_setting(''app.current_site_id'', true), '''') <> '''' ' ||
                '      AND site_id = current_setting(''app.current_site_id'', true))' ||
                ') ' ||
                'WITH CHECK (' ||
                '  COALESCE(current_setting(''app.bypass_rls'', true), '''') = ''true'' ' ||
                '  OR (COALESCE(current_setting(''app.current_site_id'', true), '''') <> '''' ' ||
                '      AND site_id = current_setting(''app.current_site_id'', true))' ||
                ');',
                tbl
            );
        END IF;
    END LOOP;
END $$;
