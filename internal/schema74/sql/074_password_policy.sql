-- Exact forward addition after the independently admitted M073 owner.
ALTER TABLE public.phara_auth_settings
    ADD COLUMN password_min_length integer NOT NULL DEFAULT 15,
    ADD CONSTRAINT phara_auth_settings_password_min_length_check
        CHECK (password_min_length BETWEEN 8 AND 256);
INSERT INTO public.phara_schema_migrations(version) VALUES(74);
