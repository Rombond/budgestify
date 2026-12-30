package config

import (
	"path/filepath"
	"testing"
)

func TestEnableBankingNeedsBothSettingsAndNotTheFake(t *testing.T) {
	t.Setenv("BUDGESTIFY_ENV_FILE", filepath.Join(t.TempDir(), "none"))
	for _, c := range []struct {
		app, file, fake string
		on, refused     bool
	}{{}, {app: "a", file: "k.pem", on: true}, {app: "a", refused: true}, {file: "k.pem", refused: true}, {app: "a", file: "k.pem", fake: "fake", refused: true}} {
		t.Setenv("ENABLE_BANKING_APP_ID", c.app)
		t.Setenv("ENABLE_BANKING_KEY_FILE", c.file)
		t.Setenv("BUDGESTIFY_CONNECTOR", c.fake)
		got, err := Load()
		if (err != nil) != c.refused || got.EnableBanking.Enabled() != c.on {
			t.Errorf("%+v = %v, %v", c, got.EnableBanking, err)
		}
	}
}
