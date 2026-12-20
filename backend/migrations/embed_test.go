package migrations

import (
	"io/fs"
	"strings"
	"testing"
)

// TestMigrationsDoNotSeedInviteCodes guards against shipping publicly known
// invite codes. A fresh database must not contain usable invite codes after
// migrations: the first code is generated randomly by deploy/oneclick/setup.sh
// and later codes are added at runtime by deploy/oneclick/invite.sh.
func TestMigrationsDoNotSeedInviteCodes(t *testing.T) {
	entries, err := fs.ReadDir(FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		content, err := FS.ReadFile(entry.Name())
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		if strings.Contains(strings.ToLower(string(content)), "insert into invite_codes") {
			t.Errorf("%s seeds invite codes; invite codes must only be created at runtime", entry.Name())
		}
	}
}
