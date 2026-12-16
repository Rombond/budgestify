-- What a search looks in (#95): description, note, tags and Merchant, without case nor accents. Written with the line;
-- NULL for a line of before, filled when the server starts.
ALTER TABLE transactions ADD COLUMN search_text TEXT;
