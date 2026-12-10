-- Public wrapper so the frontend service role can enqueue Codehound jobs.

CREATE EXTENSION IF NOT EXISTS pgmq;

DO $$
BEGIN
  IF EXISTS (
    SELECT 1
    FROM pg_catalog.pg_namespace n
    JOIN pg_catalog.pg_class c ON c.relnamespace = n.oid
    WHERE n.nspname = 'pgmq' AND c.relname = 'meta'
  ) THEN
    IF NOT EXISTS (SELECT 1 FROM pgmq.meta WHERE queue_name = 'oktant_analysis') THEN
      PERFORM pgmq.create('oktant_analysis');
    END IF;
  ELSE
    PERFORM pgmq.create('oktant_analysis');
  END IF;
END
$$;

CREATE OR REPLACE FUNCTION public.enqueue_oktant_analysis(message jsonb)
RETURNS bigint
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pgmq, pg_temp
AS $$
DECLARE
  msg_id bigint;
BEGIN
  SELECT pgmq.send('oktant_analysis', message) INTO msg_id;
  RETURN msg_id;
END;
$$;

REVOKE ALL ON FUNCTION public.enqueue_oktant_analysis(jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION public.enqueue_oktant_analysis(jsonb) TO service_role;
