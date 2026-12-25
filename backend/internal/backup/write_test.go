package backup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"gnnwatchtower/internal/database"
)

func TestWriteBackupIsCompleteOrAbsent(t *testing.T) {
	db, err := database.InitDB(filepath.Join(t.TempDir(), "fixture.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dir := t.TempDir()
	file := filepath.Join(dir, "backup.json")
	if err = writeBackup(file); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil || !json.Valid(data) {
		t.Fatal("unreadable backup", err)
	}
	if info, _ := os.Stat(file); info.Mode().Perm() != 0600 {
		t.Fatalf("mode %v", info.Mode())
	}
	if err = writeBackup(filepath.Join(dir, "missing", "backup.json")); err == nil {
		t.Fatal("unwritable folder reported as success")
	}
	if _, err = db.Exec(`DROP TABLE services_monitored; DROP TABLE downtime_incidents`); err != nil {
		t.Fatal(err)
	}
	if err = writeBackup(filepath.Join(dir, "partial.json")); err == nil {
		t.Fatal("partial export reported as success")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("leftover files: %v", entries)
	}
}
