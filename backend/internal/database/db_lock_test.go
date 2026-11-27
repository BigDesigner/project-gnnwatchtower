package database

import (
	"sync"
	"testing"
)

func TestWithWriteLockSerialization(t *testing.T) {
	db, err := InitDB(":memory:")
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	// Insert parent device for foreign key constraint
	_, err = db.Exec("INSERT INTO devices (id, name, ip_address) VALUES (1, 'Test Device', '10.0.0.1')")
	if err != nil {
		t.Fatalf("failed inserting fixture device: %v", err)
	}

	const workers = 20
	const iterationsPerWorker = 50

	var wg sync.WaitGroup
	wg.Add(workers)

	for i := 0; i < workers; i++ {
		go func(workerID int) {
			defer wg.Done()
			for j := 0; j < iterationsPerWorker; j++ {
				err := WithWriteLock(func() error {
					_, err := db.Exec(
						"INSERT INTO system_metrics (device_id, cpu_usage_pct, ram_usage_pct, disk_usage_pct, recorded_at) VALUES (1, 10.5, 20.5, 30.0, CURRENT_TIMESTAMP)",
					)
					return err
				})
				if err != nil {
					t.Errorf("worker %d iteration %d write error: %v", workerID, j, err)
					return
				}
			}
		}(i)
	}

	wg.Wait()

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM system_metrics").Scan(&count); err != nil {
		t.Fatalf("failed scanning count: %v", err)
	}

	expectedCount := workers * iterationsPerWorker
	if count != expectedCount {
		t.Fatalf("expected %d rows inserted, got %d", expectedCount, count)
	}
}
