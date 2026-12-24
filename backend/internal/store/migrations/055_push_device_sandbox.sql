-- sandbox: the token comes from an app signed for development, which only Apple's sandbox push service accepts.
ALTER TABLE push_devices ADD COLUMN sandbox BOOLEAN NOT NULL DEFAULT FALSE;
