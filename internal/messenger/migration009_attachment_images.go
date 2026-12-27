package messenger

// Raw M008 files remain non-displayable. Only server-canonicalized raster
// attachments may acquire presentation=image.
const migration009 = `
ALTER TABLE messenger_message_attachments ADD COLUMN presentation text NOT NULL DEFAULT ''
 CHECK(presentation='' OR (presentation='image' AND content_type IN ('image/png','image/jpeg')));
INSERT INTO messenger_schema_migrations(version) VALUES(9);
`
